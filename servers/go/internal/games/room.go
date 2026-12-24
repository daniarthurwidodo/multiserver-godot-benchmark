package games

import (
	"slices"

	"mpbench/protocol"
	"mpbench/servers/go/internal/match"
)

const reasonRoomPayloadTooShort = "room ping payload shorter than the sender session"

// Room sends every ping to every member of the room, including the sender.
type Room struct {
	output  match.PlayerOutput
	members []uint32
}

func NewRoom(output match.PlayerOutput) *Room { return &Room{output: output} }

func (room *Room) OnJoin(player uint32) { room.members = append(room.members, player) }

func (room *Room) OnLeave(player uint32) {
	index := slices.Index(room.members, player)
	if index >= 0 {
		room.members = slices.Delete(room.members, index, index+1)
	}
}

func (room *Room) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	if packet.Type != protocol.TypePing {
		return
	}
	if len(packet.Payload) < protocol.RoomSenderBytes {
		room.output.Reject(player, reasonRoomPayloadTooShort)
		return
	}
	message := protocol.Packet{Type: protocol.TypePing, ClientTime: packet.ClientTime, Payload: packet.Payload}
	for _, member := range room.members {
		room.output.Send(member, message, recvAt)
	}
}
