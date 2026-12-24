package e2e

import (
	"encoding/binary"
	"hash/fnv"

	"mpbench/protocol"
)

const (
	inputHeaderBytes     = 5
	matchStartBytes      = 6
	desyncBytes          = 5
	resultReplyBytes     = 10
	statusSame           = 0
	statusDifferent      = 1
	buttonStep           = 31
	fnvInputBytes        = 8
	firstChecksumFrame   = protocol.ChecksumIntervalFrames - 1
	secondChecksumFrame  = 2*protocol.ChecksumIntervalFrames - 1
	someButtons          = 0xA5
	defaultResultWinner  = 1
	defaultResultFrame   = 3600
	defaultResultHash    = 0xC0FFEE11
	defaultChecksumClock = 5_000_000
)

type matchStart struct {
	slot byte
	seed uint32
}

func isType(messageType protocol.MessageType) func(protocol.Packet) bool {
	return func(packet protocol.Packet) bool { return packet.Type == messageType }
}

func isEventOf(kind protocol.EventKind) func(protocol.Packet) bool {
	return func(packet protocol.Packet) bool {
		return packet.Type == protocol.TypeEvent && len(packet.Payload) > 0 && packet.Payload[0] == byte(kind)
	}
}

// matchSeed is SPEC "Fighting flow" step 2: the match ID XOR the xorshift32 seed.
func matchSeed(matchID uint32) uint32 { return matchID ^ protocol.Xorshift32Seed }

func inputPayload(frame uint32, buttons []uint16) []byte {
	payload := binary.LittleEndian.AppendUint32(nil, frame)
	payload = append(payload, byte(len(buttons)))
	for _, button := range buttons {
		payload = binary.LittleEndian.AppendUint16(payload, button)
	}
	return payload
}

// buttonsFor makes the buttons of the frames frame-count+1 to frame. The values follow the frame number.
func buttonsFor(frame uint32, count int) []uint16 {
	buttons := make([]uint16, 0, count)
	for index := range count {
		buttons = append(buttons, uint16(frame)*buttonStep+uint16(index)+someButtons)
	}
	return buttons
}

func checksumPayload(frame, hash uint32) []byte {
	payload := []byte{byte(protocol.EventChecksum)}
	payload = binary.LittleEndian.AppendUint32(payload, frame)
	return binary.LittleEndian.AppendUint32(payload, hash)
}

type resultFields struct {
	winner byte
	frame  uint32
	hash   uint32
}

func (fields resultFields) payload() []byte {
	payload := []byte{fields.winner}
	payload = binary.LittleEndian.AppendUint32(payload, fields.frame)
	return binary.LittleEndian.AppendUint32(payload, fields.hash)
}

var defaultResult = resultFields{winner: defaultResultWinner, frame: defaultResultFrame, hash: defaultResultHash}

// stateHash is the bot checksum of SPEC section 1, step 8: FNV-1a 32 over seed and frame.
func stateHash(seed, frame uint32) uint32 {
	bytes := binary.LittleEndian.AppendUint32(make([]byte, 0, fnvInputBytes), seed)
	bytes = binary.LittleEndian.AppendUint32(bytes, frame)
	hasher := fnv.New32a()
	hasher.Write(bytes)
	return hasher.Sum32()
}

func (c *fightClient) sendInput(frame uint32, count int, clientTime uint64) {
	c.t.Helper()
	c.sendInputPayload(inputPayload(frame, buttonsFor(frame, count)), clientTime)
}

func (c *fightClient) sendInputPayload(payload []byte, clientTime uint64) {
	c.t.Helper()
	c.send(protocol.Packet{Type: protocol.TypeInput, ClientTime: clientTime, Payload: payload})
}

// sendChecksum sends the reliable checksum event and returns its seq.
func (c *fightClient) sendChecksum(frame, hash uint32) uint32 {
	c.t.Helper()
	return c.send(protocol.Packet{
		Type: protocol.TypeEvent, Flags: protocol.FlagReliable, ClientTime: defaultChecksumClock,
		Payload: checksumPayload(frame, hash),
	})
}

// sendResult sends the reliable result and returns its seq.
func (c *fightClient) sendResult(fields resultFields) uint32 {
	c.t.Helper()
	return c.send(protocol.Packet{
		Type: protocol.TypeResult, Flags: protocol.FlagReliable, ClientTime: defaultChecksumClock, Payload: fields.payload(),
	})
}

func (c *fightClient) awaitMatchStart() matchStart {
	c.t.Helper()
	packet := c.mustTake(isEventOf(protocol.EventMatchStart), "match_start")
	if len(packet.Payload) != matchStartBytes {
		c.t.Fatalf("match_start has %d payload bytes, want %d", len(packet.Payload), matchStartBytes)
	}
	return matchStart{slot: packet.Payload[1], seed: binary.LittleEndian.Uint32(packet.Payload[2:])}
}

// awaitDesync returns the frame of the next desync event.
func (c *fightClient) awaitDesync() uint32 {
	c.t.Helper()
	packet := c.mustTake(isEventOf(protocol.EventDesync), "desync")
	if len(packet.Payload) != desyncBytes {
		c.t.Fatalf("desync has %d payload bytes, want %d", len(packet.Payload), desyncBytes)
	}
	return binary.LittleEndian.Uint32(packet.Payload[1:])
}

type resultReply struct {
	status byte
	fields resultFields
}

func (c *fightClient) awaitResult() resultReply {
	c.t.Helper()
	packet := c.mustTake(isType(protocol.TypeResult), "result")
	if len(packet.Payload) != resultReplyBytes {
		c.t.Fatalf("result reply has %d payload bytes, want %d", len(packet.Payload), resultReplyBytes)
	}
	return resultReply{status: packet.Payload[0], fields: resultFields{
		winner: packet.Payload[1],
		frame:  binary.LittleEndian.Uint32(packet.Payload[2:]),
		hash:   binary.LittleEndian.Uint32(packet.Payload[6:]),
	}}
}
