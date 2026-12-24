package loadgen

import (
	"context"
	"encoding/binary"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"mpbench/protocol"
)

const (
	testLossRate      = 0.05
	testDuplicateRate = 0.1
	testTick          = 5 * time.Millisecond
	testMessageEvery  = 2
	testMessages      = 300
	testSettleTicks   = 400
	testRandomSeed    = 7
)

// fakeClock is a clock that only moves when a test moves it.
type fakeClock struct {
	mutex   sync.Mutex
	current time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{current: time.Unix(0, 0)} }

func (timer *fakeClock) now() time.Time {
	timer.mutex.Lock()
	defer timer.mutex.Unlock()
	return timer.current
}

func (timer *fakeClock) advance(delta time.Duration) {
	timer.mutex.Lock()
	defer timer.mutex.Unlock()
	timer.current = timer.current.Add(delta)
}

func (timer *fakeClock) sleepUntil(ctx context.Context, deadline time.Time) error {
	timer.mutex.Lock()
	defer timer.mutex.Unlock()
	if deadline.After(timer.current) {
		timer.current = deadline
	}
	return ctx.Err()
}

// lossyEnd is one end of a test connection: a channel and the messages that it delivered to its game.
type lossyEnd struct {
	channel   *reliableChannel
	delivered map[uint16]int
}

func newLossyEnd(timer clock) *lossyEnd {
	return &lossyEnd{channel: newReliableChannel(timer.now, true), delivered: map[uint16]int{}}
}

// receive hands a packet to the channel. The game sees a reliable message only when it is new.
func (end *lossyEnd) receive(packet protocol.Packet) {
	if end.channel.receive(packet) && packet.Type == protocol.TypeResult {
		end.delivered[binary.LittleEndian.Uint16(packet.Payload)]++
	}
}

// link sends packets both ways with a seeded loss and some duplicates.
type lossyLink struct {
	random *rand.Rand
	loss   float64
}

func (link lossyLink) send(packet protocol.Packet, to *lossyEnd) {
	if link.random.Float64() < link.loss {
		return
	}
	to.receive(packet)
	if link.random.Float64() < testDuplicateRate {
		to.receive(packet)
	}
}

// step lets one end send what is due: resends and an ack when nothing else left.
func (link lossyLink) step(from, to *lossyEnd) {
	due, _ := from.channel.resends()
	for _, packet := range due {
		link.send(packet, to)
	}
	if from.channel.isAckDue() {
		link.send(from.channel.prepare(protocol.Packet{Type: protocol.TypeEvent, Payload: []byte{byte(protocol.EventAck)}}, false), to)
	}
}

func TestReliableChannelDeliversEveryMessageOnceOverLossyLink(t *testing.T) {
	timer := newFakeClock()
	left, right := newLossyEnd(timer), newLossyEnd(timer)
	link := lossyLink{random: rand.New(rand.NewPCG(testRandomSeed, testRandomSeed)), loss: testLossRate}

	for tick := range testMessages*testMessageEvery + testSettleTicks {
		if tick%testMessageEvery == 0 && tick/testMessageEvery < testMessages {
			payload := binary.LittleEndian.AppendUint16(nil, uint16(tick/testMessageEvery))
			link.send(left.channel.prepare(protocol.Packet{Type: protocol.TypeResult, Payload: payload}, true), right)
			link.send(right.channel.prepare(protocol.Packet{Type: protocol.TypeResult, Payload: payload}, true), left)
		}
		link.step(left, right)
		link.step(right, left)
		timer.advance(testTick)
	}

	for _, end := range []*lossyEnd{left, right} {
		for id := range uint16(testMessages) {
			if end.delivered[id] != 1 {
				t.Fatalf("message %d delivered %d times, want 1", id, end.delivered[id])
			}
		}
		if len(end.channel.pending) != 0 {
			t.Fatalf("%d reliable packets still wait for an ack", len(end.channel.pending))
		}
	}
}

func TestReliableChannelDropsDuplicateAndOldPackets(t *testing.T) {
	timer := newFakeClock()
	receiver := newReliableChannel(timer.now, true)
	packet := protocol.Packet{Type: protocol.TypeEvent, Seq: 100}

	if !receiver.receive(packet) || receiver.receive(packet) {
		t.Fatal("the first copy must be new and the second a duplicate")
	}
	if !receiver.receive(protocol.Packet{Seq: 101}) || !receiver.receive(protocol.Packet{Seq: 99}) {
		t.Fatal("a new packet and an older packet inside the window must be new")
	}
	if receiver.receive(protocol.Packet{Seq: 99}) {
		t.Fatal("an older packet seen before is a duplicate")
	}
	receiver.receive(protocol.Packet{Seq: 100 + seenWindow})
	if receiver.receive(protocol.Packet{Seq: 100}) {
		t.Fatal("a packet that fell out of the window of 64 is a duplicate")
	}
}

