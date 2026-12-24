package games

import (
	"encoding/binary"
	"slices"
	"testing"

	"mpbench/protocol"
)

const (
	testMatchID  = 7
	testFrame    = 59
	testHash     = 0xCAFEBABE
	otherHash    = 0xDEADBEEF
	firstSlot    = 0
	secondSlot   = 1
	checksumTime = 4242
)

type desyncCounterFake struct{ count int }

func (counter *desyncCounterFake) AddDesync() { counter.count++ }

func newFightingMatch(t *testing.T) (*Fighting, *fakeOutput, *desyncCounterFake) {
	t.Helper()
	output, counter := &fakeOutput{}, &desyncCounterFake{}
	fighting := NewFighting(output, counter, testMatchID)
	fighting.OnJoin(firstPlayer)
	fighting.OnJoin(secondPlayer)
	output.sent = nil
	return fighting, output, counter
}

func inputPacket(count int) protocol.Packet {
	payload := binary.LittleEndian.AppendUint32(nil, 10)
	payload = append(payload, byte(count))
	for range count {
		payload = append(payload, 1, 0)
	}
	return protocol.Packet{Type: protocol.TypeInput, ClientTime: testClientTime, Payload: payload}
}

func checksumPacket(frame, hash uint32) protocol.Packet {
	payload := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventChecksum)}, frame)
	payload = binary.LittleEndian.AppendUint32(payload, hash)
	return protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, ClientTime: checksumTime, Payload: payload}
}

func resultPacket(winner byte, frame, hash uint32) protocol.Packet {
	payload := binary.LittleEndian.AppendUint32([]byte{winner}, frame)
	payload = binary.LittleEndian.AppendUint32(payload, hash)
	return protocol.Packet{Type: protocol.TypeResult, Flags: protocol.FlagReliable, Payload: payload}
}

func TestMatchStartGoesToBothPlayersOnlyAfterTheSecondJoin(t *testing.T) {
	output := &fakeOutput{}
	fighting := NewFighting(output, &desyncCounterFake{}, testMatchID)
	fighting.OnJoin(firstPlayer)
	if len(output.sent) != 0 {
		t.Fatalf("sent %d packets after one join, want 0", len(output.sent))
	}
	fighting.OnJoin(secondPlayer)

	if got := receivers(output); !slices.Equal(got, []uint32{firstPlayer, secondPlayer}) {
		t.Fatalf("receivers %v", got)
	}
	wantSeed := uint32(testMatchID) ^ protocol.Xorshift32Seed
	for slot, item := range output.sent {
		packet := item.packet
		if packet.Type != protocol.TypeEvent || packet.Flags != protocol.FlagReliable {
			t.Fatalf("packet %+v, want a reliable event", packet)
		}
		if packet.Payload[0] != byte(protocol.EventMatchStart) || int(packet.Payload[1]) != slot {
			t.Fatalf("payload %v, want match_start for slot %d", packet.Payload, slot)
		}
		if seed := binary.LittleEndian.Uint32(packet.Payload[2:]); seed != wantSeed || len(packet.Payload) != 6 {
			t.Fatalf("seed %d length %d, want %d and 6", seed, len(packet.Payload), wantSeed)
		}
	}
}

func TestInputGoesToTheOtherPlayerOnlyAndKeepsPayloadAndClientTime(t *testing.T) {
	fighting, output, _ := newFightingMatch(t)
	packet := inputPacket(protocol.InputRedundancyMax)

	fighting.OnPacket(firstPlayer, packet, testReceiveTime)

	if len(output.sent) != 1 || output.sent[0].player != secondPlayer {
		t.Fatalf("sent %+v, want one packet for the second player", output.sent)
	}
	relayed := output.sent[0]
	if relayed.packet.Type != protocol.TypeInput || relayed.packet.ClientTime != testClientTime || !slices.Equal(relayed.packet.Payload, packet.Payload) {
		t.Fatalf("relayed %+v, want the same input", relayed.packet)
	}
	if relayed.recvAt != testReceiveTime {
		t.Fatalf("recvAt %d, want %d", relayed.recvAt, testReceiveTime)
	}
	fighting.OnPacket(secondPlayer, packet, testReceiveTime)
	if output.sent[1].player != firstPlayer {
		t.Fatal("the second player's input must go to the first player")
	}
}

