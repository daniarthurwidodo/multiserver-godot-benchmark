package e2e

import (
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	lossFrames         = 5 * protocol.TickHz
	lossSeedFirst      = 20261225
	lossSeedSecond     = 20261226
	lossDesyncFrame    = 3*protocol.ChecksumIntervalFrames - 1
	lossClientTime     = 6_000_000
	lossSettleTimeout  = 10 * time.Second
	lossQuietWindow    = 3 * retransmitDelay
	lossProxyCount     = 2
	ackEventDeadline   = 100 * time.Millisecond
	resendProbeWindow  = 500 * time.Millisecond
	resendCopyTarget   = 3
	resendSlowestPause = 3 * time.Second
	// totalCopies is the first send and every resend before the sender gives up.
	totalCopies = 1 + protocol.RetransmitAttempts
	probeFrame  = 4
)

func newMutedPlayer(t *testing.T, running *server) *fightClient {
	t.Helper()
	client := newFightClient(t, dialUDP(t, running.udpAddress))
	client.muteAcks()
	client.joinAndAwaitWelcome()
	return client
}

func TestFightingReliableMessagesArriveOnceUnderLoss(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	seeds := []uint64{lossSeedFirst, lossSeedSecond}
	proxies := make([]*lossyProxy, 0, lossProxyCount)
	players := make([]*fightClient, 0, lossProxyCount)
	for _, seed := range seeds {
		proxy := newLossyProxy(t, running.udpAddress, seed)
		player := newFightClient(t, dialUDP(t, proxy.address()))
		player.join()
		proxies, players = append(proxies, proxy), append(players, player)
	}
	seed := players[0].awaitMatchStart().seed
	if other := players[1].awaitMatchStart().seed; other != seed {
		t.Fatalf("players got seeds %d and %d", seed, other)
	}

	playLossyFrames(players, seed)
	result := resultFields{winner: 1, frame: lossFrames, hash: stateHash(seed, lossFrames)}
	for _, player := range players {
		player.sendResult(result)
	}
	for _, player := range players {
		if frame := player.awaitDesync(); frame != lossDesyncFrame {
			t.Fatalf("desync names frame %d, want %d", frame, lossDesyncFrame)
		}
		assertResultReply(t, player, statusSame, result)
	}
	assertNoReliableDuplicates(t, players)
	assertLossHappened(t, proxies)
	assertCleanServer(t, running)
}

// playLossyFrames plays 5 s at 60 Hz. The second player sends a wrong hash at lossDesyncFrame.
func playLossyFrames(players []*fightClient, seed uint32) {
	ticker := time.NewTicker(time.Second / protocol.TickHz)
	defer ticker.Stop()
	for frame := range uint32(lossFrames) {
		<-ticker.C
		count := min(int(frame)+1, protocol.InputRedundancyMax)
		for _, player := range players {
			player.sendInput(frame, count, lossClientTime+uint64(frame))
		}
		if (frame+1)%protocol.ChecksumIntervalFrames == 0 {
			sendLossChecksums(players, stateHash(seed, frame), frame)
		}
	}
}

func sendLossChecksums(players []*fightClient, hash, frame uint32) {
	for index, player := range players {
		if index == 1 && frame == lossDesyncFrame {
			player.sendChecksum(frame, hash+1)
			continue
		}
		player.sendChecksum(frame, hash)
	}
}

// assertNoReliableDuplicates waits until every ack arrived. Then it checks that no reliable event came a second time.
func assertNoReliableDuplicates(t *testing.T, players []*fightClient) {
	t.Helper()
	for _, player := range players {
		if !waitCondition(lossSettleTimeout, func() bool { return player.pendingCount() == 0 }) {
			t.Fatalf("session %d still waits for acks of %d reliable packets", player.sessionID(), player.pendingCount())
		}
		for _, packet := range player.drain(lossQuietWindow) {
			isReliableEvent := isEventOf(protocol.EventMatchStart)(packet) || isEventOf(protocol.EventDesync)(packet)
			if isReliableEvent || packet.Type == protocol.TypeResult {
				t.Fatalf("session %d got a second reliable message: %+v", player.sessionID(), packet)
			}
		}
	}
}

func assertLossHappened(t *testing.T, proxies []*lossyProxy) {
	t.Helper()
	var total int64
	for _, proxy := range proxies {
		total += proxy.dropped.Load()
	}
	if total == 0 {
		t.Fatalf("the proxies dropped no packet: the test did not test loss")
	}
}

func assertCleanServer(t *testing.T, running *server) {
	t.Helper()
	lines := metricsAfter(t, running, time.Now())
	if got := sumDesyncs(lines); got != 1 {
		t.Fatalf("server counted %d desyncs, want 1 (a resent checksum counted twice, or a lost one)", got)
	}
	if got := sumDisconnects(lines); got != 0 {
		t.Fatalf("server removed %d sessions under 5%% loss", got)
	}
	if got := sumErrors(lines); got != 0 {
		t.Fatalf("server counted %d errors under 5%% loss", got)
	}
}

