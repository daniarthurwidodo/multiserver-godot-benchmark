package e2e

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	pingCount          = 20
	pingPayloadSize    = 64
	fuzzPacketCount    = 100_000
	fuzzSeed           = 20261224
	fuzzMaxLength      = protocol.MaxPacketBytes + 1
	wrongScenario      = byte(protocol.ScenarioRacing)
	otherClientTime    = 1_000_000
	maxPlausibleProcUS = 1_000_000
)

func mustEncode(t *testing.T, packet protocol.Packet) []byte {
	t.Helper()
	packet.Version = protocol.Version
	wire, err := packet.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func joinPacket(t *testing.T, scenario byte) []byte {
	return mustEncode(t, protocol.Packet{Type: protocol.TypeJoin, Seq: 1, ClientTime: otherClientTime, Payload: []byte{scenario}})
}

func receivePacket(t *testing.T, client peer) protocol.Packet {
	t.Helper()
	data, err := client.receive(readTimeout)
	if err != nil {
		t.Fatalf("no reply: %v", err)
	}
	packet, err := protocol.Decode(data)
	if err != nil {
		t.Fatalf("reply does not decode: %v", err)
	}
	return packet
}

func join(t *testing.T, client peer) protocol.Packet {
	t.Helper()
	return joinScenario(t, client, byte(protocol.ScenarioEcho))
}

func joinScenario(t *testing.T, client peer, scenario byte) protocol.Packet {
	t.Helper()
	client.send(t, joinPacket(t, scenario))
	welcome := receivePacket(t, client)
	if welcome.Type != protocol.TypeWelcome || welcome.Session == 0 || welcome.ClientTime != otherClientTime {
		t.Fatalf("bad welcome: %+v", welcome)
	}
	return welcome
}

func ping(t *testing.T, client peer, session uint32, seq uint32) protocol.Packet {
	t.Helper()
	payload := bytes.Repeat([]byte{byte(seq)}, pingPayloadSize)
	client.send(t, mustEncode(t, protocol.Packet{
		Type: protocol.TypePing, Session: session, Seq: seq, ClientTime: uint64(seq) << 40, Payload: payload,
	}))
	reply := receivePacket(t, client)
	if reply.ServerProcUS >= maxPlausibleProcUS {
		t.Fatalf("server_proc_us %d is not plausible: a unit mix-up?", reply.ServerProcUS)
	}
	if reply.Type != protocol.TypePing || reply.Session != session ||
		reply.ClientTime != uint64(seq)<<40 || !bytes.Equal(reply.Payload, payload) {
		t.Fatalf("bad echo: %+v", reply)
	}
	return reply
}

// assertSilent ends the test of a client: a WebSocket read that times out closes the connection.
func assertSilent(t *testing.T, client peer) {
	t.Helper()
	if data, err := client.receive(silenceTimeout); err == nil {
		t.Fatalf("server answered an invalid packet: %x", data)
	}
}

func TestJoinAndEcho(t *testing.T) {
	running := startServer(t)
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			client := variant.dial(t, running)
			defer client.close()
			welcome := join(t, client)
			for seq := uint32(1); seq <= pingCount; seq++ {
				reply := ping(t, client, welcome.Session, seq)
				if reply.Seq <= welcome.Seq {
					t.Fatalf("reply seq %d does not grow after %d", reply.Seq, welcome.Seq)
				}
			}
		})
	}
}

func TestTwoClientsGetOwnSessions(t *testing.T) {
	running := startServer(t)
	first, second := dialUDP(t, running.udpAddress), dialUDP(t, running.udpAddress)
	defer first.close()
	defer second.close()
	firstWelcome, secondWelcome := join(t, first), join(t, second)
	if firstWelcome.Session == secondWelcome.Session {
		t.Fatalf("both clients got session %d", firstWelcome.Session)
	}
	ping(t, first, firstWelcome.Session, 1)
	ping(t, second, secondWelcome.Session, 1)
	if again := join(t, first); again.Session != firstWelcome.Session {
		t.Fatalf("join again gave session %d, want %d", again.Session, firstWelcome.Session)
	}
}

func TestInvalidPacketsGetNoReply(t *testing.T) {
	running := startServer(t)
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			client := variant.dial(t, running)
			defer client.close()
			welcome := join(t, client)
			valid := mustEncode(t, protocol.Packet{Type: protocol.TypePing, Session: welcome.Session, Seq: 1})
			for _, bad := range invalidPackets(t, valid) {
				client.send(t, bad)
			}
			client.send(t, joinPacket(t, wrongScenario))
			ping(t, client, welcome.Session, 2)
			assertSilent(t, client)
		})
	}
}

