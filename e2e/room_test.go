package e2e

import (
	"bytes"
	"context"
	"encoding/binary"
	"math/rand/v2"
	"testing"

	"github.com/coder/websocket"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	roomFillerSize     = 60
	roomOrderBurst     = 20
	roomOrderMembers   = 5
	shortPingCount     = 2
	markerClientTime   = 7_000_000_000
	leaveClientTime    = 8_000_000_000
	roomClientTimeStep = 1_000
)

// roomMember is one test client that joined a room.
type roomMember struct {
	client  peer
	session uint32
}

func joinRoom(t *testing.T, client peer) protocol.Packet {
	t.Helper()
	return joinScenario(t, client, byte(protocol.ScenarioRoom))
}

// joinMembers connects count WebSocket clients one after the other, so the join order is known.
func joinMembers(t *testing.T, running *server, count int) []roomMember {
	t.Helper()
	members := make([]roomMember, 0, count)
	for range count {
		client := dialWS(t, running.wsURL)
		t.Cleanup(client.close)
		members = append(members, roomMember{client: client, session: joinRoom(t, client).Session})
	}
	return members
}

// roomPayload starts with the sender session (u32 little endian), as SPEC section 1 requires.
func roomPayload(session uint32, filler []byte) []byte {
	payload := binary.LittleEndian.AppendUint32(nil, session)
	return append(payload, filler...)
}

func roomPacket(t *testing.T, sender roomMember, clientTime uint64, payload []byte) []byte {
	t.Helper()
	return mustEncode(t, protocol.Packet{
		Type: protocol.TypePing, Session: sender.session, Seq: 1, ClientTime: clientTime, Payload: payload,
	})
}

func sendRoomPing(t *testing.T, sender roomMember, clientTime uint64, payload []byte) {
	t.Helper()
	sender.client.send(t, roomPacket(t, sender, clientTime, payload))
}

// expectRoomCopy reads one packet and checks that it is the copy of a room ping for this receiver.
func expectRoomCopy(t *testing.T, receiver roomMember, clientTime uint64, payload []byte) {
	t.Helper()
	copyPacket := receivePacket(t, receiver.client)
	if copyPacket.ServerProcUS >= maxPlausibleProcUS {
		t.Fatalf("server_proc_us %d is not plausible: a unit mix-up?", copyPacket.ServerProcUS)
	}
	if copyPacket.Type != protocol.TypePing || copyPacket.Session != receiver.session ||
		copyPacket.ClientTime != clientTime || !bytes.Equal(copyPacket.Payload, payload) {
		t.Fatalf("session %d got a wrong room copy (want client_time %d, %d payload bytes): %+v",
			receiver.session, clientTime, len(payload), copyPacket)
	}
}

// broadcastAndExpect sends one room ping and checks that every listed receiver gets the copy.
func broadcastAndExpect(t *testing.T, sender roomMember, receivers []roomMember, clientTime uint64) {
	t.Helper()
	payload := roomPayload(sender.session, bytes.Repeat([]byte{byte(clientTime)}, roomFillerSize))
	sendRoomPing(t, sender, clientTime, payload)
	for _, receiver := range receivers {
		expectRoomCopy(t, receiver, clientTime, payload)
	}
}

func TestRoomRejectsEchoJoinAndAcceptsRoomJoin(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	wrong := dialWS(t, running.wsURL)
	defer wrong.close()
	wrong.send(t, joinPacket(t, byte(protocol.ScenarioEcho)))
	assertSilent(t, wrong)

	client := dialWS(t, running.wsURL)
	defer client.close()
	if welcome := joinRoom(t, client); welcome.Session == 0 {
		t.Fatalf("room join gave session 0")
	}
}

func TestRoomPingReachesEveryPlayerIncludingSender(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, 2)
	if members[0].session == members[1].session {
		t.Fatalf("both players got session %d", members[0].session)
	}
	broadcastAndExpect(t, members[0], members, otherClientTime)
	broadcastAndExpect(t, members[1], members, otherClientTime+roomClientTimeStep)
}

