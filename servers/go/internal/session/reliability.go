package session

import (
	"slices"
	"sync"
	"time"

	"mpbench/protocol"
)

const (
	retransmitInterval = int64(protocol.RetransmitMs * time.Millisecond)
	ackDelay           = int64(protocol.AckDelayMs * time.Millisecond)
	receiveWindowSize  = 64
	ackBitsCount       = 32
)

// reliableScenarios are the scenarios that use the UDP reliability layer. See SPEC.md "Reliability".
var reliableScenarios = map[protocol.Scenario]bool{
	protocol.ScenarioFighting: true,
}

type pendingPacket struct {
	packet     protocol.Packet
	lastSentAt int64
	resends    int
}

type pollResult struct {
	resends      []protocol.Packet
	explicitAcks []uint32
	sendAck      bool
	expired      bool
}

// reliability is the state of one UDP session: sequence numbers, acks and resends.
// The clock returns nanoseconds. A test can replace it.
type reliability struct {
	mutex      sync.Mutex
	clock      func() int64
	nextSeq    uint32
	highest    uint32 // highest seq received, 0 before the first packet
	window     uint64 // bit i = the packet highest-i arrived
	ackPending bool
	lastSentAt int64
	pending    []pendingPacket
	// explicitAcks are seqs that ack_bits can no longer name (more than 32 below highest).
	explicitAcks []uint32
}

func newReliability(clock func() int64) *reliability {
	return &reliability{clock: clock, lastSentAt: clock()}
}

// stamp gives the packet its seq and ack fields. It keeps a reliable packet for resend.
func (state *reliability) stamp(packet protocol.Packet) protocol.Packet {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	now := state.clock()
	state.nextSeq++
	packet.Seq = state.nextSeq
	state.fillAck(&packet)
	state.markSent(now)
	if packet.Flags&protocol.FlagReliable != 0 {
		state.pending = append(state.pending, pendingPacket{packet: packet, lastSentAt: now})
	}
	return packet
}

// onReceive reads the ack fields and records the seq. It returns false for a duplicate.
func (state *reliability) onReceive(packet protocol.Packet) bool {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	state.acknowledge(packet.Ack, packet.AckBits)
	if packet.Flags&protocol.FlagReliable != 0 {
		state.ackPending = true
	}
	isNew := state.record(packet.Seq)
	if packet.Flags&protocol.FlagReliable != 0 && int32(state.highest-packet.Seq) > ackBitsCount {
		state.explicitAcks = append(state.explicitAcks, packet.Seq)
	}
	return isNew
}

// release removes one packet from the resend queue. An explicit ack event calls it.
func (state *reliability) release(seq uint32) {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	state.pending = slices.DeleteFunc(state.pending, func(entry pendingPacket) bool { return entry.packet.Seq == seq })
}

// poll returns the packets to resend and tells if an ack event is due or the session is dead.
func (state *reliability) poll() pollResult {
	state.mutex.Lock()
	defer state.mutex.Unlock()
	now := state.clock()
	result := pollResult{explicitAcks: state.explicitAcks}
	state.explicitAcks = nil
	for index := range state.pending {
		entry := &state.pending[index]
		if now-entry.lastSentAt < retransmitInterval {
			continue
		}
		if entry.resends >= protocol.RetransmitAttempts {
			return pollResult{expired: true}
		}
		entry.resends++
		entry.lastSentAt = now
		state.fillAck(&entry.packet)
		result.resends = append(result.resends, entry.packet)
	}
	if len(result.resends) > 0 {
		state.markSent(now)
	}
	result.sendAck = state.ackPending && now-state.lastSentAt >= ackDelay
	return result
}

func (state *reliability) markSent(now int64) {
	state.lastSentAt = now
	state.ackPending = false
}

func (state *reliability) fillAck(packet *protocol.Packet) {
	packet.Ack = state.highest
	packet.AckBits = uint32(state.window >> 1)
}

func (state *reliability) acknowledge(ack, ackBits uint32) {
	kept := state.pending[:0]
	for _, entry := range state.pending {
		if !covers(ack, ackBits, entry.packet.Seq) {
			kept = append(kept, entry)
		}
	}
	clear(state.pending[len(kept):])
	state.pending = kept
}

// covers tells if seq is the ack itself or one of the 32 packets before it that ackBits marks.
func covers(ack, ackBits, seq uint32) bool {
	behind := ack - seq
	if behind == 0 {
		return true
	}
	return behind <= ackBitsCount && ackBits>>(behind-1)&1 == 1
}

// record returns false when seq was seen before or is older than the receive window.
func (state *reliability) record(seq uint32) bool {
	if seq == 0 {
		return true
	}
	if state.highest == 0 {
		state.highest, state.window = seq, 1
		return true
	}
	if ahead := int32(seq - state.highest); ahead > 0 {
		state.advance(seq, uint32(ahead))
		return true
	}
	age := state.highest - seq
	if age >= receiveWindowSize || state.window&(1<<age) != 0 {
		return false
	}
	state.window |= 1 << age
	return true
}

func (state *reliability) advance(seq, shift uint32) {
	state.highest = seq
	if shift >= receiveWindowSize {
		state.window = 1
		return
	}
	state.window = state.window<<shift | 1
}
