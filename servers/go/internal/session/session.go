// Package session owns player sessions. It checks every packet before a game sees it.
package session

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/applog"
	"mpbench/protocol/metrics"
	"mpbench/servers/go/internal/transport"
)

const (
	IdleTimeout       = 30 * time.Second
	idleSweepInterval = time.Second
	nanosPerMicro     = 1000
	MaxSessions       = 200_000
)

var errSessionLimit = errors.New("session limit reached")

// Listener receives the events of valid sessions. Matchmaking implements it.
type Listener interface {
	OnJoin(player uint32)
	OnPacket(player uint32, packet protocol.Packet, recvAt int64)
	OnLeave(player uint32)
}

type session struct {
	id       uint32
	conn     transport.Conn
	outSeq   atomic.Uint32
	lastSeen atomic.Int64
	reliable *reliability // nil when the scenario or the transport needs no reliability layer
}

type Manager struct {
	scenario    protocol.Scenario
	collector   *metrics.Collector
	listener    Listener
	rejected    applog.Limiter
	maxSessions int
	useReliable bool
	clock       func() int64
	polled      []*session
	mutex       sync.RWMutex
	byID        map[uint32]*session
	byRemote    map[netip.AddrPort]*session
	nextID      uint32
}

func NewManager(scenario protocol.Scenario, collector *metrics.Collector) *Manager {
	return &Manager{
		scenario:    scenario,
		collector:   collector,
		maxSessions: MaxSessions,
		useReliable: reliableScenarios[scenario],
		clock:       transport.Now,
		byID:        make(map[uint32]*session),
		byRemote:    make(map[netip.AddrPort]*session),
	}
}

func (manager *Manager) SetListener(listener Listener) { manager.listener = listener }

func (manager *Manager) OnPacket(from transport.Conn, data []byte, recvAt int64) {
	packet, err := protocol.Decode(data)
	if err != nil {
		manager.collector.AddPacketIn(len(data))
		manager.reject("invalid packet: "+err.Error(), from, "bytes", len(data))
		return
	}
	if manager.isDuplicate(from, packet) {
		return
	}
	manager.collector.AddPacketIn(len(data))
	if packet.Type == protocol.TypeJoin {
		manager.handleJoin(from, packet, recvAt)
		return
	}
	manager.handleSessionPacket(from, packet, recvAt)
}

func (manager *Manager) OnInvalid(from transport.Conn) {
	manager.reject("non-binary WebSocket frame", from)
}

func (manager *Manager) reject(reason string, from transport.Conn, attrs ...any) {
	manager.collector.AddError()
	manager.rejected.Warn("packet rejected", append([]any{"reason", reason, "remote", from.Remote().String()}, attrs...)...)
}

func (manager *Manager) OnClose(from transport.Conn) {
	manager.mutex.RLock()
	found := manager.byRemote[from.Remote()]
	manager.mutex.RUnlock()
	if found != nil {
		manager.remove(found)
	}
}

func (manager *Manager) handleJoin(from transport.Conn, packet protocol.Packet, recvAt int64) {
	if protocol.Scenario(packet.Payload[0]) != manager.scenario {
		manager.reject("join for another scenario", from, "got", packet.Payload[0], "want", uint8(manager.scenario))
		return
	}
	joined, isNew, err := manager.findOrCreate(from)
	if err != nil {
		manager.reject(err.Error(), from)
		return
	}
	if isNew {
		manager.listener.OnJoin(joined.id)
	}
	manager.send(joined, protocol.Packet{Type: protocol.TypeWelcome, ClientTime: packet.ClientTime}, recvAt)
}

// findOrCreate sets lastSeen before the session is visible, so the sweeper cannot remove a new session.
func (manager *Manager) findOrCreate(from transport.Conn) (*session, bool, error) {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	if existing := manager.byRemote[from.Remote()]; existing != nil {
		existing.lastSeen.Store(transport.Now())
		return existing, false, nil
	}
	if len(manager.byID) >= manager.maxSessions {
		return nil, false, errSessionLimit
	}
	created := &session{id: manager.allocateID(), conn: from}
	if manager.useReliable && from.IsLossy() {
		created.reliable = newReliability(manager.clock)
	}
	created.lastSeen.Store(transport.Now())
	manager.byID[created.id] = created
	manager.byRemote[from.Remote()] = created
	manager.collector.AddClients(1)
	slog.Debug("session created", "session", created.id, "remote", from.Remote().String())
	return created, true, nil
}

