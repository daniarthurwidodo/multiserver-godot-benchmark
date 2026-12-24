package e2e

import (
	"encoding/binary"
	"time"

	"mpbench/protocol"
)

const (
	ackBitsWidth     = 32
	explicitAckBytes = 5
	retransmitDelay  = protocol.RetransmitMs * time.Millisecond
	ackDelay         = protocol.AckDelayMs * time.Millisecond
)

// pendingSend is a reliable packet that waits for an ack.
type pendingSend struct {
	packet  protocol.Packet
	sentAt  time.Time
	resends int
}

// reliableState is the client side of protocol/SPEC.md "Reliability (UDP, from M3)".
// It does no locking: the caller holds a lock.
type reliableState struct {
	isMuted      bool
	isExpired    bool
	lastSeq      uint32
	highest      uint32
	seen         map[uint32]bool
	pending      map[uint32]*pendingSend
	owesAck      bool
	lastSend     time.Time
	explicitAcks []uint32
}

func newReliableState() *reliableState {
	return &reliableState{seen: map[uint32]bool{}, pending: map[uint32]*pendingSend{}}
}

// stamp gives the packet the next seq and the current ack fields. It keeps a reliable packet for resends.
func (s *reliableState) stamp(packet protocol.Packet, now time.Time) protocol.Packet {
	s.lastSeq++
	packet.Seq = s.lastSeq
	s.fillAck(&packet)
	s.lastSend, s.owesAck = now, false
	if packet.Flags&protocol.FlagReliable != 0 {
		s.pending[packet.Seq] = &pendingSend{packet: packet, sentAt: now}
	}
	return packet
}

// fillAck leaves the ack fields at 0 for a muted client: it never acks.
func (s *reliableState) fillAck(packet *protocol.Packet) {
	packet.Ack, packet.AckBits = 0, 0
	if s.isMuted {
		return
	}
	packet.Ack = s.highest
	for bit := uint32(0); bit < ackBitsWidth && s.highest > bit+1; bit++ {
		if s.seen[s.highest-1-bit] {
			packet.AckBits |= 1 << bit
		}
	}
}

// accept reads the acks of a received packet. It returns false for a packet that it saw before.
func (s *reliableState) accept(packet protocol.Packet) bool {
	s.applyAcks(packet)
	isNew := !s.seen[packet.Seq]
	s.seen[packet.Seq] = true
	s.highest = max(s.highest, packet.Seq)
	if packet.Flags&protocol.FlagReliable == 0 || s.isMuted {
		return isNew
	}
	if isNew {
		s.owesAck = true
	} else {
		s.explicitAcks = append(s.explicitAcks, packet.Seq)
	}
	return isNew
}

func (s *reliableState) applyAcks(packet protocol.Packet) {
	if isAckEvent(packet) && len(packet.Payload) == explicitAckBytes {
		delete(s.pending, binary.LittleEndian.Uint32(packet.Payload[1:]))
	}
	for bit := uint32(0); bit < ackBitsWidth && packet.Ack > bit+1; bit++ {
		if packet.AckBits>>bit&1 == 1 {
			delete(s.pending, packet.Ack-1-bit)
		}
	}
	delete(s.pending, packet.Ack)
}

// due returns the reliable packets that need a resend now. The seq stays the same.
func (s *reliableState) due(now time.Time) []protocol.Packet {
	var resend []protocol.Packet
	for _, item := range s.pending {
		if now.Sub(item.sentAt) < retransmitDelay {
			continue
		}
		item.sentAt = now
		item.resends++
		if item.resends > protocol.RetransmitAttempts {
			s.isExpired = true
			continue
		}
		s.fillAck(&item.packet)
		resend = append(resend, item.packet)
	}
	return resend
}

// takeAcks returns the ack events that the client owes now.
func (s *reliableState) takeAcks(now time.Time) []protocol.Packet {
	var events []protocol.Packet
	if s.owesAck && now.Sub(s.lastSend) >= ackDelay {
		events = append(events, s.stamp(ackEvent(nil), now))
	}
	for _, seq := range s.explicitAcks {
		events = append(events, s.stamp(ackEvent(binary.LittleEndian.AppendUint32(nil, seq)), now))
	}
	s.explicitAcks = nil
	return events
}

// ackEvent builds an ack event. The payload is the kind byte, then an optional seq (SPEC: 1 or 5 bytes).
func ackEvent(seqBytes []byte) protocol.Packet {
	payload := append([]byte{byte(protocol.EventAck)}, seqBytes...)
	return protocol.Packet{Version: protocol.Version, Type: protocol.TypeEvent, Payload: payload}
}

func isAckEvent(packet protocol.Packet) bool {
	return packet.Type == protocol.TypeEvent && len(packet.Payload) > 0 && packet.Payload[0] == byte(protocol.EventAck)
}
