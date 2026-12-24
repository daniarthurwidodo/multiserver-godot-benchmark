package loadgen

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"log/slog"
	"sync"
	"sync/atomic"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	inputHeaderBytes        = 5
	inputButtonBytes        = 2
	checksumPayloadBytes    = 9
	matchStartPayloadBytes  = 6
	resultPayloadBytes      = 9
	resultReplyPayloadBytes = 10
	checksumSeedBytes       = 8
	winnerSlot              = 0
	resultStatusSame        = 0
	fieldBytes              = 4
	ackHeaderOnlyBytes      = 1
	ackWithSeqBytes         = 1 + fieldBytes
)

var errPeerDead = errors.New("reliable packet not acknowledged after the last resend")

// signal is a one-time event that many goroutines can wait for.
type signal struct {
	once sync.Once
	done chan struct{}
}

func newSignal() *signal { return &signal{done: make(chan struct{})} }

// fire runs before once and then releases every waiter. Later calls do nothing.
func (event *signal) fire(before func()) {
	event.once.Do(func() {
		if before != nil {
			before()
		}
		close(event.done)
	})
}

// matchInfo is the payload of the match_start event.
type matchInfo struct {
	slot uint8
	seed uint32
}

// fighter is one bot of a fighting match: one link, one reliability channel.
type fighter struct {
	metrics  *metrics.Collector
	conn     link
	channel  *reliableChannel
	session  atomic.Uint32
	started  *signal
	resulted *signal
	// match is set before started fires: read it only after started.done is closed.
	match matchInfo
}

func newFighter(collector *metrics.Collector, conn link, channel *reliableChannel) *fighter {
	return &fighter{
		metrics: collector, conn: conn, channel: channel,
		started: newSignal(), resulted: newSignal(),
	}
}

// checksumHash is the bot state hash: FNV-1a 32 over seed and frame, both u32 little-endian.
func checksumHash(seed, frame uint32) uint32 {
	var state [checksumSeedBytes]byte
	binary.LittleEndian.PutUint32(state[:], seed)
	binary.LittleEndian.PutUint32(state[fieldBytes:], frame)
	hasher := fnv.New32a()
	hasher.Write(state[:])
	return hasher.Sum32()
}

// isChecksumFrame is true for the last frame of each checksum interval.
func isChecksumFrame(frame uint32) bool {
	return (frame+1)%protocol.ChecksumIntervalFrames == 0
}

// inputPayload is frame u32, count u8 and count buttons u16 (all 0). It repeats the latest frames.
func inputPayload(frame uint32) []byte {
	count := min(protocol.InputRedundancyMax, int(frame)+1)
	payload := make([]byte, inputHeaderBytes+count*inputButtonBytes)
	binary.LittleEndian.PutUint32(payload, frame)
	payload[fieldBytes] = byte(count)
	return payload
}

func checksumPayload(frame, hash uint32) []byte {
	payload := make([]byte, checksumPayloadBytes)
	payload[0] = byte(protocol.EventChecksum)
	binary.LittleEndian.PutUint32(payload[1:], frame)
	binary.LittleEndian.PutUint32(payload[1+fieldBytes:], hash)
	return payload
}

func resultPayload(frame, hash uint32) []byte {
	payload := make([]byte, resultPayloadBytes)
	payload[0] = winnerSlot
	binary.LittleEndian.PutUint32(payload[1:], frame)
	binary.LittleEndian.PutUint32(payload[1+fieldBytes:], hash)
	return payload
}

// sendJoin always uses session 0, even when a session is known from an earlier server packet.
func (fighter *fighter) sendJoin() {
	packet := protocol.Packet{Type: protocol.TypeJoin, ClientTime: uint64(nowMicros()), Payload: []byte{byte(protocol.ScenarioFighting)}}
	fighter.transmit(fighter.channel.prepare(packet, false))
}

func (fighter *fighter) sendInput(frame uint32) {
	fighter.send(protocol.Packet{Type: protocol.TypeInput, Payload: inputPayload(frame)}, false)
}

func (fighter *fighter) sendChecksum(frame uint32) {
	payload := checksumPayload(frame, checksumHash(fighter.match.seed, frame))
	fighter.send(protocol.Packet{Type: protocol.TypeEvent, Payload: payload}, true)
}

func (fighter *fighter) sendResult(frame uint32) {
	payload := resultPayload(frame, checksumHash(fighter.match.seed, frame))
	fighter.send(protocol.Packet{Type: protocol.TypeResult, Payload: payload}, true)
}

func (fighter *fighter) sendAck() {
	fighter.send(protocol.Packet{Type: protocol.TypeEvent, Payload: []byte{byte(protocol.EventAck)}}, false)
}

// sendExplicitAck is an ack event of 5 bytes: the kind byte and the seq (u32 little-endian) that ack_bits cannot name.
func (fighter *fighter) sendExplicitAck(seq uint32) {
	payload := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventAck)}, seq)
	fighter.send(protocol.Packet{Type: protocol.TypeEvent, Payload: payload}, false)
}

func (fighter *fighter) hasStarted() bool {
	select {
	case <-fighter.started.done:
		return true
	default:
		return false
	}
}

