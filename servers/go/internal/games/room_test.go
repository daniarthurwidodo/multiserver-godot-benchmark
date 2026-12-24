package games

import (
	"slices"
	"testing"

	"mpbench/protocol"
)

const (
	testClientTime  = 777
	testReceiveTime = 5_000
	firstPlayer     = 1
	secondPlayer    = 2
	thirdPlayer     = 3
)

type sentPacket struct {
	player uint32
	packet protocol.Packet
	recvAt int64
}

type fakeOutput struct {
	sent    []sentPacket
	reasons []string
}

func (output *fakeOutput) Send(player uint32, packet protocol.Packet, recvAt int64) {
	output.sent = append(output.sent, sentPacket{player: player, packet: packet, recvAt: recvAt})
}

func (output *fakeOutput) Reject(_ uint32, reason string) {
	output.reasons = append(output.reasons, reason)
}

func newRoomWithPlayers(players ...uint32) (*Room, *fakeOutput) {
	output := &fakeOutput{}
	room := NewRoom(output)
	for _, player := range players {
		room.OnJoin(player)
	}
	return room, output
}

func roomPing(payload []byte) protocol.Packet {
	return protocol.Packet{Type: protocol.TypePing, ClientTime: testClientTime, Payload: payload}
}

func receivers(output *fakeOutput) []uint32 {
	var players []uint32
	for _, item := range output.sent {
		players = append(players, item.player)
	}
	return players
}

func TestRoomSendsToEveryMemberInJoinOrderIncludingSender(t *testing.T) {
	room, output := newRoomWithPlayers(firstPlayer, secondPlayer, thirdPlayer)
	payload := []byte{0, 0, 0, secondPlayer, 9, 9}
	room.OnPacket(secondPlayer, roomPing(payload), testReceiveTime)

	want := []uint32{firstPlayer, secondPlayer, thirdPlayer}
	if got := receivers(output); !slices.Equal(got, want) {
		t.Fatalf("receivers = %v, want %v", got, want)
	}
	for _, item := range output.sent {
		if item.packet.Type != protocol.TypePing || item.packet.ClientTime != testClientTime {
			t.Errorf("packet = %+v, want a ping with the same client time", item.packet)
		}
		if !slices.Equal(item.packet.Payload, payload) {
			t.Errorf("payload = %v, want %v", item.packet.Payload, payload)
		}
		if item.recvAt != testReceiveTime {
			t.Errorf("recvAt = %d, want %d", item.recvAt, testReceiveTime)
		}
	}
}

func TestRoomDropsShortPayloadAndReportsOneError(t *testing.T) {
	room, output := newRoomWithPlayers(firstPlayer, secondPlayer)
	shortPayload := make([]byte, protocol.RoomSenderBytes-1)
	room.OnPacket(firstPlayer, roomPing(shortPayload), testReceiveTime)

	if len(output.sent) != 0 {
		t.Errorf("sent %d packets, want 0", len(output.sent))
	}
	if len(output.reasons) != 1 {
		t.Errorf("rejects = %d, want 1", len(output.reasons))
	}
}

func TestRoomAcceptsPayloadOfExactlySenderBytes(t *testing.T) {
	room, output := newRoomWithPlayers(firstPlayer)
	room.OnPacket(firstPlayer, roomPing(make([]byte, protocol.RoomSenderBytes)), testReceiveTime)

	if len(output.sent) != 1 || len(output.reasons) != 0 {
		t.Errorf("sent %d, rejects %d, want 1 and 0", len(output.sent), len(output.reasons))
	}
}

func TestRoomIgnoresPacketsThatAreNotPings(t *testing.T) {
	room, output := newRoomWithPlayers(firstPlayer)
	room.OnPacket(firstPlayer, protocol.Packet{Type: protocol.TypeWelcome, Payload: make([]byte, 8)}, testReceiveTime)

	if len(output.sent) != 0 || len(output.reasons) != 0 {
		t.Errorf("sent %d, rejects %d, want 0 and 0", len(output.sent), len(output.reasons))
	}
}

func TestRoomStopsDeliveryToPlayerThatLeft(t *testing.T) {
	room, output := newRoomWithPlayers(firstPlayer, secondPlayer, thirdPlayer)
	room.OnLeave(secondPlayer)
	room.OnLeave(secondPlayer)
	room.OnPacket(firstPlayer, roomPing(make([]byte, protocol.RoomSenderBytes)), testReceiveTime)

	want := []uint32{firstPlayer, thirdPlayer}
	if got := receivers(output); !slices.Equal(got, want) {
		t.Fatalf("receivers = %v, want %v", got, want)
	}
}
