package session

import (
	"math"
	"net/netip"
	"testing"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
	"mpbench/servers/go/internal/transport"
)

const (
	noRecvTime        = 0
	testClientTime    = 123_456_789
	unknownSessionID  = 9999
	firstPortOnLoop   = 40001
	secondPortOnLoop  = 40002
	pingPayloadLength = 8
	thirdPortOnLoop   = 40003
	smallSessionLimit = 1
	firstSessionID    = 1
	secondSessionID   = 2
)

type fakeConn struct {
	remote netip.AddrPort
	sent   [][]byte
	closes int
	lossy  bool
}

func newFakeConn(port uint16) *fakeConn {
	return &fakeConn{remote: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port)}
}

func (conn *fakeConn) Remote() netip.AddrPort { return conn.remote }
func (conn *fakeConn) IsLossy() bool          { return conn.lossy }
func (conn *fakeConn) Close() error           { conn.closes++; return nil }
func (conn *fakeConn) Send(data []byte) error {
	conn.sent = append(conn.sent, append([]byte(nil), data...))
	return nil
}

type fakeListener struct {
	joins   []uint32
	packets []uint32
	leaves  []uint32
}

func (listener *fakeListener) OnJoin(player uint32) { listener.joins = append(listener.joins, player) }
func (listener *fakeListener) OnLeave(player uint32) {
	listener.leaves = append(listener.leaves, player)
}
func (listener *fakeListener) OnPacket(player uint32, _ protocol.Packet, _ int64) {
	listener.packets = append(listener.packets, player)
}

func newTestManager() (*Manager, *fakeListener, *metrics.Collector) {
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceServer})
	manager := NewManager(protocol.ScenarioEcho, collector)
	listener := &fakeListener{}
	manager.SetListener(listener)
	return manager, listener, collector
}

func encodeJoin(t *testing.T, scenario protocol.Scenario) []byte {
	t.Helper()
	return encode(t, protocol.Packet{
		Version: protocol.Version, Type: protocol.TypeJoin, ClientTime: testClientTime, Payload: []byte{byte(scenario)},
	})
}

func encodePing(t *testing.T, sessionID uint32) []byte {
	t.Helper()
	return encode(t, protocol.Packet{
		Version: protocol.Version, Type: protocol.TypePing, Session: sessionID, Payload: make([]byte, pingPayloadLength),
	})
}

func encode(t *testing.T, packet protocol.Packet) []byte {
	t.Helper()
	wire, err := packet.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func decodeWelcome(t *testing.T, wire []byte) protocol.Packet {
	t.Helper()
	packet, err := protocol.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}
	if packet.Type != protocol.TypeWelcome {
		t.Fatalf("got type %v, want welcome", packet.Type)
	}
	return packet
}

// joinOnce joins conn and returns the session ID that the server gave.
func joinOnce(t *testing.T, manager *Manager, conn *fakeConn) uint32 {
	t.Helper()
	manager.OnPacket(conn, encodeJoin(t, protocol.ScenarioEcho), noRecvTime)
	return decodeWelcome(t, conn.sent[len(conn.sent)-1]).Session
}

func TestJoinWithRightScenarioSendsWelcomeAndNotifiesListener(t *testing.T) {
	manager, listener, _ := newTestManager()
	conn := newFakeConn(firstPortOnLoop)

	manager.OnPacket(conn, encodeJoin(t, protocol.ScenarioEcho), noRecvTime)

	if len(conn.sent) != 1 {
		t.Fatalf("sent %d packets, want 1 welcome", len(conn.sent))
	}
	welcome := decodeWelcome(t, conn.sent[0])
	if welcome.Session == 0 || welcome.ClientTime != testClientTime {
		t.Fatalf("session %d client_time %d", welcome.Session, welcome.ClientTime)
	}
	if len(listener.joins) != 1 || listener.joins[0] != welcome.Session {
		t.Fatalf("joins %v, want [%d]", listener.joins, welcome.Session)
	}
}

func TestSecondJoinFromSameRemoteRepeatsWelcomeWithoutNewSession(t *testing.T) {
	manager, listener, _ := newTestManager()
	conn := newFakeConn(firstPortOnLoop)
	firstID := joinOnce(t, manager, conn)

	secondID := joinOnce(t, manager, conn)

	if secondID != firstID || len(conn.sent) != 2 {
		t.Fatalf("session ids %d and %d, packets sent %d", firstID, secondID, len(conn.sent))
	}
	if len(listener.joins) != 1 {
		t.Fatalf("OnJoin called %d times, want 1", len(listener.joins))
	}
}

func TestJoinWithWrongScenarioCountsErrorAndSendsNothing(t *testing.T) {
	manager, listener, collector := newTestManager()
	conn := newFakeConn(firstPortOnLoop)

	manager.OnPacket(conn, encodeJoin(t, protocol.ScenarioRoom), noRecvTime)

	if line := collector.Flush(); line.Errors != 1 || line.Clients != 0 {
		t.Fatalf("errors %d clients %d", line.Errors, line.Clients)
	}
	if len(conn.sent) != 0 || len(listener.joins) != 0 {
		t.Fatalf("sent %d, joins %d; want none", len(conn.sent), len(listener.joins))
	}
}

func TestPacketWithUnknownSessionCountsError(t *testing.T) {
	manager, listener, collector := newTestManager()
	conn := newFakeConn(firstPortOnLoop)

	manager.OnPacket(conn, encodePing(t, unknownSessionID), noRecvTime)

	if line := collector.Flush(); line.Errors != 1 {
		t.Fatalf("errors %d, want 1", line.Errors)
	}
	if len(listener.packets) != 0 {
		t.Fatalf("listener got packets %v", listener.packets)
	}
}