func TestInvalidInputIsDroppedWithOneError(t *testing.T) {
	good := inputPacket(2)
	cases := map[string][]byte{
		"empty":           {},
		"shorter than 7":  good.Payload[:6],
		"count zero":      {0, 0, 0, 0, 0, 1, 0},
		"count above max": append(inputPacket(4).Payload[:4:4], 5, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0),
		"too long":        append(slices.Clone(good.Payload), 0),
		"too short":       good.Payload[:len(good.Payload)-1],
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			fighting, output, _ := newFightingMatch(t)
			fighting.OnPacket(firstPlayer, protocol.Packet{Type: protocol.TypeInput, Payload: payload}, testReceiveTime)
			if len(output.sent) != 0 || len(output.reasons) != 1 {
				t.Fatalf("sent %d, rejects %d, want 0 and 1", len(output.sent), len(output.reasons))
			}
		})
	}
}

func TestInputToAPlayerThatLeftIsNotSentAndIsNotAnError(t *testing.T) {
	fighting, output, _ := newFightingMatch(t)
	fighting.OnLeave(secondPlayer)

	fighting.OnPacket(firstPlayer, inputPacket(1), testReceiveTime)

	if len(output.sent) != 0 || len(output.reasons) != 0 {
		t.Fatalf("sent %d, rejects %d, want 0 and 0", len(output.sent), len(output.reasons))
	}
}

func TestEqualChecksumsAreForgottenWithoutDesync(t *testing.T) {
	fighting, output, counter := newFightingMatch(t)
	fighting.OnPacket(firstPlayer, checksumPacket(testFrame, testHash), testReceiveTime)
	fighting.OnPacket(secondPlayer, checksumPacket(testFrame, testHash), testReceiveTime)

	if counter.count != 0 || len(output.sent) != 0 || len(fighting.waiting) != 0 {
		t.Fatalf("desyncs %d sent %d waiting %d, want 0 0 0", counter.count, len(output.sent), len(fighting.waiting))
	}
	fighting.OnPacket(firstPlayer, checksumPacket(testFrame, testHash), testReceiveTime)
	fighting.OnPacket(secondPlayer, checksumPacket(testFrame, otherHash), testReceiveTime)
	if counter.count != 1 {
		t.Fatalf("desyncs %d, want 1: the first pair must be forgotten", counter.count)
	}
}

func TestDifferentChecksumsCountOneDesyncAndTellBothPlayers(t *testing.T) {
	fighting, output, counter := newFightingMatch(t)
	fighting.OnPacket(firstPlayer, checksumPacket(testFrame, testHash), testReceiveTime)
	fighting.OnPacket(secondPlayer, checksumPacket(testFrame, otherHash), testReceiveTime)

	if counter.count != 1 {
		t.Fatalf("desyncs %d, want 1", counter.count)
	}
	if got := receivers(output); !slices.Equal(got, []uint32{firstPlayer, secondPlayer}) {
		t.Fatalf("receivers %v, want both players", got)
	}
	for _, item := range output.sent {
		wantPayload := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventDesync)}, testFrame)
		if item.packet.Flags != protocol.FlagReliable || !slices.Equal(item.packet.Payload, wantPayload) {
			t.Fatalf("packet %+v, want a reliable desync event for frame %d", item.packet, testFrame)
		}
	}
}

func TestWaitingChecksumListIsBoundedAndDropsTheOldestFrame(t *testing.T) {
	fighting, _, counter := newFightingMatch(t)
	for frame := range uint32(maxWaitingFrames + 1) {
		fighting.OnPacket(firstPlayer, checksumPacket(frame, testHash), testReceiveTime)
	}
	if len(fighting.waiting) != maxWaitingFrames {
		t.Fatalf("waiting %d, want %d", len(fighting.waiting), maxWaitingFrames)
	}

	fighting.OnPacket(secondPlayer, checksumPacket(0, otherHash), testReceiveTime)
	if counter.count != 0 {
		t.Fatal("frame 0 was dropped, it must not be compared")
	}
	fighting.OnPacket(secondPlayer, checksumPacket(2, otherHash), testReceiveTime)
	if counter.count != 1 {
		t.Fatalf("desyncs %d, want 1 for frame 2", counter.count)
	}
}