func (fighter *fighter) send(packet protocol.Packet, isReliable bool) {
	packet.Session = fighter.session.Load()
	packet.ClientTime = uint64(nowMicros())
	fighter.transmit(fighter.channel.prepare(packet, isReliable))
}

func (fighter *fighter) transmit(packet protocol.Packet) {
	wire, err := packet.Encode()
	if err == nil {
		err = fighter.conn.send(wire)
	}
	if err != nil {
		fighter.metrics.AddError()
		return
	}
	fighter.metrics.AddPacketOut(len(wire))
}

// maintain sends the resends and the ack event that are due. It returns errPeerDead when the server stopped answering.
func (fighter *fighter) maintain() error {
	due, isDead := fighter.channel.resends()
	if isDead {
		return errPeerDead
	}
	for _, packet := range due {
		fighter.transmit(packet)
	}
	for _, seq := range fighter.channel.takeExplicitAcks() {
		fighter.sendExplicitAck(seq)
	}
	if fighter.channel.isAckDue() {
		fighter.sendAck()
	}
	return nil
}

// readLoop handles packets until the link fails. It cancels the match when the link fails.
func (fighter *fighter) readLoop(ctx context.Context, cancel context.CancelFunc) {
	for {
		data, err := fighter.conn.receive()
		if err != nil {
			if ctx.Err() == nil {
				slog.Debug("fighter link failed", "error", err)
				cancel()
			}
			return
		}
		fighter.handle(data)
	}
}

// handle counts one received packet. A relayed input goes to fanout_in only, like a room message,
// so that packets_in holds the other packets (welcome, events, results). A duplicate counts as nothing.
func (fighter *fighter) handle(data []byte) {
	packet, err := protocol.Decode(data)
	if err != nil {
		fighter.metrics.AddPacketIn(len(data))
		fighter.metrics.AddError()
		return
	}
	fighter.takeSession(packet)
	if !fighter.channel.receive(packet) {
		return
	}
	if packet.Type == protocol.TypeInput {
		fighter.countRelayedInput(packet)
		return
	}
	fighter.metrics.AddPacketIn(len(data))
	if handler, known := packetHandlers[packet.Type]; known {
		handler(fighter, packet)
	}
}

// takeSession keeps the session of the first server packet (welcome or match_start, whichever comes first).
// A lost or late welcome must not stop the acks, and a later welcome does not change the session.
func (fighter *fighter) takeSession(packet protocol.Packet) {
	if packet.Session != 0 {
		fighter.session.CompareAndSwap(0, packet.Session)
	}
}

// countRelayedInput records the client-to-client delay in rtt_us (the load generator has no c2c histogram)
// and the server relay time in proc_us.
func (fighter *fighter) countRelayedInput(packet protocol.Packet) {
	fighter.metrics.RecordRTT(nowMicros() - int64(packet.ClientTime))
	fighter.metrics.RecordProc(int64(packet.ServerProcUS))
	fighter.metrics.AddFanoutIn()
}

var packetHandlers = map[protocol.MessageType]func(*fighter, protocol.Packet){
	protocol.TypeEvent:  (*fighter).onEvent,
	protocol.TypeResult: (*fighter).onResult,
}

var eventHandlers = map[protocol.EventKind]func(*fighter, protocol.Packet){
	protocol.EventMatchStart: (*fighter).onMatchStart,
	protocol.EventDesync:     (*fighter).onDesync,
	protocol.EventAck:        (*fighter).onAck,
}

// onAck reads an ack event. 1 byte (the kind) only carries header fields. 5 bytes (the kind and a seq)
// release that seq from the resend queue. Any other length is an invalid packet.
func (fighter *fighter) onAck(packet protocol.Packet) {
	switch len(packet.Payload) {
	case ackHeaderOnlyBytes:
	case ackWithSeqBytes:
		fighter.channel.releaseSeq(binary.LittleEndian.Uint32(packet.Payload[1:]))
	default:
		fighter.metrics.AddError()
	}
}

func (fighter *fighter) onEvent(packet protocol.Packet) {
	if len(packet.Payload) == 0 {
		fighter.metrics.AddError()
		return
	}
	if handler, known := eventHandlers[protocol.EventKind(packet.Payload[0])]; known {
		handler(fighter, packet)
	}
}

func (fighter *fighter) onMatchStart(packet protocol.Packet) {
	if len(packet.Payload) != matchStartPayloadBytes {
		fighter.metrics.AddError()
		return
	}
	info := matchInfo{slot: packet.Payload[1], seed: binary.LittleEndian.Uint32(packet.Payload[2:])}
	fighter.started.fire(func() { fighter.match = info })
}

// onDesync counts a server report of a checksum mismatch. A desync in a bot run is a server fault.
func (fighter *fighter) onDesync(protocol.Packet) { fighter.metrics.AddDesync() }

func (fighter *fighter) onResult(packet protocol.Packet) {
	if len(packet.Payload) != resultReplyPayloadBytes {
		fighter.metrics.AddError()
		return
	}
	if packet.Payload[0] != resultStatusSame {
		fighter.metrics.AddDesync()
	}
	fighter.resulted.fire(nil)
}
