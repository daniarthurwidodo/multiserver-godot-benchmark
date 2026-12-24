// Package loadgen runs scripted bots against a server and records client metrics.
package loadgen

import (
	"bytes"
	"context"
	"encoding/binary"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	joinAttempts = 5
	joinRetry    = time.Second
	// spreadSlots spreads the first send of the bots over one interval.
	spreadSlots = 100
)

var epoch = time.Now()

func nowMicros() int64 { return time.Since(epoch).Microseconds() }

type botConfig struct {
	transport    string
	target       string
	interval     time.Duration
	payloadBytes int
	scenarioID   protocol.Scenario
}

type bot struct {
	config  botConfig
	metrics *metrics.Collector
	index   int
	session atomic.Uint32
	seq     uint32
	welcome chan struct{}
	once    sync.Once
}

func newBot(config botConfig, collector *metrics.Collector, index int) *bot {
	return &bot{config: config, metrics: collector, index: index, welcome: make(chan struct{})}
}

// run connects, joins, and sends one ping per interval until ctx ends or the link fails.
// It counts one disconnect when the bot ends for any reason except the end of the run.
func (client *bot) run(ctx context.Context) {
	connection, err := dial(ctx, client.config.transport, client.config.target)
	if err != nil {
		slog.Debug("bot dial failed", "bot", client.index, "error", err)
		client.countDisconnect(ctx)
		return
	}
	defer connection.close()
	client.metrics.AddClients(1)
	defer client.metrics.AddClients(-1)
	botCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go client.readLoop(botCtx, cancel, connection)
	if client.handshake(botCtx, connection) {
		client.sendLoop(botCtx, connection)
	}
	client.countDisconnect(ctx)
}

func (client *bot) countDisconnect(runCtx context.Context) {
	if runCtx.Err() == nil {
		client.metrics.AddDisconnect()
	}
}

func (client *bot) handshake(ctx context.Context, connection link) bool {
	for range joinAttempts {
		client.sendPacket(connection, protocol.Packet{
			Type: protocol.TypeJoin, ClientTime: uint64(nowMicros()), Payload: []byte{byte(client.config.scenarioID)},
		})
		select {
		case <-client.welcome:
			return true
		case <-time.After(joinRetry):
		case <-ctx.Done():
			return false
		}
	}
	return false
}

func (client *bot) sendLoop(ctx context.Context, connection link) {
	payload := buildPayload(client.index, client.session.Load(), client.config)
	next := time.Now().Add(client.config.interval * time.Duration(client.index%spreadSlots) / spreadSlots)
	for ctx.Err() == nil {
		select {
		case <-time.After(time.Until(next)):
		case <-ctx.Done():
			return
		}
		client.sendPacket(connection, protocol.Packet{
			Type: protocol.TypePing, Session: client.session.Load(), ClientTime: uint64(nowMicros()), Payload: payload,
		})
		next = next.Add(client.config.interval)
	}
}

// buildPayload returns the ping payload. In the room scenario it starts with the session of the bot.
func buildPayload(index int, session uint32, config botConfig) []byte {
	payload := bytes.Repeat([]byte{byte(index)}, config.payloadBytes)
	if config.scenarioID == protocol.ScenarioRoom && len(payload) >= protocol.RoomSenderBytes {
		binary.LittleEndian.PutUint32(payload, session)
	}
	return payload
}

func (client *bot) sendPacket(connection link, packet protocol.Packet) {
	packet.Version = protocol.Version
	packet.Seq = client.nextSeq()
	wire, err := packet.Encode()
	if err == nil {
		err = connection.send(wire)
	}
	if err != nil {
		client.metrics.AddError()
		return
	}
	client.metrics.AddPacketOut(len(wire))
}

func (client *bot) nextSeq() uint32 {
	client.seq++
	return client.seq
}

// readLoop records why the link failed and stops the bot. It does not count the failure: run does.
func (client *bot) readLoop(ctx context.Context, cancel context.CancelFunc, connection link) {
	for {
		data, err := connection.receive()
		if err != nil {
			if ctx.Err() == nil {
				slog.Debug("bot link failed", "bot", client.index, "error", err)
				cancel()
			}
			return
		}
		client.handle(data)
	}
}

// handle counts one received packet. A room message from another player goes to fanout_in only,
// so that packets_in stays the number of replies to packets that this bot sent.
// The collector has no bytes_in counter for fan-out: bytes_in holds the own copies only.
func (client *bot) handle(data []byte) {
	packet, err := protocol.Decode(data)
	if err != nil {
		client.metrics.AddPacketIn(len(data))
		client.metrics.AddError()
		return
	}
	if client.isFanout(packet) {
		client.metrics.AddFanoutIn()
		return
	}
	client.metrics.AddPacketIn(len(data))
	switch packet.Type {
	case protocol.TypeWelcome:
		client.session.Store(packet.Session)
		client.once.Do(func() { close(client.welcome) })
	case protocol.TypePing:
		client.metrics.RecordRTT(nowMicros() - int64(packet.ClientTime))
	}
}

// isFanout is true for a room ping that another player sent: its first bytes are not the own session.
func (client *bot) isFanout(packet protocol.Packet) bool {
	if client.config.scenarioID != protocol.ScenarioRoom || packet.Type != protocol.TypePing {
		return false
	}
	if len(packet.Payload) < protocol.RoomSenderBytes {
		return false
	}
	return binary.LittleEndian.Uint32(packet.Payload) != client.session.Load()
}
