package session

import (
	"slices"
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

type payloadListener struct {
	fakeListener
	delivered []protocol.Packet
}

func (listener *payloadListener) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	listener.fakeListener.OnPacket(player, packet, recvAt)
	listener.delivered = append(listener.delivered, packet)
}

type fightingFixture struct {
	manager   *Manager
	listener  *payloadListener
	collector *metrics.Collector
	clock     *fakeClock
	conn      *fakeConn
	sessionID uint32
	clientSeq uint32
}

func newFightingFixture(t *testing.T, lossy bool) *fightingFixture {
	t.Helper()
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceServer})
	fixture := &fightingFixture{
		manager: NewManager(protocol.ScenarioFighting, collector), listener: &payloadListener{},
		collector: collector, clock: &fakeClock{}, conn: newFakeConn(firstPortOnLoop),
	}
	fixture.conn.lossy = lossy
	fixture.manager.clock = fixture.clock.Now
	fixture.manager.SetListener(fixture.listener)
	fixture.manager.OnPacket(fixture.conn, encodeJoin(t, protocol.ScenarioFighting), noRecvTime)
	fixture.sessionID = decodeWelcome(t, fixture.conn.sent[0]).Session
	fixture.conn.sent = nil
	collector.Flush()
	return fixture
}

// clientSend sends a packet with the next client seq. It returns the seq.
func (fixture *fightingFixture) clientSend(t *testing.T, flags uint8, ack uint32) uint32 {
	t.Helper()
	fixture.clientSeq++
	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeInput, Flags: flags, Seq: fixture.clientSeq, Ack: ack})
	return fixture.clientSeq
}

func (fixture *fightingFixture) clientResend(t *testing.T, packet protocol.Packet) {
	t.Helper()
	packet.Version, packet.Session = protocol.Version, fixture.sessionID
	fixture.manager.OnPacket(fixture.conn, encode(t, packet), noRecvTime)
}

func (fixture *fightingFixture) serverSendReliable() {
	fixture.manager.Send(fixture.sessionID, protocol.Packet{
		Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Payload: []byte{byte(protocol.EventMatchStart)},
	}, noRecvTime)
}

func (fixture *fightingFixture) sentPackets(t *testing.T) []protocol.Packet {
	t.Helper()
	var packets []protocol.Packet
	for _, wire := range fixture.conn.sent {
		packet, err := protocol.Decode(wire)
		if err != nil {
			t.Fatal(err)
		}
		packets = append(packets, packet)
	}
	return packets
}

func TestReliableSendIsResentWithSameSeqAndCounted(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.serverSendReliable()

	fixture.clock.advance(retransmitStep)
	fixture.manager.pollReliable()

	packets := fixture.sentPackets(t)
	if len(packets) != 2 || packets[0].Seq != packets[1].Seq {
		t.Fatalf("sent %+v, want the same packet two times", packets)
	}
	if line := fixture.collector.Flush(); line.PacketsOut != 2 {
		t.Fatalf("packets_out %d, want 2", line.PacketsOut)
	}
}

func TestAckFromClientStopsResend(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.serverSendReliable()
	sentSeq := fixture.sentPackets(t)[0].Seq
	fixture.clientSend(t, 0, sentSeq)

	fixture.clock.advance(retransmitStep)
	fixture.manager.pollReliable()

	if packets := fixture.sentPackets(t); len(packets) != 1 {
		t.Fatalf("sent %d packets, want 1 (no resend after the ack)", len(packets))
	}
}

func TestSessionEndsAfterResendsWithoutAck(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.serverSendReliable()

	for range protocol.RetransmitAttempts + 1 {
		fixture.clock.advance(retransmitStep)
		fixture.manager.pollReliable()
	}

	if len(fixture.listener.leaves) != 1 || fixture.listener.leaves[0] != fixture.sessionID {
		t.Fatalf("leaves %v, want [%d]", fixture.listener.leaves, fixture.sessionID)
	}
	line := fixture.collector.Flush()
	if line.Disconnects != 1 || line.Clients != 0 {
		t.Fatalf("disconnects %d clients %d, want 1 and 0", line.Disconnects, line.Clients)
	}
}

func TestDuplicateReachesListenerOnceAndCountsAsNothing(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.clientSend(t, protocol.FlagReliable, 0)
	fixture.collector.Flush()

	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeInput, Flags: protocol.FlagReliable, Seq: fixture.clientSeq})

	if len(fixture.listener.delivered) != 1 {
		t.Fatalf("listener got %d packets, want 1", len(fixture.listener.delivered))
	}
	if line := fixture.collector.Flush(); line.PacketsIn != 0 || line.BytesIn != 0 || line.Errors != 0 {
		t.Fatalf("duplicate counted: packets_in %d bytes_in %d errors %d", line.PacketsIn, line.BytesIn, line.Errors)
	}
}

