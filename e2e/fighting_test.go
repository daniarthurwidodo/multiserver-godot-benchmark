package e2e

import (
	"bytes"
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	scenarioFighting    = "fighting"
	relayInputCount     = 60
	relayClientTimeBase = 9_000_000
	maxRelayProcUS      = 50_000
	// wsOrderGap orders two WebSocket sends. A WebSocket has no ack to wait on.
	wsOrderGap        = 50 * time.Millisecond
	secondMatchID     = 2
	invalidInputCount = 5
	laterClientTime   = 3_000_000
)

var udpVariant = transportCase{name: "udp", dial: func(t *testing.T, running *server) peer { return dialUDP(t, running.udpAddress) }}

// startMatch joins two players one after the other and takes their match_start events.
func startMatch(t *testing.T, running *server, variant transportCase) (*fightClient, *fightClient) {
	t.Helper()
	first := newPlayer(t, running, variant)
	second := newPlayer(t, running, variant)
	first.awaitMatchStart()
	second.awaitMatchStart()
	return first, second
}

// settle waits until the server took the packet. On UDP the ack shows it.
func (c *fightClient) settle(seq uint32) {
	c.t.Helper()
	if !c.isUDP {
		time.Sleep(wsOrderGap)
		return
	}
	if !waitCondition(readTimeout, func() bool { return !c.isPending(seq) }) {
		c.t.Fatalf("server did not ack seq %d", seq)
	}
}

func sumDesyncs(lines []metrics.Line) uint64 {
	var total uint64
	for _, line := range lines {
		total += line.Desyncs
	}
	return total
}

// metricsAfter waits for a metrics line that closes after the moment since. That line counts everything before it.
func metricsAfter(t *testing.T, running *server, since time.Time) []metrics.Line {
	t.Helper()
	return waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool {
		return len(lines) > 0 && lines[len(lines)-1].TsMs >= since.UnixMilli()
	})
}

func TestFightingMatchStartGivesSlotsAndSeed(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			first := newPlayer(t, running, variant)
			first.expectNone(isEventOf(protocol.EventMatchStart), silenceTimeout)
			second := newPlayer(t, running, variant)
			firstStart, secondStart := first.awaitMatchStart(), second.awaitMatchStart()
			assertStartPair(t, firstStart, secondStart, 1)

			third := newPlayer(t, running, variant)
			fourth := newPlayer(t, running, variant)
			thirdStart, fourthStart := third.awaitMatchStart(), fourth.awaitMatchStart()
			assertStartPair(t, thirdStart, fourthStart, secondMatchID)
			if firstStart.seed == thirdStart.seed {
				t.Fatalf("two matches got the same seed %d", firstStart.seed)
			}
		})
	}
}

func assertStartPair(t *testing.T, first, second matchStart, matchID uint32) {
	t.Helper()
	if first.slot != 0 || second.slot != 1 {
		t.Fatalf("slots are %d and %d, want 0 and 1 in arrival order", first.slot, second.slot)
	}
	if first.seed != second.seed || first.seed != matchSeed(matchID) {
		t.Fatalf("seeds are %d and %d, want %d (match %d)", first.seed, second.seed, matchSeed(matchID), matchID)
	}
}

func TestFightingMatchStartIsReliableOnUDP(t *testing.T) {
	running := startServerFor(t, scenarioFighting)
	first := newPlayer(t, running, udpVariant)
	second := newPlayer(t, running, udpVariant)
	for _, player := range []*fightClient{first, second} {
		start := player.mustTake(isEventOf(protocol.EventMatchStart), "match_start")
		if start.Flags&protocol.FlagReliable == 0 {
			t.Fatalf("match_start of session %d has no reliable flag", player.sessionID())
		}
	}
}

func TestFightingRelaysInputUnchangedToTheOtherPlayerOnly(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			sender, receiver := startMatch(t, running, variant)
			wanted := sendRelayInputs(t, sender)
			for range relayInputCount {
				packet := receiver.mustTake(isType(protocol.TypeInput), "relayed input")
				assertRelayedInput(t, packet, receiver.sessionID(), wanted)
			}
			if len(wanted) != 0 {
				t.Fatalf("%d inputs never arrived", len(wanted))
			}
			sender.expectNone(isType(protocol.TypeInput), silenceTimeout)
		})
	}
}

// sendRelayInputs sends inputs with 1 to 4 frames each. It returns the payload for each client_time.
func sendRelayInputs(t *testing.T, sender *fightClient) map[uint64][]byte {
	t.Helper()
	wanted := make(map[uint64][]byte, relayInputCount)
	for frame := range uint32(relayInputCount) {
		count := min(int(frame%protocol.InputRedundancyMax)+1, int(frame)+1)
		clientTime := relayClientTimeBase + uint64(frame)
		wanted[clientTime] = inputPayload(frame, buttonsFor(frame, count))
		sender.sendInput(frame, count, clientTime)
	}
	return wanted
}

func assertRelayedInput(t *testing.T, packet protocol.Packet, session uint32, wanted map[uint64][]byte) {
	t.Helper()
	payload, isExpected := wanted[packet.ClientTime]
	if !isExpected {
		t.Fatalf("relayed input has an unknown client_time %d", packet.ClientTime)
	}
	if packet.Session != session || !bytes.Equal(packet.Payload, payload) {
		t.Fatalf("relayed input differs: session %d (want %d), payload %x (want %x)", packet.Session, session, packet.Payload, payload)
	}
	if packet.ServerProcUS >= maxRelayProcUS {
		t.Fatalf("server_proc_us %d is not below %d", packet.ServerProcUS, maxRelayProcUS)
	}
	delete(wanted, packet.ClientTime)
}