// allocateID skips 0, which means "no session" on the wire, and IDs still in use after a wrap.
// The caller holds the mutex and has checked the session limit, so a free ID exists.
func (manager *Manager) allocateID() uint32 {
	for {
		manager.nextID++
		if _, inUse := manager.byID[manager.nextID]; manager.nextID != 0 && !inUse {
			return manager.nextID
		}
	}
}

func (manager *Manager) handleSessionPacket(from transport.Conn, packet protocol.Packet, recvAt int64) {
	manager.mutex.RLock()
	found := manager.byID[packet.Session]
	manager.mutex.RUnlock()
	if found == nil {
		manager.reject("unknown session", from, "session", packet.Session, "type", packet.Type.String())
		return
	}
	if found.conn.Remote() != from.Remote() {
		manager.reject("session used from another remote", from, "session", packet.Session)
		return
	}
	found.lastSeen.Store(transport.Now())
	if manager.handleAckEvent(found, packet) {
		return
	}
	manager.listener.OnPacket(found.id, packet, recvAt)
}

func (manager *Manager) Send(player uint32, packet protocol.Packet, recvAt int64) {
	manager.mutex.RLock()
	found := manager.byID[player]
	manager.mutex.RUnlock()
	if found != nil {
		manager.send(found, packet, recvAt)
	}
}

// Reject counts one error for a packet that a game dropped.
func (manager *Manager) Reject(player uint32, reason string) {
	manager.collector.AddError()
	manager.rejected.Warn("packet rejected", "reason", reason, "session", player)
}

func (manager *Manager) send(target *session, packet protocol.Packet, recvAt int64) {
	packet.Version = protocol.Version
	packet.Session = target.id
	if target.reliable != nil {
		packet = target.reliable.stamp(packet)
	} else {
		packet.Seq = target.outSeq.Add(1)
	}
	if recvAt != 0 {
		procUs := (transport.Now() - recvAt) / nanosPerMicro
		packet.ServerProcUS = uint32(max(procUs, 0))
		manager.collector.RecordProc(procUs)
	}
	manager.write(target, packet)
}

// write encodes the packet, sends it and counts it. A resend uses it too.
func (manager *Manager) write(target *session, packet protocol.Packet) {
	wire, err := packet.Encode()
	if err == nil {
		err = target.conn.Send(wire)
	}
	if err != nil {
		manager.collector.AddError()
		manager.rejected.Warn("send failed", "session", target.id, "remote", target.conn.Remote().String(), "error", err)
		return
	}
	manager.collector.AddPacketOut(len(wire))
}

func (manager *Manager) remove(target *session) {
	manager.mutex.Lock()
	_, present := manager.byID[target.id]
	delete(manager.byID, target.id)
	delete(manager.byRemote, target.conn.Remote())
	manager.mutex.Unlock()
	if !present {
		return
	}
	manager.collector.AddClients(-1)
	manager.collector.AddDisconnect()
	slog.Debug("session removed", "session", target.id, "remote", target.conn.Remote().String())
	manager.listener.OnLeave(target.id)
	if err := target.conn.Close(); err != nil {
		slog.Warn("close session connection failed", "session", target.id, "error", err)
	}
}

func (manager *Manager) RunSweeper(ctx context.Context) {
	ticker := time.NewTicker(idleSweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			manager.removeIdle()
		}
	}
}

func (manager *Manager) removeIdle() {
	cutoff := transport.Now() - int64(IdleTimeout)
	manager.mutex.RLock()
	var idle []*session
	for _, candidate := range manager.byID {
		if candidate.lastSeen.Load() < cutoff {
			idle = append(idle, candidate)
		}
	}
	manager.mutex.RUnlock()
	for _, candidate := range idle {
		manager.remove(candidate)
	}
}