func TestReliableChannelSetsAckAndAckBits(t *testing.T) {
	timer := newFakeClock()
	channel := newReliableChannel(timer.now, true)
	for _, seq := range []uint32{1, 2, 4} {
		channel.receive(protocol.Packet{Seq: seq})
	}

	packet := channel.prepare(protocol.Packet{Type: protocol.TypeInput}, false)

	if packet.Ack != 4 || packet.AckBits != 0b110 {
		t.Fatalf("ack %d ack_bits %b, want 4 and 110 (3 missing, 2 and 1 received)", packet.Ack, packet.AckBits)
	}
	if packet.Seq != 1 || packet.Flags != 0 {
		t.Fatalf("first packet must have seq 1 and no flags, got %+v", packet)
	}
}

func TestReliableChannelAckEventIsDueAfterAckDelayOnly(t *testing.T) {
	timer := newFakeClock()
	channel := newReliableChannel(timer.now, true)
	channel.receive(protocol.Packet{Seq: 1, Flags: protocol.FlagReliable})
	if channel.isAckDue() {
		t.Fatal("the ack is not due before ack_delay_ms")
	}

	timer.advance(ackDelay)
	if !channel.isAckDue() {
		t.Fatal("the ack must be due after ack_delay_ms")
	}

	channel.prepare(protocol.Packet{Type: protocol.TypeInput}, false)
	timer.advance(ackDelay)
	if channel.isAckDue() {
		t.Fatal("a packet that left has paid the ack")
	}
}

func TestReliableChannelEndsSessionAfterRetransmitAttempts(t *testing.T) {
	timer := newFakeClock()
	channel := newReliableChannel(timer.now, true)
	channel.prepare(protocol.Packet{Type: protocol.TypeResult, Payload: []byte{1}}, true)
	resends := 0

	for range protocol.RetransmitAttempts {
		timer.advance(retransmit)
		due, isDead := channel.resends()
		if isDead {
			t.Fatalf("dead after %d resends, want %d", resends, protocol.RetransmitAttempts)
		}
		resends += len(due)
	}
	timer.advance(retransmit / 2)
	if _, isDead := channel.resends(); isDead {
		t.Fatal("must not end before the last resend has waited retransmit_ms")
	}
	timer.advance(retransmit)

	if _, isDead := channel.resends(); !isDead || resends != protocol.RetransmitAttempts {
		t.Fatalf("want dead after %d resends, got %d resends", protocol.RetransmitAttempts, resends)
	}
}

func TestDisabledChannelOnlyCountsSequenceNumbers(t *testing.T) {
	channel := newReliableChannel(newFakeClock().now, false)

	first := channel.prepare(protocol.Packet{Type: protocol.TypeEvent}, true)
	second := channel.prepare(protocol.Packet{Type: protocol.TypeEvent}, true)

	if first.Seq != 1 || second.Seq != 2 || first.Flags != 0 || first.Ack != 0 || len(channel.pending) != 0 {
		t.Fatalf("a WebSocket channel must not use ack or reliable flags: %+v", first)
	}
	if !channel.receive(protocol.Packet{Seq: 1}) || !channel.receive(protocol.Packet{Seq: 1}) || channel.isAckDue() {
		t.Fatal("a WebSocket channel must not drop packets or owe acks")
	}
}

func TestReliableChannelAsksExplicitAckForLateResendAndSenderReleasesIt(t *testing.T) {
	timer := newFakeClock()
	left, right := newLossyEnd(timer), newLossyEnd(timer)
	lost := left.channel.prepare(protocol.Packet{Type: protocol.TypeResult, Payload: []byte{0, 0}}, true)
	const laterPackets = ackBitsWidth + 18
	for range laterPackets {
		right.receive(left.channel.prepare(protocol.Packet{Type: protocol.TypeInput}, false))
	}
	left.receive(right.channel.prepare(protocol.Packet{Type: protocol.TypeInput}, false))
	if len(left.channel.pending) != 1 {
		t.Fatal("ack_bits must not name a packet more than 32 below ack: the packet must still wait")
	}

	timer.advance(retransmit)
	resends, _ := left.channel.resends()
	right.receive(resends[0])
	right.receive(resends[0])

	if right.delivered[0] != 1 || lost.Seq != 1 {
		t.Fatalf("the late resend must be delivered once, got %d", right.delivered[0])
	}
	acks := right.channel.takeExplicitAcks()
	if len(acks) != 2 || acks[0] != lost.Seq || acks[1] != lost.Seq {
		t.Fatalf("explicit acks %v, want the seq %d for the new and the duplicate packet", acks, lost.Seq)
	}
	if len(right.channel.takeExplicitAcks()) != 0 {
		t.Fatal("explicit acks must be taken once")
	}
	left.channel.releaseSeq(acks[0])
	if len(left.channel.pending) != 0 {
		t.Fatal("an explicit ack must clear the resend queue")
	}
}

func TestReliableChannelNeedsNoExplicitAckWithinAckBits(t *testing.T) {
	timer := newFakeClock()
	receiver := newReliableChannel(timer.now, true)
	for seq := uint32(1); seq <= ackBitsWidth+1; seq++ {
		receiver.receive(protocol.Packet{Seq: seq})
	}

	receiver.receive(protocol.Packet{Seq: 1, Flags: protocol.FlagReliable})

	if acks := receiver.takeExplicitAcks(); len(acks) != 0 {
		t.Fatalf("a seq that ack_bits names needs no explicit ack, got %v", acks)
	}
}
