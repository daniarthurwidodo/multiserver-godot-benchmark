package session

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

// AC4: with 5% loss in both directions every reliable message arrives exactly once.
// One message each step is 100 packets each second in each direction. The ack_bits field covers
// 32 packets, so a much higher rate would stop an ack for a packet that was lost twice.
const (
	lossRate             = 0.05
	lossSeed             = 20260101 // the first seed tried: it failed before explicit acks existed
	messagesPerDirection = 2000
	messagesPerStep      = 1
	stepDuration         = 10 * time.Millisecond
	maxSteps             = 4000
	lossyClientCount     = 2
	messagePayloadBytes  = 5
)

type lossyLink struct {
	random  *rand.Rand
	dropped int
}

func (link *lossyLink) drops() bool {
	isDropped := link.random.Float64() < lossRate
	if isDropped {
		link.dropped++
	}
	return isDropped
}

// lossyConn is the server's view of one client. A packet to the client can get lost.
type lossyConn struct {
	remote netip.AddrPort
	link   *lossyLink
	inbox  [][]byte
}

func (conn *lossyConn) Remote() netip.AddrPort { return conn.remote }
func (conn *lossyConn) IsLossy() bool          { return true }
func (conn *lossyConn) Close() error           { return nil }
func (conn *lossyConn) Send(data []byte) error {
	if !conn.link.drops() {
		conn.inbox = append(conn.inbox, append([]byte(nil), data...))
	}
	return nil
}

type lossyClient struct {
	t         *testing.T
	manager   *Manager
	conn      *lossyConn
	state     *reliability
	sessionID uint32
	received  map[uint32]int
}

func (client *lossyClient) transmit(packet protocol.Packet) {
	packet.Version, packet.Session = protocol.Version, client.sessionID
	wire, err := packet.Encode()
	if err != nil {
		client.t.Fatal(err)
	}
	if !client.conn.link.drops() {
		client.manager.OnPacket(client.conn, wire, noRecvTime)
	}
}

func (client *lossyClient) sendMessage(index uint32) {
	packet := client.state.stamp(messagePacket(index))
	client.transmit(packet)
}

func (client *lossyClient) receiveAll() {
	for _, wire := range client.conn.inbox {
		packet, err := protocol.Decode(wire)
		if err != nil {
			client.t.Fatal(err)
		}
		isNew := client.state.onReceive(packet)
		client.releaseExplicitAck(packet)
		if isNew && isMessage(packet) {
			client.received[binary.LittleEndian.Uint32(packet.Payload[1:])]++
		}
	}
	client.conn.inbox = nil
}

func (client *lossyClient) releaseExplicitAck(packet protocol.Packet) {
	isExplicit := packet.Type == protocol.TypeEvent && len(packet.Payload) == 1+ackEventSeqBytes
	if isExplicit && packet.Payload[0] == byte(protocol.EventAck) {
		client.state.release(binary.LittleEndian.Uint32(packet.Payload[1:]))
	}
}

func (client *lossyClient) service() {
	result := client.state.poll()
	if result.expired {
		client.t.Fatal("client session expired")
	}
	for _, packet := range result.resends {
		client.transmit(packet)
	}
	for _, seq := range result.explicitAcks {
		client.transmit(client.state.stamp(protocol.Packet{Type: protocol.TypeEvent, Payload: explicitAckPayload(seq)}))
	}
	if result.sendAck {
		ack := client.state.stamp(protocol.Packet{Type: protocol.TypeEvent, Payload: ackEventPayload})
		client.transmit(ack)
	}
}

func messagePacket(index uint32) protocol.Packet {
	payload := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventMatchStart)}, index)
	return protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Payload: payload}
}

func isMessage(packet protocol.Packet) bool {
	return packet.Flags&protocol.FlagReliable != 0 && len(packet.Payload) == messagePayloadBytes && packet.Payload[0] == byte(protocol.EventMatchStart)
}

type messageCounter struct {
	fakeListener
	received map[uint32]map[uint32]int
}

func (counter *messageCounter) OnPacket(player uint32, packet protocol.Packet, _ int64) {
	if isMessage(packet) {
		counter.received[player][binary.LittleEndian.Uint32(packet.Payload[1:])]++
	}
}

type lossyScene struct {
	manager *Manager
	clock   *fakeClock
	counter *messageCounter
	clients []*lossyClient
	link    *lossyLink
}

func newLossyScene(t *testing.T) *lossyScene {
	t.Helper()
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceServer})
	scene := &lossyScene{
		manager: NewManager(protocol.ScenarioFighting, collector), clock: &fakeClock{},
		counter: &messageCounter{received: make(map[uint32]map[uint32]int)},
		link:    &lossyLink{random: rand.New(rand.NewPCG(lossSeed, lossSeed))},
	}
	scene.manager.clock = scene.clock.Now
	scene.manager.SetListener(scene.counter)
	for number := range lossyClientCount {
		scene.addClient(t, uint16(firstPortOnLoop+number))
	}
	return scene
}

func (scene *lossyScene) addClient(t *testing.T, port uint16) {
	t.Helper()
	conn := &lossyConn{remote: newFakeConn(port).remote, link: scene.link}
	scene.manager.OnPacket(conn, encodeJoin(t, protocol.ScenarioFighting), noRecvTime)
	sessionID := scene.manager.byRemote[conn.remote].id
	conn.inbox = nil
	scene.counter.received[sessionID] = make(map[uint32]int)
	scene.clients = append(scene.clients, &lossyClient{
		t: t, manager: scene.manager, conn: conn, state: newReliability(scene.clock.Now),
		sessionID: sessionID, received: make(map[uint32]int),
	})
}

func (scene *lossyScene) step(stepNumber int) {
	scene.clock.advance(stepDuration)
	if stepNumber*messagesPerStep < messagesPerDirection {
		scene.sendBatch(uint32(stepNumber * messagesPerStep))
	}
	for _, client := range scene.clients {
		client.receiveAll()
		client.service()
	}
	scene.manager.pollReliable()
}

func (scene *lossyScene) sendBatch(first uint32) {
	for index := first; index < first+messagesPerStep; index++ {
		for _, client := range scene.clients {
			client.sendMessage(index)
			scene.manager.Send(client.sessionID, messagePacket(index), noRecvTime)
		}
	}
}

func (scene *lossyScene) isDone() bool {
	for _, client := range scene.clients {
		if len(client.received) < messagesPerDirection || len(scene.counter.received[client.sessionID]) < messagesPerDirection {
			return false
		}
	}
	return true
}

func TestEveryReliableMessageArrivesOnceWithFivePercentLoss(t *testing.T) {
	scene := newLossyScene(t)
	for stepNumber := 0; stepNumber < maxSteps && !scene.isDone(); stepNumber++ {
		scene.step(stepNumber)
	}

	if scene.link.dropped == 0 {
		t.Fatal("the link dropped no packet, the test proves nothing")
	}
	for _, client := range scene.clients {
		assertEachIndexOnce(t, "client", client.received)
		assertEachIndexOnce(t, "server", scene.counter.received[client.sessionID])
	}
}

func assertEachIndexOnce(t *testing.T, receiver string, counts map[uint32]int) {
	t.Helper()
	if len(counts) != messagesPerDirection {
		t.Fatalf("%s got %d of %d messages", receiver, len(counts), messagesPerDirection)
	}
	for index, count := range counts {
		if count != 1 {
			t.Fatalf("%s got message %d %d times, want 1", receiver, index, count)
		}
	}
}
