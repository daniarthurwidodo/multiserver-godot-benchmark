package e2e

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"mpbench/protocol"
)

const (
	fightInboxSize    = 8192
	fightTickPeriod   = 5 * time.Millisecond
	fightJoinResend   = time.Second
	fightJoinAttempts = 10
	fightReadForever  = time.Hour
	fightWaitPoll     = 2 * time.Millisecond
	fightWriteTimeout = 2 * time.Second
)

// fightClient is a test client with the reliability rules of the SPEC (UDP) and a mailbox for the test.
// A goroutine reads packets and a second goroutine sends resends and acks. The test methods run on the test goroutine.
type fightClient struct {
	t          *testing.T
	conn       peer
	isUDP      bool
	mutex      sync.Mutex
	state      *reliableState
	session    uint32
	arrivals   map[uint32][]time.Time
	ackEvents  int
	sent       map[uint32][]byte
	isClosed   bool
	hasSession chan struct{}
	inbox      chan protocol.Packet
	stop       chan struct{}
	group      sync.WaitGroup
	closeOnce  sync.Once
	backlog    []protocol.Packet
}

func newFightClient(t *testing.T, conn peer) *fightClient {
	t.Helper()
	_, isUDP := conn.(*udpPeer)
	client := &fightClient{
		t: t, conn: conn, isUDP: isUDP, state: newReliableState(),
		arrivals: map[uint32][]time.Time{}, sent: map[uint32][]byte{},
		hasSession: make(chan struct{}), inbox: make(chan protocol.Packet, fightInboxSize), stop: make(chan struct{}),
	}
	t.Cleanup(client.close)
	client.group.Add(1)
	go client.readLoop()
	if isUDP {
		client.group.Add(1)
		go client.tickLoop()
	}
	return client
}

// newPlayer connects one client on the transport of the variant and joins the fighting scenario.
func newPlayer(t *testing.T, running *server, variant transportCase) *fightClient {
	t.Helper()
	client := newFightClient(t, variant.dial(t, running))
	client.joinAndAwaitWelcome()
	return client
}

func (c *fightClient) close() {
	c.closeOnce.Do(func() {
		c.mutex.Lock()
		c.isClosed = true
		c.mutex.Unlock()
		close(c.stop)
		c.conn.close()
		c.group.Wait()
	})
}

func (c *fightClient) isClosing() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.isClosed
}

// muteAcks makes the client never ack. Call it before join.
func (c *fightClient) muteAcks() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.state.isMuted = true
}

func (c *fightClient) readLoop() {
	defer c.group.Done()
	for {
		data, err := c.conn.receive(fightReadForever)
		if err != nil {
			return
		}
		packet, err := protocol.Decode(data)
		if err != nil {
			c.t.Errorf("server sent a packet that does not decode: %v", err)
			continue
		}
		c.handle(packet)
	}
}

// handle takes the session from the first server packet, as SPEC "Reliability" requires.
func (c *fightClient) handle(packet protocol.Packet) {
	c.mutex.Lock()
	if c.session == 0 && packet.Session != 0 {
		c.session = packet.Session
		close(c.hasSession)
	}
	isNew := true
	if c.isUDP {
		c.arrivals[packet.Seq] = append(c.arrivals[packet.Seq], time.Now())
		isNew = c.state.accept(packet)
	}
	isAck := isAckEvent(packet)
	if isAck {
		c.ackEvents++
	}
	c.mutex.Unlock()
	if !isNew || isAck {
		return
	}
	select {
	case c.inbox <- packet:
	case <-c.stop:
	}
}

func (c *fightClient) tickLoop() {
	defer c.group.Done()
	ticker := time.NewTicker(fightTickPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
			c.flushDue()
		}
	}
}

func (c *fightClient) flushDue() {
	c.mutex.Lock()
	now := time.Now()
	var wires [][]byte
	for _, packet := range append(c.state.due(now), c.state.takeAcks(now)...) {
		packet.Session = c.session
		wire, err := packet.Encode()
		if err != nil {
			c.t.Errorf("client packet does not encode: %v", err)
			continue
		}
		wires = append(wires, wire)
	}
	c.mutex.Unlock()
	for _, wire := range wires {
		c.write(wire)
	}
}

func (c *fightClient) write(wire []byte) {
	if err := writeRaw(c.conn, wire); err != nil && !c.isClosing() {
		c.t.Errorf("client write failed: %v", err)
	}
}

// writeRaw writes without a t.Fatal, so any goroutine may call it.
func writeRaw(client peer, wire []byte) error {
	switch conn := client.(type) {
	case *udpPeer:
		_, err := conn.conn.Write(wire)
		return err
	case *wsPeer:
		ctx, cancel := context.WithTimeout(context.Background(), fightWriteTimeout)
		defer cancel()
		return conn.conn.Write(ctx, websocket.MessageBinary, wire)
	}
	return fmt.Errorf("unknown peer type %T", client)
}