func TestRepeatedChecksumOfTheSamePlayerDoesNotCompareWithItself(t *testing.T) {
	fighting, _, counter := newFightingMatch(t)
	fighting.OnPacket(firstPlayer, checksumPacket(testFrame, testHash), testReceiveTime)
	fighting.OnPacket(firstPlayer, checksumPacket(testFrame, otherHash), testReceiveTime)
	if counter.count != 0 || len(fighting.waiting) != 1 {
		t.Fatalf("desyncs %d waiting %d, want 0 and 1", counter.count, len(fighting.waiting))
	}
}

func TestInvalidChecksumAndEventsAreRejected(t *testing.T) {
	bad := []protocol.Packet{
		{Type: protocol.TypeEvent, Payload: nil},
		{Type: protocol.TypeEvent, Payload: []byte{byte(protocol.EventMatchStart), 0, 0, 0, 0}},
		{Type: protocol.TypeEvent, Payload: checksumPacket(1, 1).Payload[:8]},
		{Type: protocol.TypeResult, Payload: make([]byte, resultBytes-1)},
	}
	for _, packet := range bad {
		fighting, output, _ := newFightingMatch(t)
		fighting.OnPacket(firstPlayer, packet, testReceiveTime)
		if len(output.reasons) != 1 || len(output.sent) != 0 {
			t.Fatalf("packet %+v: rejects %d sent %d, want 1 and 0", packet, len(output.reasons), len(output.sent))
		}
	}
}

func TestAckEventIsIgnored(t *testing.T) {
	fighting, output, _ := newFightingMatch(t)
	fighting.OnPacket(firstPlayer, protocol.Packet{Type: protocol.TypeEvent, Payload: []byte{byte(protocol.EventAck)}}, testReceiveTime)
	if len(output.sent) != 0 || len(output.reasons) != 0 {
		t.Fatalf("sent %d rejects %d, want 0 and 0", len(output.sent), len(output.reasons))
	}
}

func TestEqualResultsAnswerBothPlayersWithStatusZero(t *testing.T) {
	fighting, output, counter := newFightingMatch(t)
	report := resultPacket(1, 599, testHash)
	fighting.OnPacket(firstPlayer, report, testReceiveTime)
	if len(output.sent) != 0 {
		t.Fatal("the server must wait for the second result")
	}
	fighting.OnPacket(secondPlayer, report, testReceiveTime)

	if counter.count != 0 || len(output.sent) != 2 {
		t.Fatalf("desyncs %d sent %d, want 0 and 2", counter.count, len(output.sent))
	}
	wantPayload := append([]byte{resultSame}, report.Payload...)
	for _, item := range output.sent {
		if item.packet.Type != protocol.TypeResult || item.packet.Flags != protocol.FlagReliable || !slices.Equal(item.packet.Payload, wantPayload) {
			t.Fatalf("packet %+v, want a reliable result with status 0", item.packet)
		}
	}
}

func TestDifferentResultsCountDesyncAndSendFirstPlayersFields(t *testing.T) {
	fighting, output, counter := newFightingMatch(t)
	first, second := resultPacket(0, 599, testHash), resultPacket(1, 599, otherHash)
	fighting.OnPacket(secondPlayer, second, testReceiveTime)
	fighting.OnPacket(firstPlayer, first, testReceiveTime)

	if counter.count != 1 || len(output.sent) != 2 {
		t.Fatalf("desyncs %d sent %d, want 1 and 2", counter.count, len(output.sent))
	}
	wantPayload := append([]byte{resultDifferent}, first.Payload...)
	if !slices.Equal(output.sent[0].packet.Payload, wantPayload) {
		t.Fatalf("payload %v, want %v", output.sent[0].packet.Payload, wantPayload)
	}
}

func TestResultIsAnsweredOnce(t *testing.T) {
	fighting, output, _ := newFightingMatch(t)
	report := resultPacket(0, 599, testHash)
	fighting.OnPacket(firstPlayer, report, testReceiveTime)
	fighting.OnPacket(secondPlayer, report, testReceiveTime)
	fighting.OnPacket(secondPlayer, report, testReceiveTime)
	if len(output.sent) != 2 {
		t.Fatalf("sent %d, want 2", len(output.sent))
	}
}

func TestPacketsFromAnUnknownPlayerAreIgnored(t *testing.T) {
	fighting, output, _ := newFightingMatch(t)
	fighting.OnPacket(thirdPlayer, inputPacket(1), testReceiveTime)
	if len(output.sent) != 0 || len(output.reasons) != 0 {
		t.Fatalf("sent %d rejects %d, want 0 and 0", len(output.sent), len(output.reasons))
	}
}