func TestPacketFromOtherRemoteIsRejected(t *testing.T) {
	manager, listener, collector := newTestManager()
	owner, intruder := newFakeConn(firstPortOnLoop), newFakeConn(secondPortOnLoop)
	sessionID := joinOnce(t, manager, owner)
	collector.Flush()

	manager.OnPacket(intruder, encodePing(t, sessionID), noRecvTime)

	if line := collector.Flush(); line.Errors != 1 {
		t.Fatalf("errors %d, want 1", line.Errors)
	}
	if len(listener.packets) != 0 {
		t.Fatalf("listener got packets %v", listener.packets)
	}
}

func TestValidSessionPacketReachesListener(t *testing.T) {
	manager, listener, collector := newTestManager()
	conn := newFakeConn(firstPortOnLoop)
	sessionID := joinOnce(t, manager, conn)
	collector.Flush()

	manager.OnPacket(conn, encodePing(t, sessionID), noRecvTime)

	if len(listener.packets) != 1 || listener.packets[0] != sessionID {
		t.Fatalf("listener packets %v, want [%d]", listener.packets, sessionID)
	}
	if line := collector.Flush(); line.Errors != 0 {
		t.Fatalf("errors %d, want 0", line.Errors)
	}
}

func TestMalformedPacketCountsError(t *testing.T) {
	manager, _, collector := newTestManager()

	manager.OnPacket(newFakeConn(firstPortOnLoop), []byte{1, 2, 3}, noRecvTime)

	if line := collector.Flush(); line.Errors != 1 || line.PacketsIn != 1 {
		t.Fatalf("errors %d packets_in %d, want 1 and 1", line.Errors, line.PacketsIn)
	}
}

func TestCloseRemovesSessionAndLeavesOnce(t *testing.T) {
	manager, listener, collector := newTestManager()
	conn := newFakeConn(firstPortOnLoop)
	sessionID := joinOnce(t, manager, conn)

	manager.OnClose(conn)
	manager.OnClose(conn)

	if len(listener.leaves) != 1 || listener.leaves[0] != sessionID {
		t.Fatalf("leaves %v, want [%d]", listener.leaves, sessionID)
	}
	line := collector.Flush()
	if line.Clients != 0 || line.Disconnects != 1 || conn.closes != 1 {
		t.Fatalf("clients %d disconnects %d closes %d", line.Clients, line.Disconnects, conn.closes)
	}
}

func TestRemoveIdleDropsOnlySessionsOlderThanIdleTimeout(t *testing.T) {
	manager, listener, _ := newTestManager()
	idleConn, activeConn := newFakeConn(firstPortOnLoop), newFakeConn(secondPortOnLoop)
	idleID := joinOnce(t, manager, idleConn)
	joinOnce(t, manager, activeConn)
	manager.byID[idleID].lastSeen.Store(transport.Now() - 2*int64(IdleTimeout))

	manager.removeIdle()

	if len(listener.leaves) != 1 || listener.leaves[0] != idleID {
		t.Fatalf("leaves %v, want only [%d]", listener.leaves, idleID)
	}
	if idleConn.closes != 1 || activeConn.closes != 0 {
		t.Fatalf("closes idle %d active %d", idleConn.closes, activeConn.closes)
	}
}

func TestJoinAboveSessionLimitIsRefused(t *testing.T) {
	manager, listener, collector := newTestManager()
	manager.maxSessions = smallSessionLimit
	joinOnce(t, manager, newFakeConn(firstPortOnLoop))
	collector.Flush()
	refused := newFakeConn(secondPortOnLoop)

	manager.OnPacket(refused, encodeJoin(t, protocol.ScenarioEcho), noRecvTime)

	if len(refused.sent) != 0 || len(listener.joins) != 1 {
		t.Fatalf("sent %d, joins %d; want 0 and 1", len(refused.sent), len(listener.joins))
	}
	if line := collector.Flush(); line.Errors != 1 || line.Clients != 1 {
		t.Fatalf("errors %d clients %d, want 1 and 1", line.Errors, line.Clients)
	}
}

func TestJoinAtSessionLimitStillAnswersKnownRemote(t *testing.T) {
	manager, _, _ := newTestManager()
	manager.maxSessions = smallSessionLimit
	conn := newFakeConn(firstPortOnLoop)
	firstID := joinOnce(t, manager, conn)

	if secondID := joinOnce(t, manager, conn); secondID != firstID {
		t.Fatalf("session ids %d and %d, want the same", firstID, secondID)
	}
}

func TestSessionIDSkipsZeroAndIDsInUseAfterWrap(t *testing.T) {
	manager, _, _ := newTestManager()
	if id := joinOnce(t, manager, newFakeConn(firstPortOnLoop)); id != firstSessionID {
		t.Fatalf("first id %d, want %d", id, firstSessionID)
	}
	manager.nextID = math.MaxUint32 - 1

	wrappedID := joinOnce(t, manager, newFakeConn(secondPortOnLoop))
	skippedID := joinOnce(t, manager, newFakeConn(thirdPortOnLoop))

	if wrappedID != math.MaxUint32 || skippedID != secondSessionID {
		t.Fatalf("ids %d and %d, want %d and %d", wrappedID, skippedID, uint32(math.MaxUint32), secondSessionID)
	}
}

func TestNewSessionHasLastSeenBeforeItIsVisible(t *testing.T) {
	manager, _, _ := newTestManager()
	before := transport.Now()

	created, isNew, err := manager.findOrCreate(newFakeConn(firstPortOnLoop))

	if err != nil || !isNew {
		t.Fatalf("isNew %v err %v", isNew, err)
	}
	if lastSeen := created.lastSeen.Load(); lastSeen < before {
		t.Fatalf("lastSeen %d, want at least %d", lastSeen, before)
	}
}