func TestRoomPingWithOnlyTheSenderSessionIsDelivered(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, 2)
	payload := roomPayload(members[0].session, nil)
	if len(payload) != protocol.RoomSenderBytes {
		t.Fatalf("test payload has %d bytes, want %d", len(payload), protocol.RoomSenderBytes)
	}
	sendRoomPing(t, members[0], otherClientTime, payload)
	for _, member := range members {
		expectRoomCopy(t, member, otherClientTime, payload)
	}
}

func TestRoomKeepsTheOrderOfMessagesFromOneSender(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, roomOrderMembers)
	for burst := range roomOrderBurst {
		sendRoomPing(t, members[0], uint64(burst+1), roomPayload(members[0].session, []byte{byte(burst)}))
	}
	for _, member := range members {
		for burst := range roomOrderBurst {
			expectRoomCopy(t, member, uint64(burst+1), roomPayload(members[0].session, []byte{byte(burst)}))
		}
	}
	for index, sender := range members {
		broadcastAndExpect(t, sender, members, otherClientTime+uint64(index)*roomClientTimeStep)
	}
}

func TestRoomOpensSecondRoomWhenFirstIsFull(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, protocol.RoomSize+1)
	roomOne, lonely := members[:protocol.RoomSize], members[protocol.RoomSize]

	broadcastAndExpect(t, roomOne[0], roomOne, otherClientTime)
	broadcastAndExpect(t, lonely, []roomMember{lonely}, otherClientTime+roomClientTimeStep)

	// The marker proves that the player of room two got nothing from room one, and the reverse.
	broadcastAndExpect(t, roomOne[0], roomOne, markerClientTime)
	assertSilent(t, lonely.client)
}

func TestRoomPingShorterThanSenderSessionGetsNoCopy(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, 2)
	sender := members[0]
	sendRoomPing(t, sender, otherClientTime, nil)
	sendRoomPing(t, sender, otherClientTime, make([]byte, protocol.RoomSenderBytes-1))
	broadcastAndExpect(t, sender, members, markerClientTime)

	lines := waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool {
		return sumErrors(lines) >= shortPingCount
	})
	if got := sumErrors(lines); got != shortPingCount {
		t.Fatalf("server counted %d errors for %d short pings", got, shortPingCount)
	}
	assertSilent(t, members[1].client)
}

func sumErrors(lines []metrics.Line) uint64 {
	var total uint64
	for _, line := range lines {
		total += line.Errors
	}
	return total
}

func TestRoomKeepsServingPlayersAfterOneLeaves(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	members := joinMembers(t, running, 3)
	first, leaver, third := members[0], members[1], members[2]
	broadcastAndExpect(t, first, members, otherClientTime)

	leaver.client.close()
	waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool { return lastClients(lines) == 2 })

	remaining := []roomMember{first, third}
	broadcastAndExpect(t, first, remaining, leaveClientTime)
	broadcastAndExpect(t, third, remaining, leaveClientTime+roomClientTimeStep)
	assertSilent(t, third.client)
}

// TestRoomRandomPacketsDoNotCrashServer is AC3 for the room scenario.
func TestRoomRandomPacketsDoNotCrashServer(t *testing.T) {
	running := startServerFor(t, scenarioRoom)
	noise := dialWS(t, running.wsURL)
	defer func() { noise.close() }()
	random := rand.New(rand.NewPCG(fuzzSeed, fuzzSeed))
	valid := mustEncode(t, protocol.Packet{Type: protocol.TypePing, Session: 1, Seq: 1, Payload: []byte("fuzz")})
	for range fuzzPacketCount {
		noise = sendFuzz(t, running, noise, fuzzPacket(random, valid))
	}

	members := joinMembers(t, running, 2)
	broadcastAndExpect(t, members[0], members, otherClientTime)
}

// sendFuzz writes one packet. A server may close a connection after a bad frame, so it dials again then.
func sendFuzz(t *testing.T, running *server, noise peer, packet []byte) peer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	if err := noise.(*wsPeer).conn.Write(ctx, websocket.MessageBinary, packet); err == nil {
		return noise
	}
	noise.close()
	return dialWS(t, running.wsURL)
}
