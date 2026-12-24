package loadgen

import (
	"sync"
	"time"

	"mpbench/protocol"
)

const (
	// seenWindow is the number of sequence numbers that the receiver remembers (SPEC: 64).
	seenWindow = 64
	// ackBitsWidth is the number of sequence numbers before ack that ack_bits covers.
	ackBitsWidth = 32
	retransmit   = protocol.RetransmitMs * time.Millisecond
	ackDelay     = protocol.AckDelayMs * time.Millisecond
)

// pendingPacket is a reliable packet that waits for an ack.
type pendingPacket struct {
	packet  protocol.Packet
	sentAt  time.Time
	resends int
}

// reliableChannel is one end of the UDP reliability rules of protocol/SPEC.md ("Reliability").
// A disabled channel (WebSocket) only counts sequence numbers. It is safe for concurrent use.
type reliableChannel struct {
	mutex     sync.Mutex
	now       func() time.Time
	isEnabled bool
	nextSeq   uint32
	highest   uint32
	seenMask  uint64
	pending   []*pendingPacket
	lastSent  time.Time
	isAckOwed bool
	// explicitAcks are the seq values of reliable packets that ack_bits cannot name (see takeExplicitAcks).
	explicitAcks []uint32
}

func newReliableChannel(now func() time.Time, isEnabled bool) *reliableChannel {
	return &reliableChannel{now: now, isEnabled: isEnabled, lastSent: now()}
}

// prepare gives the packet the next seq and the current ack fields. A reliable packet is kept for resends.
func (channel *reliableChannel) prepare(packet protocol.Packet, isReliable bool) protocol.Packet {
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	channel.nextSeq++
	packet.Version = protocol.Version
	packet.Seq = channel.nextSeq
	if !channel.isEnabled {
		return packet
	}
	if isReliable {
		packet.Flags |= protocol.FlagReliable
	}
	channel.stampAck(&packet)
	if isReliable {
		channel.pending = append(channel.pending, &pendingPacket{packet: packet, sentAt: channel.now()})
	}
	return packet
}

// stampAck must run with the mutex held. Every packet that leaves carries the ack, so it pays the owed ack.
func (channel *reliableChannel) stampAck(packet *protocol.Packet) {
	packet.Ack = channel.highest
	packet.AckBits = uint32(channel.seenMask >> 1)
	channel.lastSent = channel.now()
	channel.isAckOwed = false
}

// receive reads the ack fields of a packet from the other side. It returns false for a duplicate.
func (channel *reliableChannel) receive(packet protocol.Packet) bool {
	if !channel.isEnabled {
		return true
	}
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	channel.release(packet.Ack, packet.AckBits)
	isNew := channel.markSeen(packet.Seq)
	if packet.Flags&protocol.FlagReliable != 0 {
		channel.isAckOwed = true
		channel.noteTooOldForAckBits(packet.Seq)
	}
	return isNew
}

// noteTooOldForAckBits must run with the mutex held. A reliable packet (new or duplicate) with a seq more
// than 32 below the highest seq cannot be named by ack_bits, so it needs an explicit ack.
func (channel *reliableChannel) noteTooOldForAckBits(seq uint32) {
	if seq < channel.highest && channel.highest-seq > ackBitsWidth {
		channel.explicitAcks = append(channel.explicitAcks, seq)
	}
}

// takeExplicitAcks returns the seq values that need an ack event with a seq payload, and forgets them.
func (channel *reliableChannel) takeExplicitAcks() []uint32 {
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	taken := channel.explicitAcks
	channel.explicitAcks = nil
	return taken
}

// releaseSeq treats one seq as acked: it comes from an ack event with a seq payload.
func (channel *reliableChannel) releaseSeq(seq uint32) {
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	channel.release(seq, 0)
}

// release drops the pending packets that ack and ack_bits cover.
func (channel *reliableChannel) release(ack, ackBits uint32) {
	kept := channel.pending[:0]
	for _, entry := range channel.pending {
		if !isAcked(entry.packet.Seq, ack, ackBits) {
			kept = append(kept, entry)
		}
	}
	channel.pending = kept
}

func isAcked(seq, ack, ackBits uint32) bool {
	if seq == ack {
		return true
	}
	if seq > ack || ack-seq > ackBitsWidth {
		return false
	}
	return ackBits>>(ack-seq-1)&1 == 1
}

// markSeen records seq in the window of the last 64 sequence numbers. It returns false when seq is a duplicate.
func (channel *reliableChannel) markSeen(seq uint32) bool {
	if seq > channel.highest {
		shift := seq - channel.highest
		if shift >= seenWindow {
			channel.seenMask = 0
		} else {
			channel.seenMask <<= shift
		}
		channel.seenMask |= 1
		channel.highest = seq
		return true
	}
	age := channel.highest - seq
	if age >= seenWindow || channel.seenMask>>age&1 == 1 {
		return false
	}
	channel.seenMask |= 1 << age
	return true
}

// resends returns the reliable packets that are due again. isDead is true when one of them
// has used all resends without an ack: the session is over.
func (channel *reliableChannel) resends() (due []protocol.Packet, isDead bool) {
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	now := channel.now()
	for _, entry := range channel.pending {
		if now.Sub(entry.sentAt) < retransmit {
			continue
		}
		if entry.resends >= protocol.RetransmitAttempts {
			return nil, true
		}
		entry.resends++
		entry.sentAt = now
		channel.stampAck(&entry.packet)
		due = append(due, entry.packet)
	}
	return due, false
}

// isAckDue is true when a reliable packet came in and nothing has left for ack_delay_ms.
func (channel *reliableChannel) isAckDue() bool {
	channel.mutex.Lock()
	defer channel.mutex.Unlock()
	return channel.isEnabled && channel.isAckOwed && channel.now().Sub(channel.lastSent) >= ackDelay
}