func invalidPackets(t *testing.T, valid []byte) [][]byte {
	t.Helper()
	wrongVersion := append([]byte{}, valid...)
	wrongVersion[0] = protocol.Version + 1
	unknownType := append([]byte{}, valid...)
	unknownType[1] = 0xFF
	reservedFlag := append([]byte{}, valid...)
	reservedFlag[2] = protocol.FlagFragment
	unknownSession := append([]byte{}, valid...)
	unknownSession[3] ^= 0xFF
	oversize := append(append([]byte{}, valid...), make([]byte, protocol.MaxPacketBytes)...)[:protocol.MaxPacketBytes+1]
	return [][]byte{{}, valid[:protocol.HeaderBytes-1], wrongVersion, unknownType, reservedFlag,
		unknownSession, oversize, mustEncode(t, protocol.Packet{Type: protocol.TypeWelcome, Session: 1})}
}

func TestOtherAddressCannotUseSession(t *testing.T) {
	running := startServer(t)
	owner, thief := dialUDP(t, running.udpAddress), dialUDP(t, running.udpAddress)
	defer owner.close()
	defer thief.close()
	welcome := join(t, owner)
	thief.send(t, mustEncode(t, protocol.Packet{Type: protocol.TypePing, Session: welcome.Session, Seq: 1}))
	assertSilent(t, thief)
	ping(t, owner, welcome.Session, 2)
}

func TestWebSocketCloseEndsSession(t *testing.T) {
	running := startServer(t)
	client := dialWS(t, running.wsURL)
	join(t, client)
	opened := waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool { return lastClients(lines) == 1 })
	if lastClients(opened) != 1 {
		t.Fatalf("server shows %d clients after join, want 1", lastClients(opened))
	}
	client.close()
	lines := waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool { return lastClients(lines) == 0 })
	if lastClients(lines) != 0 || sumDisconnects(lines) != 1 {
		t.Fatalf("clients %d disconnects %d, want 0 and 1", lastClients(lines), sumDisconnects(lines))
	}
}

func lastClients(lines []metrics.Line) int64 {
	if len(lines) == 0 {
		return -1
	}
	return lines[len(lines)-1].Clients
}

func sumDisconnects(lines []metrics.Line) uint64 {
	var total uint64
	for _, line := range lines {
		total += line.Disconnects
	}
	return total
}

// TestRandomPacketsDoNotCrashServer is AC3: random and cut packets, then a join still works.
func TestRandomPacketsDoNotCrashServer(t *testing.T) {
	running := startServer(t)
	for _, variant := range transportCases {
		t.Run(variant.name, func(t *testing.T) {
			noise := variant.dial(t, running)
			defer noise.close()
			random := rand.New(rand.NewPCG(fuzzSeed, fuzzSeed))
			valid := mustEncode(t, protocol.Packet{Type: protocol.TypePing, Session: 1, Seq: 1, Payload: []byte("fuzz")})
			for range fuzzPacketCount {
				noise.send(t, fuzzPacket(random, valid))
			}
			client := variant.dial(t, running)
			defer client.close()
			welcome := join(t, client)
			ping(t, client, welcome.Session, 1)
		})
	}
	lines := waitMetrics(t, running.metricsPath, func(lines []metrics.Line) bool { return lastClients(lines) >= 1 })
	var errorCount uint64
	for _, line := range lines {
		errorCount += line.Errors
	}
	if errorCount == 0 {
		t.Fatalf("server counted no errors for random packets")
	}
}

// fuzzPacket returns random bytes, or a cut or changed copy of a valid packet.
func fuzzPacket(random *rand.Rand, valid []byte) []byte {
	const modeCount = 3
	switch random.IntN(modeCount) {
	case 0:
		packet := make([]byte, random.IntN(fuzzMaxLength+1))
		for index := range packet {
			packet[index] = byte(random.Uint32())
		}
		return packet
	case 1:
		return append([]byte{}, valid[:random.IntN(len(valid))]...)
	default:
		packet := append([]byte{}, valid...)
		packet[random.IntN(protocol.HeaderBytes)] = byte(random.Uint32())
		return packet
	}
}

func TestOversizeWebSocketFrameClosesOnlyThatConnection(t *testing.T) {
	running := startServer(t)
	noise := dialWS(t, running.wsURL)
	noise.send(t, make([]byte, protocol.MaxPacketBytes*2))
	if _, err := noise.receive(readTimeout); err == nil {
		t.Fatalf("connection stayed open after a frame far over the limit")
	}
	client := dialWS(t, running.wsURL)
	defer client.close()
	ping(t, client, join(t, client).Session, 1)
}