func TestAckEventIsSentAfterDelayAndCarriesAckFields(t *testing.T) {
	fixture := newFightingFixture(t, true)
	received := fixture.clientSend(t, protocol.FlagReliable, 0)

	fixture.clock.advance(ackDelayStep)
	fixture.manager.pollReliable()

	packets := fixture.sentPackets(t)
	if len(packets) != 1 {
		t.Fatalf("sent %d packets, want 1 ack event", len(packets))
	}
	ackEvent := packets[0]
	isAckEvent := ackEvent.Type == protocol.TypeEvent && slices.Equal(ackEvent.Payload, []byte{byte(protocol.EventAck)})
	if !isAckEvent || ackEvent.Flags != 0 || ackEvent.Ack != received {
		t.Fatalf("packet %+v, want an unreliable ack event with ack %d", ackEvent, received)
	}
	fixture.clock.advance(time.Second)
	fixture.manager.pollReliable()
	if len(fixture.sentPackets(t)) != 1 {
		t.Fatal("ack event sent again without a new reliable packet")
	}
}

func TestAckEventIsNotSentWhenAnotherPacketCarriedTheAck(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.clientSend(t, protocol.FlagReliable, 0)
	fixture.manager.Send(fixture.sessionID, protocol.Packet{Type: protocol.TypeInput}, noRecvTime)

	fixture.clock.advance(ackDelayStep)
	fixture.manager.pollReliable()

	if packets := fixture.sentPackets(t); len(packets) != 1 {
		t.Fatalf("sent %d packets, want only the input", len(packets))
	}
}

func TestWebSocketSessionHasNoReliabilityLayer(t *testing.T) {
	fixture := newFightingFixture(t, false)
	fixture.serverSendReliable()
	fixture.clientSend(t, protocol.FlagReliable, 0)
	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeInput, Flags: protocol.FlagReliable, Seq: fixture.clientSeq})

	fixture.clock.advance(protocol.RetransmitAttempts * 2 * retransmitStep)
	fixture.manager.pollReliable()

	if packets := fixture.sentPackets(t); len(packets) != 1 || packets[0].Ack != 0 || packets[0].AckBits != 0 {
		t.Fatalf("sent %+v, want one packet with ack fields 0 and no resend", packets)
	}
	if len(fixture.listener.delivered) != 2 {
		t.Fatalf("listener got %d packets, want both (no duplicate check on WebSocket)", len(fixture.listener.delivered))
	}
	if len(fixture.listener.leaves) != 0 {
		t.Fatal("WebSocket session ended by the reliability timer")
	}
}

func TestEchoSessionOnUdpKeepsAckFieldsZero(t *testing.T) {
	manager, _, _ := newTestManager()
	conn := newFakeConn(firstPortOnLoop)
	conn.lossy = true
	joinOnce(t, manager, conn)

	welcome := decodeWelcome(t, conn.sent[0])
	if welcome.Ack != 0 || welcome.AckBits != 0 || manager.useReliable {
		t.Fatalf("echo packet has ack %d bits %d", welcome.Ack, welcome.AckBits)
	}
}

func (fixture *fightingFixture) clientAckEvent(t *testing.T, payload []byte) {
	t.Helper()
	fixture.clientSeq++
	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeEvent, Seq: fixture.clientSeq, Payload: payload})
}

func TestLateResendBeyond32SeqsGetsAnExplicitAckThatStopsTheSenderResend(t *testing.T) {
	fixture := newFightingFixture(t, true)
	const lateSeq = 1
	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeInput, Seq: farSeq})
	fixture.clientResend(t, protocol.Packet{Type: protocol.TypeInput, Flags: protocol.FlagReliable, Seq: lateSeq})

	fixture.clock.advance(ackDelayStep)
	fixture.manager.pollReliable()

	var explicit []protocol.Packet
	for _, packet := range fixture.sentPackets(t) {
		if packet.Type == protocol.TypeEvent && len(packet.Payload) == 1+ackEventSeqBytes {
			explicit = append(explicit, packet)
		}
	}
	if len(explicit) != 1 || !slices.Equal(explicit[0].Payload, explicitAckPayload(lateSeq)) || explicit[0].Flags != 0 {
		t.Fatalf("explicit acks %+v, want one unreliable ack event for seq %d", explicit, lateSeq)
	}
}

func TestAckEventWithSeqClearsThatPacketFromTheResendQueue(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.serverSendReliable()
	sentSeq := fixture.sentPackets(t)[0].Seq
	fixture.clientAckEvent(t, explicitAckPayload(sentSeq))

	fixture.clock.advance(retransmitStep)
	fixture.manager.pollReliable()

	if len(fixture.sentPackets(t)) != 1 {
		t.Fatal("the server resent a packet that an explicit ack released")
	}
	if len(fixture.listener.delivered) != 0 {
		t.Fatal("an ack event reached the game")
	}
}

func TestAckEventWithWrongPayloadLengthCountsOneError(t *testing.T) {
	for _, payload := range [][]byte{{byte(protocol.EventAck), 1}, append(explicitAckPayload(1), 0)} {
		fixture := newFightingFixture(t, true)
		fixture.clientAckEvent(t, payload)
		if line := fixture.collector.Flush(); line.Errors != 1 {
			t.Fatalf("payload %v: errors %d, want 1", payload, line.Errors)
		}
	}
}

func TestAckEventWithoutSeqIsValidAndClientNeedsNoWelcomeForIt(t *testing.T) {
	fixture := newFightingFixture(t, true)
	fixture.clientAckEvent(t, ackEventPayload)

	if line := fixture.collector.Flush(); line.Errors != 0 {
		t.Fatalf("errors %d, want 0 for an ack with the right session", line.Errors)
	}
}
