package games

import (
	"bytes"
	"slices"

	"mpbench/protocol"
	"mpbench/servers/go/internal/match"
)

const (
	maxWaitingFrames = 8

	reasonInvalidInput    = "fighting input payload is not valid"
	reasonInvalidChecksum = "fighting checksum payload is not valid"
	reasonInvalidResult   = "fighting result payload is not valid"
	reasonEmptyEvent      = "fighting event has no kind byte"
	reasonUnknownEvent    = "fighting event kind is not accepted from a client"
)

// DesyncCounter counts checksum and result mismatches. The metrics collector implements it.
type DesyncCounter interface {
	AddDesync()
}

type fightingPlayer struct {
	id        uint32
	isPresent bool
}

type checksumEntry struct {
	frame uint32
	hash  uint32
	slot  int
}

// message is one packet with the slot of its sender.
type message struct {
	slot   int
	player uint32
	packet protocol.Packet
	recvAt int64
}

// Fighting relays inputs between two players and compares their checksums and results.
// It does not simulate the game.
type Fighting struct {
	output        match.PlayerOutput
	desyncs       DesyncCounter
	seed          uint32
	players       []fightingPlayer
	waiting       []checksumEntry
	results       [protocol.FightingPlayers][]byte
	resultSent    bool
	typeHandlers  map[protocol.MessageType]func(message)
	eventHandlers map[protocol.EventKind]func(message)
}

// NewFighting makes the rules of one match. The seed is the match ID XOR the xorshift32 seed.
func NewFighting(output match.PlayerOutput, desyncs DesyncCounter, matchID uint32) *Fighting {
	fighting := &Fighting{output: output, desyncs: desyncs, seed: matchID ^ protocol.Xorshift32Seed}
	fighting.typeHandlers = map[protocol.MessageType]func(message){
		protocol.TypeInput:  fighting.onInput,
		protocol.TypeEvent:  fighting.onEvent,
		protocol.TypeResult: fighting.onResult,
	}
	fighting.eventHandlers = map[protocol.EventKind]func(message){
		protocol.EventChecksum: fighting.onChecksum,
		protocol.EventAck:      func(message) {},
	}
	return fighting
}

func (fighting *Fighting) OnJoin(player uint32) {
	if len(fighting.players) >= protocol.FightingPlayers {
		return
	}
	fighting.players = append(fighting.players, fightingPlayer{id: player, isPresent: true})
	if len(fighting.players) == protocol.FightingPlayers {
		fighting.startMatch()
	}
}

func (fighting *Fighting) startMatch() {
	for slot := range fighting.players {
		fighting.sendToSlot(slot, reliableEvent(matchStartPayload(slot, fighting.seed)), 0)
	}
}

func (fighting *Fighting) OnLeave(player uint32) {
	if slot := fighting.slotOf(player); slot >= 0 {
		fighting.players[slot].isPresent = false
	}
}

func (fighting *Fighting) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	slot := fighting.slotOf(player)
	handler := fighting.typeHandlers[packet.Type]
	if slot < 0 || handler == nil {
		return
	}
	handler(message{slot: slot, player: player, packet: packet, recvAt: recvAt})
}

func (fighting *Fighting) slotOf(player uint32) int {
	return slices.IndexFunc(fighting.players, func(candidate fightingPlayer) bool { return candidate.id == player })
}

func (fighting *Fighting) sendToSlot(slot int, packet protocol.Packet, recvAt int64) {
	if slot < 0 || slot >= len(fighting.players) || !fighting.players[slot].isPresent {
		return
	}
	fighting.output.Send(fighting.players[slot].id, packet, recvAt)
}

func (fighting *Fighting) broadcast(packet protocol.Packet, trigger message) {
	packet.ClientTime = trigger.packet.ClientTime
	for slot := range fighting.players {
		fighting.sendToSlot(slot, packet, trigger.recvAt)
	}
}

func (fighting *Fighting) onInput(input message) {
	if !isValidInput(input.packet.Payload) {
		fighting.output.Reject(input.player, reasonInvalidInput)
		return
	}
	relayed := protocol.Packet{Type: protocol.TypeInput, ClientTime: input.packet.ClientTime, Payload: input.packet.Payload}
	fighting.sendToSlot(protocol.FightingPlayers-1-input.slot, relayed, input.recvAt)
}

func (fighting *Fighting) onEvent(event message) {
	payload := event.packet.Payload
	if len(payload) == 0 {
		fighting.output.Reject(event.player, reasonEmptyEvent)
		return
	}
	handler := fighting.eventHandlers[protocol.EventKind(payload[0])]
	if handler == nil {
		fighting.output.Reject(event.player, reasonUnknownEvent)
		return
	}
	handler(event)
}

func (fighting *Fighting) onChecksum(event message) {
	if len(event.packet.Payload) != checksumBytes {
		fighting.output.Reject(event.player, reasonInvalidChecksum)
		return
	}
	frame, hash := checksumFields(event.packet.Payload)
	index := slices.IndexFunc(fighting.waiting, func(entry checksumEntry) bool { return entry.frame == frame })
	if index < 0 {
		fighting.holdChecksum(checksumEntry{frame: frame, hash: hash, slot: event.slot})
		return
	}
	first := fighting.waiting[index]
	if first.slot == event.slot {
		return
	}
	fighting.waiting = slices.Delete(fighting.waiting, index, index+1)
	if first.hash != hash {
		fighting.desyncs.AddDesync()
		fighting.broadcast(reliableEvent(desyncPayload(frame)), event)
	}
}

func (fighting *Fighting) holdChecksum(entry checksumEntry) {
	fighting.waiting = append(fighting.waiting, entry)
	if len(fighting.waiting) > maxWaitingFrames {
		fighting.waiting = slices.Delete(fighting.waiting, 0, 1)
	}
}

func (fighting *Fighting) onResult(report message) {
	if len(report.packet.Payload) != resultBytes {
		fighting.output.Reject(report.player, reasonInvalidResult)
		return
	}
	if fighting.results[report.slot] == nil {
		fighting.results[report.slot] = report.packet.Payload
	}
	fighting.finishIfComplete(report)
}

func (fighting *Fighting) finishIfComplete(trigger message) {
	first, second := fighting.results[0], fighting.results[1]
	if first == nil || second == nil || fighting.resultSent {
		return
	}
	fighting.resultSent = true
	status := byte(resultSame)
	if !bytes.Equal(first, second) {
		status = resultDifferent
		fighting.desyncs.AddDesync()
	}
	reply := protocol.Packet{Type: protocol.TypeResult, Flags: protocol.FlagReliable, Payload: resultReplyPayload(status, first)}
	fighting.broadcast(reply, trigger)
}
