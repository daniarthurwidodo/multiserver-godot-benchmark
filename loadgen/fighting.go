package loadgen

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"mpbench/loadgen/scenario"
	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	// FightingMatchFrames is the length of a bot match: 10 s at 60 frames each second.
	FightingMatchFrames = 600
	// maintainInterval is how often a waiting pair sends resends and acks.
	maintainInterval = 10 * time.Millisecond
	resultTimeout    = 5 * time.Second
	// closeGrace lets the ack for the last server packet leave before the links close.
	closeGrace = 2 * ackDelay
)

var (
	errWaitTimeout = errors.New("timeout while waiting for the server")
	errJoinFailed  = errors.New("no welcome after all join attempts")
)

// players are the two bots of one match, in join order (slot 0, slot 1).
type players [protocol.FightingPlayers]*fighter

func (pair players) close() {
	for _, player := range pair {
		if player != nil {
			player.conn.close()
		}
	}
}

func (pair players) maintain() error {
	for _, player := range pair {
		if err := player.maintain(); err != nil {
			return err
		}
	}
	return nil
}

// dialFunc opens a link to a server. The tests replace it.
type dialFunc func(ctx context.Context, transport, target string) (link, error)

// pairRunner plays matches for two bots, one after the other, until the run ends.
// The join lock makes the two joins of a pair follow each other, so the server puts them in the same match.
type pairRunner struct {
	config      botConfig
	metrics     *metrics.Collector
	joinLock    *sync.Mutex
	timer       clock
	dial        dialFunc
	matchFrames int
}

func newPairRunner(config botConfig, collector *metrics.Collector, joinLock *sync.Mutex) *pairRunner {
	return &pairRunner{
		config: config, metrics: collector, joinLock: joinLock, timer: realClock{}, dial: dial, matchFrames: FightingMatchFrames,
	}
}

// run plays match after match. When a match ends in a failure, both bots count one disconnect and the pair stops.
func (pair *pairRunner) run(ctx context.Context) {
	for ctx.Err() == nil {
		err := pair.playMatch(ctx)
		if err == nil {
			continue
		}
		if ctx.Err() == nil {
			slog.Debug("fighting pair stopped", "error", err)
			for range protocol.FightingPlayers {
				pair.metrics.AddDisconnect()
			}
		}
		return
	}
}

func (pair *pairRunner) playMatch(ctx context.Context) error {
	bots, err := pair.openPlayers(ctx)
	if err != nil {
		return err
	}
	defer bots.close()
	pair.metrics.AddClients(protocol.FightingPlayers)
	defer pair.metrics.AddClients(-protocol.FightingPlayers)
	matchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, player := range bots {
		go player.readLoop(matchCtx, cancel)
	}
	if err := pair.joinBoth(matchCtx, bots); err != nil {
		return err
	}
	if err := pair.playFrames(matchCtx, bots); err != nil {
		return err
	}
	return pair.finishMatch(matchCtx, bots)
}

func (pair *pairRunner) openPlayers(ctx context.Context) (players, error) {
	var bots players
	isUDP := pair.config.transport == scenario.TransportUDP
	for index := range bots {
		conn, err := pair.dial(ctx, pair.config.transport, pair.config.target)
		if err != nil {
			bots.close()
			return players{}, err
		}
		bots[index] = newFighter(pair.metrics, conn, newReliableChannel(pair.timer.now, isUDP))
	}
	return bots, nil
}

// joinBoth sends the two joins and waits until both bots got match_start. The welcome is not needed:
// the join goes again every second to a bot that has no match_start. No other pair joins in between.
func (pair *pairRunner) joinBoth(ctx context.Context, bots players) error {
	pair.joinLock.Lock()
	defer pair.joinLock.Unlock()
	for range joinAttempts {
		for _, player := range bots {
			if !player.hasStarted() {
				player.sendJoin()
			}
		}
		err := pair.awaitStarted(ctx, bots, joinRetry)
		if !errors.Is(err, errWaitTimeout) {
			return err
		}
	}
	return errJoinFailed
}

// awaitStarted waits until every bot got match_start, or until the timeout.
func (pair *pairRunner) awaitStarted(ctx context.Context, bots players, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for _, player := range bots {
		if err := pair.await(ctx, bots, player.started.done, time.Until(deadline)); err != nil {
			return err
		}
	}
	return nil
}

// playFrames sends one input for each frame to the server, and a checksum at the end of each interval.
func (pair *pairRunner) playFrames(ctx context.Context, bots players) error {
	return runFrames(ctx, pair.timer, pair.matchFrames, func(frame uint32) error {
		for _, player := range bots {
			player.sendInput(frame)
			if isChecksumFrame(frame) {
				player.sendChecksum(frame)
			}
		}
		return bots.maintain()
	})
}

// finishMatch sends the results, waits for the server results and lets the last ack leave.
func (pair *pairRunner) finishMatch(ctx context.Context, bots players) error {
	finalFrame := uint32(pair.matchFrames - 1)
	for _, player := range bots {
		player.sendResult(finalFrame)
	}
	for _, player := range bots {
		if err := pair.await(ctx, bots, player.resulted.done, resultTimeout); err != nil {
			return err
		}
	}
	if err := pair.await(ctx, bots, nil, closeGrace); !errors.Is(err, errWaitTimeout) {
		return err
	}
	return nil
}

// await waits for ready (nil waits for the timeout). While it waits, it sends the resends and acks of both bots.
func (pair *pairRunner) await(ctx context.Context, bots players, ready <-chan struct{}, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errWaitTimeout
		case <-time.After(maintainInterval):
			if err := bots.maintain(); err != nil {
				return err
			}
		}
	}
}

// runFrames calls sendFrame for frames 0 to total-1. Frame n is due at start + n/TickHz s.
// The due time comes from the start time, not from the previous frame, so it does not drift.
// A frame that is late is sent at once and the next frames catch up.
func runFrames(ctx context.Context, timer clock, total int, sendFrame func(frame uint32) error) error {
	start := timer.now()
	for frame := range total {
		due := start.Add(time.Second * time.Duration(frame) / protocol.TickHz)
		if err := timer.sleepUntil(ctx, due); err != nil {
			return err
		}
		if err := sendFrame(uint32(frame)); err != nil {
			return err
		}
	}
	return nil
}

// clock gives the time and sleeps until a time. The tests replace it.
type clock interface {
	now() time.Time
	sleepUntil(ctx context.Context, deadline time.Time) error
}

type realClock struct{}

func (realClock) now() time.Time { return time.Now() }

func (realClock) sleepUntil(ctx context.Context, deadline time.Time) error {
	wait := time.NewTimer(time.Until(deadline))
	defer wait.Stop()
	select {
	case <-wait.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