// encode stamps the packet (UDP) and returns its wire form. The caller holds no lock.
func (c *fightClient) encode(packet protocol.Packet) ([]byte, uint32) {
	c.t.Helper()
	c.mutex.Lock()
	defer c.mutex.Unlock()
	packet.Version, packet.Session = protocol.Version, c.session
	if c.isUDP {
		packet = c.state.stamp(packet, time.Now())
	}
	wire, err := packet.Encode()
	if err != nil {
		c.t.Fatalf("client packet does not encode: %v", err)
	}
	if packet.Flags&protocol.FlagReliable != 0 {
		c.sent[packet.Seq] = wire
	}
	return wire, packet.Seq
}

// send writes one packet and returns its seq (0 on WebSocket).
func (c *fightClient) send(packet protocol.Packet) uint32 {
	c.t.Helper()
	wire, seq := c.encode(packet)
	c.write(wire)
	return seq
}

// repeat writes a reliable packet again with the same bytes, as a resend after a lost ack would.
func (c *fightClient) repeat(seq uint32) {
	c.t.Helper()
	c.mutex.Lock()
	wire, found := c.sent[seq]
	c.mutex.Unlock()
	if !found {
		c.t.Fatalf("no reliable packet with seq %d to repeat", seq)
	}
	c.write(wire)
}

// join sends the join again every second until the server answers (SPEC section 1).
func (c *fightClient) join() {
	c.t.Helper()
	wire, _ := c.encode(protocol.Packet{
		Type: protocol.TypeJoin, ClientTime: otherClientTime, Payload: []byte{byte(protocol.ScenarioFighting)},
	})
	for range fightJoinAttempts {
		c.write(wire)
		select {
		case <-c.hasSession:
			return
		case <-time.After(fightJoinResend):
		}
	}
	c.t.Fatalf("no server packet after %d joins", fightJoinAttempts)
}

func (c *fightClient) joinAndAwaitWelcome() {
	c.t.Helper()
	c.join()
	welcome := c.mustTake(isType(protocol.TypeWelcome), "welcome")
	if welcome.Session == 0 || welcome.ClientTime != otherClientTime {
		c.t.Fatalf("bad welcome: %+v", welcome)
	}
}

func (c *fightClient) sessionID() uint32 {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.session
}

// take returns the first packet that matches. Other packets stay in the backlog for later calls.
func (c *fightClient) take(match func(protocol.Packet) bool, timeout time.Duration) (protocol.Packet, bool) {
	for index, packet := range c.backlog {
		if match(packet) {
			c.backlog = slices.Delete(c.backlog, index, index+1)
			return packet, true
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		packet, isArrived := c.nextInbox(timer.C)
		if !isArrived {
			return protocol.Packet{}, false
		}
		if match(packet) {
			return packet, true
		}
		c.backlog = append(c.backlog, packet)
	}
}

func (c *fightClient) nextInbox(expired <-chan time.Time) (protocol.Packet, bool) {
	select {
	case packet := <-c.inbox:
		return packet, true
	case <-expired:
		return protocol.Packet{}, false
	}
}

func (c *fightClient) mustTake(match func(protocol.Packet) bool, what string) protocol.Packet {
	c.t.Helper()
	packet, found := c.take(match, readTimeout)
	if !found {
		c.t.Fatalf("session %d got no %s within %s", c.sessionID(), what, readTimeout)
	}
	return packet
}

func (c *fightClient) expectNone(match func(protocol.Packet) bool, window time.Duration) {
	c.t.Helper()
	if packet, found := c.take(match, window); found {
		c.t.Fatalf("session %d got a packet that it must not get: %+v", c.sessionID(), packet)
	}
}

// drain returns every packet that arrives until the mailbox is quiet for the given time.
func (c *fightClient) drain(quiet time.Duration) []protocol.Packet {
	packets := c.backlog
	c.backlog = nil
	for {
		packet, found := c.take(func(protocol.Packet) bool { return true }, quiet)
		if !found {
			return packets
		}
		packets = append(packets, packet)
	}
}

func (c *fightClient) arrivalTimes(seq uint32) []time.Time {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return slices.Clone(c.arrivals[seq])
}

func (c *fightClient) ackEventCount() int {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.ackEvents
}

func (c *fightClient) pendingCount() int {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return len(c.state.pending)
}

func (c *fightClient) isPending(seq uint32) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.state.pending[seq] != nil
}

// waitCondition polls until the condition holds. It returns false after the timeout.
func waitCondition(timeout time.Duration, condition func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !condition() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(fightWaitPoll)
	}
	return true
}