// invalidInputPayloads has one payload for each rule of SPEC "Fighting flow" step 4.
func invalidInputPayloads() [][]byte {
	return [][]byte{
		inputPayload(1, []uint16{1})[:inputHeaderBytes+1],
		append(inputPayload(1, nil), 0, 0),
		inputPayload(4, []uint16{1, 2, 3, 4, 5}),
		append(inputPayload(2, []uint16{1}), 0, 0),
		withCount(inputPayload(3, []uint16{1}), 3),
	}
}

// withCount changes the count byte, so the payload length no longer fits.
func withCount(payload []byte, count byte) []byte {
	payload[inputHeaderBytes-1] = count
	return payload
}

func TestFightingDropsInvalidInputAndKeepsTheConnection(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			sender, receiver := startMatch(t, running, variant)
			invalid := invalidInputPayloads()
			if len(invalid) != invalidInputCount {
				t.Fatalf("test has %d invalid payloads, want %d", len(invalid), invalidInputCount)
			}
			for _, payload := range invalid {
				sender.sendInputPayload(payload, otherClientTime)
			}
			valid := inputPayload(5, buttonsFor(5, 2))
			sender.sendInputPayload(valid, laterClientTime)

			packet := receiver.mustTake(isType(protocol.TypeInput), "valid input after the invalid ones")
			if packet.ClientTime != laterClientTime || !bytes.Equal(packet.Payload, valid) {
				t.Fatalf("receiver got %+v first, want the valid input only", packet)
			}
			receiver.expectNone(isType(protocol.TypeInput), silenceTimeout)
			lines := metricsAfter(t, running, time.Now())
			if got := sumErrors(lines); got != invalidInputCount {
				t.Fatalf("server counted %d errors, want %d", got, invalidInputCount)
			}
		})
	}
}

func TestFightingEqualChecksumsGiveNoDesync(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			first, second := startMatch(t, running, variant)
			seq := first.sendChecksum(firstChecksumFrame, defaultResultHash)
			first.settle(seq)
			second.sendChecksum(firstChecksumFrame, defaultResultHash)
			first.expectNone(isEventOf(protocol.EventDesync), silenceTimeout)
			second.expectNone(isEventOf(protocol.EventDesync), silenceTimeout)
			if got := sumDesyncs(metricsAfter(t, running, time.Now())); got != 0 {
				t.Fatalf("server counted %d desyncs for equal checksums", got)
			}
		})
	}
}

func TestFightingDifferentChecksumsGiveDesyncToBothPlayers(t *testing.T) {
	arrivalOrders := []struct {
		name         string
		isFirstEarly bool
	}{{"first player sends first", true}, {"second player sends first", false}}
	for _, variant := range transportCases {
		for _, order := range arrivalOrders {
			t.Run(variant.name+"/"+order.name, func(t *testing.T) {
				running := startServerFor(t, scenarioFighting)
				first, second := startMatch(t, running, variant)
				early, late := first, second
				if !order.isFirstEarly {
					early, late = second, first
				}
				early.settle(early.sendChecksum(secondChecksumFrame, defaultResultHash))
				late.sendChecksum(secondChecksumFrame, defaultResultHash+1)
				for _, player := range []*fightClient{first, second} {
					if frame := player.awaitDesync(); frame != secondChecksumFrame {
						t.Fatalf("desync names frame %d, want %d", frame, secondChecksumFrame)
					}
				}
				if got := sumDesyncs(metricsAfter(t, running, time.Now())); got != 1 {
					t.Fatalf("server counted %d desyncs, want 1", got)
				}
			})
		}
	}
}

func TestFightingEqualResultsGetStatusSameAndNewMatchStarts(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			first, second := startMatch(t, running, variant)
			first.settle(first.sendResult(defaultResult))
			second.sendResult(defaultResult)
			assertResultReply(t, first, statusSame, defaultResult)
			assertResultReply(t, second, statusSame, defaultResult)
			if got := sumDesyncs(metricsAfter(t, running, time.Now())); got != 0 {
				t.Fatalf("server counted %d desyncs for equal results", got)
			}
			assertNextMatchStarts(t, running, variant, []*fightClient{first, second})
		})
	}
}

func TestFightingDifferentResultsGetStatusDifferentWithFirstFields(t *testing.T) {
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			running := startServerFor(t, scenarioFighting)
			first, second := startMatch(t, running, variant)
			other := resultFields{winner: 0, frame: defaultResult.frame + 1, hash: defaultResult.hash + 1}
			first.settle(first.sendResult(defaultResult))
			second.sendResult(other)
			assertResultReply(t, first, statusDifferent, defaultResult)
			assertResultReply(t, second, statusDifferent, defaultResult)
			if got := sumDesyncs(metricsAfter(t, running, time.Now())); got != 1 {
				t.Fatalf("server counted %d desyncs, want 1", got)
			}
			assertNextMatchStarts(t, running, variant, []*fightClient{first, second})
		})
	}
}

func assertResultReply(t *testing.T, player *fightClient, status byte, fields resultFields) {
	t.Helper()
	reply := player.awaitResult()
	if reply.status != status || reply.fields != fields {
		t.Fatalf("session %d got result %+v, want status %d and fields %+v", player.sessionID(), reply, status, fields)
	}
}

// assertNextMatchStarts closes the finished match and checks that two new players get match 2.
func assertNextMatchStarts(t *testing.T, running *server, variant transportCase, finished []*fightClient) {
	t.Helper()
	for _, player := range finished {
		player.close()
	}
	third, fourth := newPlayer(t, running, variant), newPlayer(t, running, variant)
	assertStartPair(t, third.awaitMatchStart(), fourth.awaitMatchStart(), secondMatchID)
}
