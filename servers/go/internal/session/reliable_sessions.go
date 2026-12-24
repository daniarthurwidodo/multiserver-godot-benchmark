package session

import (
	"context"
	"encoding/binary"
	"log/slog"
	"time"

	"mpbench/protocol"
	"mpbench/servers/go/internal/transport"
)

const reliabilityTick = protocol.AckDelayMs * time.Millisecond / 2

const ackEventSeqBytes = 4

var ackEventPayload = []byte{byte(protocol.EventAck)}

// explicitAckPayload is the ack event payload for one seq: the kind byte and the seq (u32, little-endian).
func explicitAckPayload(seq uint32) []byte {
	return binary.LittleEndian.AppendUint32(ackEventPayload[:1:1], seq)
}

// handleAckEvent reads an ack event of a UDP session. The game never sees it.
// The payload is the kind byte alone, or the kind byte and the seq that the sender can release.
func (manager *Manager) handleAckEvent(found *session, packet protocol.Packet) bool {
	isAck := packet.Type == protocol.TypeEvent && len(packet.Payload) > 0 && packet.Payload[0] == byte(protocol.EventAck)
	if found.reliable == nil || !isAck {
		return false
	}
	payloadBytes := len(packet.Payload) - 1
	if payloadBytes == ackEventSeqBytes {
		found.reliable.release(binary.LittleEndian.Uint32(packet.Payload[1:]))
		return true
	}
	if payloadBytes != 0 {
		manager.reject("ack event payload is not valid", found.conn, "session", found.id, "bytes", len(packet.Payload))
	}
	return true
}

// isDuplicate reads the ack fields of a packet and tells if the session saw its seq before.
// A duplicate counts as nothing: no packets_in, no error.
func (manager *Manager) isDuplicate(from transport.Conn, packet protocol.Packet) bool {
	if !manager.useReliable || packet.Type == protocol.TypeJoin {
		return false
	}
	manager.mutex.RLock()
	found := manager.byID[packet.Session]
	manager.mutex.RUnlock()
	if found == nil || found.reliable == nil || found.conn.Remote() != from.Remote() {
		return false
	}
	return !found.reliable.onReceive(packet)
}

// RunReliability resends reliable packets and sends ack events until ctx ends.
func (manager *Manager) RunReliability(ctx context.Context) {
	if !manager.useReliable {
		return
	}
	ticker := time.NewTicker(reliabilityTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			manager.pollReliable()
		}
	}
}

func (manager *Manager) pollReliable() {
	for _, target := range manager.reliableSessions() {
		manager.service(target)
	}
}

// reliableSessions fills a buffer that only the polling goroutine uses.
func (manager *Manager) reliableSessions() []*session {
	clear(manager.polled)
	manager.polled = manager.polled[:0]
	manager.mutex.RLock()
	defer manager.mutex.RUnlock()
	for _, candidate := range manager.byID {
		if candidate.reliable != nil {
			manager.polled = append(manager.polled, candidate)
		}
	}
	return manager.polled
}

func (manager *Manager) service(target *session) {
	result := target.reliable.poll()
	if result.expired {
		slog.Warn("session ended: reliable packet not acknowledged", "session", target.id, "remote", target.conn.Remote().String())
		manager.remove(target)
		return
	}
	for _, packet := range result.resends {
		manager.write(target, packet)
	}
	for _, seq := range result.explicitAcks {
		manager.send(target, protocol.Packet{Type: protocol.TypeEvent, Payload: explicitAckPayload(seq)}, 0)
	}
	if result.sendAck {
		manager.send(target, protocol.Packet{Type: protocol.TypeEvent, Payload: ackEventPayload}, 0)
	}
}