func TestFightingServerSendsAckEventAfterReliablePacketWhenIdle(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	player, _ := startMatch(t, running, udpVariant)
	before := player.ackEventCount()
	seq := player.sendChecksum(firstChecksumFrame, defaultResultHash)
	isAcked := waitCondition(ackEventDeadline, func() bool { return player.ackEventCount() > before && !player.isPending(seq) })
	if !isAcked {
		t.Fatalf("no ack event for seq %d within %s", seq, ackEventDeadline)
	}
}

func TestFightingServerAcksResentReliablePacketAgain(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	player, _ := startMatch(t, running, udpVariant)
	before := player.ackEventCount()
	seq := player.sendChecksum(firstChecksumFrame, defaultResultHash)
	if !waitCondition(ackEventDeadline, func() bool { return player.ackEventCount() > before }) {
		t.Fatalf("no ack event for the first send of seq %d", seq)
	}
	player.repeat(seq)
	if !waitCondition(ackEventDeadline, func() bool { return player.ackEventCount() > before+1 }) {
		t.Fatalf("no ack event for the resent seq %d within %s", seq, ackEventDeadline)
	}
}

func TestFightingDeliversResentReliablePacketOnce(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	first, second := startMatch(t, running, udpVariant)
	firstSeq := first.sendChecksum(secondChecksumFrame, defaultResultHash)
	first.settle(firstSeq)
	secondSeq := second.sendChecksum(secondChecksumFrame, defaultResultHash+1)
	first.awaitDesync()
	second.awaitDesync()

	first.repeat(firstSeq)
	second.repeat(secondSeq)
	first.expectNone(isEventOf(protocol.EventDesync), silenceTimeout)
	second.expectNone(isEventOf(protocol.EventDesync), silenceTimeout)
	lines := metricsAfter(t, running, time.Now())
	if sumDesyncs(lines) != 1 || sumErrors(lines) != 0 {
		t.Fatalf("after resent checksums: %d desyncs (want 1), %d errors (want 0)", sumDesyncs(lines), sumErrors(lines))
	}
}

func sessionsEnded(lines []metrics.Line) bool {
	hadSessions := false
	for _, line := range lines {
		hadSessions = hadSessions || line.Clients > 0
	}
	return hadSessions && lastClients(lines) == 0
}

func TestFightingResendsUnackedEventThenEndsSession(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	player, other := newMutedPlayer(t, running), newMutedPlayer(t, running)
	start := player.mustTake(isEventOf(protocol.EventMatchStart), "match_start")
	other.awaitMatchStart()
	if !waitCondition(resendProbeWindow, func() bool { return len(player.arrivalTimes(start.Seq)) >= resendCopyTarget }) {
		t.Fatalf("got %d copies of match_start within %s, want at least %d",
			len(player.arrivalTimes(start.Seq)), resendProbeWindow, resendCopyTarget)
	}

	waitMetrics(t, running.metricsPath, sessionsEnded)
	arrivals := player.arrivalTimes(start.Seq)
	if len(arrivals) != totalCopies {
		t.Fatalf("got %d copies of match_start, want %d (first send and %d resends)", len(arrivals), totalCopies, protocol.RetransmitAttempts)
	}
	for index := 1; index < len(arrivals); index++ {
		if gap := arrivals[index].Sub(arrivals[index-1]); gap < retransmitDelay/2 {
			t.Fatalf("copy %d came %s after the one before, want about %s", index, gap, retransmitDelay)
		}
	}
	probeTime := time.Now()
	player.sendInput(probeFrame, 1, lossClientTime)
	if got := sumErrors(metricsAfter(t, running, probeTime)); got != 1 {
		t.Fatalf("server counted %d errors for a packet of an ended session, want 1", got)
	}
}

func TestFightingStopsResendingAfterAck(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	acking := newPlayer(t, running, udpVariant)
	silent := newMutedPlayer(t, running)
	ackedStart := acking.mustTake(isEventOf(protocol.EventMatchStart), "match_start")
	silentStart := silent.mustTake(isEventOf(protocol.EventMatchStart), "match_start")
	if !waitCondition(resendSlowestPause, func() bool { return len(silent.arrivalTimes(silentStart.Seq)) >= resendCopyTarget }) {
		t.Fatalf("the player that never acks got no resends: the test cannot show the difference")
	}
	if got := len(acking.arrivalTimes(ackedStart.Seq)); got != 1 {
		t.Fatalf("the player that acks got %d copies of match_start, want 1", got)
	}
}
