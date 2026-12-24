package session

import (
	"testing"
	"time"

	"mpbench/protocol"
)

const (
	firstSeq          = 1
	thirdSeq          = 3
	farSeq            = 100
	justInsideWindow  = farSeq - (receiveWindowSize - 1)
	justOutsideWindow = farSeq - receiveWindowSize
	retransmitStep    = protocol.RetransmitMs * time.Millisecond
	ackDelayStep      = protocol.AckDelayMs * time.Millisecond
	almostStep        = time.Millisecond
)

type fakeClock struct{ now int64 }

func (clock *fakeClock) Now() int64                 { return clock.now }
func (clock *fakeClock) advance(step time.Duration) { clock.now += int64(step) }

func newTestReliability() (*reliability, *fakeClock) {
	clock := &fakeClock{}
	return newReliability(clock.Now), clock
}

func reliableTestPacket() protocol.Packet {
	return protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Payload: []byte{1}}
}

func incoming(seq uint32) protocol.Packet {
	return protocol.Packet{Type: protocol.TypeInput, Seq: seq}
}

func TestStampNumbersPacketsFromOne(t *testing.T) {
	state, _ := newTestReliability()
	for want := uint32(firstSeq); want <= thirdSeq; want++ {
		if got := state.stamp(protocol.Packet{}).Seq; got != want {
			t.Fatalf("seq = %d, want %d", got, want)
		}
	}
}

func TestStampFillsAckAndAckBitsFromReceivedPackets(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(firstSeq))
	state.onReceive(incoming(thirdSeq))

	stamped := state.stamp(protocol.Packet{})

	const wantBits = 0b10
	if stamped.Ack != thirdSeq || stamped.AckBits != wantBits {
		t.Fatalf("ack %d bits %b, want %d and %b", stamped.Ack, stamped.AckBits, thirdSeq, wantBits)
	}
}

func TestAckIsZeroBeforeAnyPacketArrives(t *testing.T) {
	state, _ := newTestReliability()
	if stamped := state.stamp(protocol.Packet{}); stamped.Ack != 0 || stamped.AckBits != 0 {
		t.Fatalf("ack %d bits %d, want 0 and 0", stamped.Ack, stamped.AckBits)
	}
}

func TestDuplicateIsDropped(t *testing.T) {
	state, _ := newTestReliability()
	if !state.onReceive(incoming(farSeq)) {
		t.Fatal("first packet must be new")
	}
	if state.onReceive(incoming(farSeq)) {
		t.Fatal("same seq must be a duplicate")
	}
}

func TestOutOfOrderPacketInsideWindowIsNewOnce(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(farSeq))
	if !state.onReceive(incoming(farSeq - 1)) {
		t.Fatal("late packet must be new")
	}
	if state.onReceive(incoming(farSeq - 1)) {
		t.Fatal("late packet again must be a duplicate")
	}
}

func TestPacketOlderThanWindowIsDuplicate(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(farSeq))
	if !state.onReceive(incoming(justInsideWindow)) {
		t.Fatal("oldest seq inside the window must be new")
	}
	if state.onReceive(incoming(justOutsideWindow)) {
		t.Fatal("seq older than the window must be a duplicate")
	}
}

func TestBigJumpForgetsOldWindow(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(firstSeq))
	state.onReceive(incoming(farSeq * 10))
	if stamped := state.stamp(protocol.Packet{}); stamped.AckBits != 0 {
		t.Fatalf("ack bits %b, want 0 after a jump over the window", stamped.AckBits)
	}
}

func TestReliablePacketIsResentEveryIntervalWithSameSeq(t *testing.T) {
	state, clock := newTestReliability()
	sent := state.stamp(reliableTestPacket())

	clock.advance(retransmitStep - almostStep)
	if result := state.poll(); len(result.resends) != 0 {
		t.Fatalf("resent %d packets before the interval", len(result.resends))
	}
	clock.advance(almostStep)
	result := state.poll()
	if len(result.resends) != 1 || result.resends[0].Seq != sent.Seq {
		t.Fatalf("resends %+v, want one with seq %d", result.resends, sent.Seq)
	}
	clock.advance(retransmitStep / 2)
	if result := state.poll(); len(result.resends) != 0 {
		t.Fatal("resent before the next interval")
	}
	clock.advance(retransmitStep / 2)
	if result := state.poll(); len(result.resends) != 1 {
		t.Fatal("no second resend after two intervals")
	}
}

func TestUnreliablePacketIsNeverResent(t *testing.T) {
	state, clock := newTestReliability()
	state.stamp(protocol.Packet{})
	clock.advance(10 * retransmitStep)
	if result := state.poll(); len(result.resends) != 0 || result.expired {
		t.Fatalf("poll = %+v, want nothing", result)
	}
}

func TestAckFieldStopsResend(t *testing.T) {
	state, clock := newTestReliability()
	sent := state.stamp(reliableTestPacket())
	state.onReceive(protocol.Packet{Seq: firstSeq, Ack: sent.Seq})

	clock.advance(retransmitStep)
	if result := state.poll(); len(result.resends) != 0 {
		t.Fatalf("resent %d packets after the ack", len(result.resends))
	}
}

func TestAckBitsStopResendOfEarlierPacket(t *testing.T) {
	state, clock := newTestReliability()
	first := state.stamp(reliableTestPacket())
	state.stamp(reliableTestPacket())
	third := state.stamp(reliableTestPacket())
	const bitForSeqOne = 1 << (thirdSeq - firstSeq - 1)
	state.onReceive(protocol.Packet{Seq: firstSeq, Ack: third.Seq, AckBits: bitForSeqOne})

	clock.advance(retransmitStep)
	result := state.poll()
	if len(result.resends) != 1 || result.resends[0].Seq != first.Seq+1 {
		t.Fatalf("resends %+v, want only seq %d", result.resends, first.Seq+1)
	}
}

func TestResentPacketCarriesCurrentAckFields(t *testing.T) {
	state, clock := newTestReliability()
	state.stamp(reliableTestPacket())
	state.onReceive(incoming(thirdSeq))

	clock.advance(retransmitStep)
	if resend := state.poll().resends[0]; resend.Ack != thirdSeq {
		t.Fatalf("resend ack %d, want %d", resend.Ack, thirdSeq)
	}
}

func TestSessionExpiresAfterAllResendsWithoutAck(t *testing.T) {
	state, clock := newTestReliability()
	state.stamp(reliableTestPacket())
	for attempt := 1; attempt <= protocol.RetransmitAttempts; attempt++ {
		clock.advance(retransmitStep)
		result := state.poll()
		if len(result.resends) != 1 || result.expired {
			t.Fatalf("attempt %d: poll = %+v, want one resend", attempt, result)
		}
	}
	clock.advance(retransmitStep)
	if !state.poll().expired {
		t.Fatal("session must end after the last resend got no ack")
	}
}

func TestAckEventIsDueAfterDelayWhenNothingWasSent(t *testing.T) {
	state, clock := newTestReliability()
	state.onReceive(protocol.Packet{Seq: firstSeq, Flags: protocol.FlagReliable})

	clock.advance(ackDelayStep - almostStep)
	if state.poll().sendAck {
		t.Fatal("ack event due before the delay")
	}
	clock.advance(almostStep)
	if !state.poll().sendAck {
		t.Fatal("ack event not due after the delay")
	}
}

func TestAckEventIsNotDueForUnreliablePacketOrAfterAnyPacketWasSent(t *testing.T) {
	state, clock := newTestReliability()
	state.onReceive(incoming(firstSeq))
	clock.advance(ackDelayStep)
	if state.poll().sendAck {
		t.Fatal("ack event for an unreliable packet")
	}
	state.onReceive(protocol.Packet{Seq: farSeq, Flags: protocol.FlagReliable})
	state.stamp(protocol.Packet{})
	clock.advance(ackDelayStep)
	if state.poll().sendAck {
		t.Fatal("ack event although a packet carried the ack")
	}
}

func TestDuplicateReliablePacketStartsAckAgain(t *testing.T) {
	state, clock := newTestReliability()
	reliable := protocol.Packet{Seq: firstSeq, Flags: protocol.FlagReliable}
	state.onReceive(reliable)
	clock.advance(ackDelayStep)
	state.stamp(protocol.Packet{})
	if state.onReceive(reliable) {
		t.Fatal("second copy must be a duplicate")
	}
	clock.advance(ackDelayStep)
	if !state.poll().sendAck {
		t.Fatal("the sender resent, so the receiver must ack again")
	}
}

func TestReliablePacketMoreThan32BelowHighestGetsAnExplicitAck(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(farSeq))
	late := protocol.Packet{Seq: farSeq - ackBitsCount - 1, Flags: protocol.FlagReliable}

	if !state.onReceive(late) {
		t.Fatal("late packet inside the window must be new")
	}
	if state.onReceive(late) {
		t.Fatal("second copy must be a duplicate")
	}

	if got := state.poll().explicitAcks; len(got) != 2 || got[0] != late.Seq {
		t.Fatalf("explicit acks %v, want the seq %d", got, late.Seq)
	}
	if got := state.poll().explicitAcks; len(got) != 0 {
		t.Fatalf("explicit acks %v, want none after they were taken", got)
	}
}

func TestPacketsThatAckBitsCanNameGetNoExplicitAck(t *testing.T) {
	state, _ := newTestReliability()
	state.onReceive(incoming(farSeq))
	state.onReceive(protocol.Packet{Seq: farSeq - ackBitsCount, Flags: protocol.FlagReliable})
	state.onReceive(protocol.Packet{Seq: farSeq - ackBitsCount - 1, Flags: 0})

	if got := state.poll().explicitAcks; len(got) != 0 {
		t.Fatalf("explicit acks %v, want none", got)
	}
}

func TestReleaseRemovesOnePacketFromTheResendQueue(t *testing.T) {
	state, clock := newTestReliability()
	first := state.stamp(reliableTestPacket())
	second := state.stamp(reliableTestPacket())
	state.release(first.Seq)

	clock.advance(retransmitStep)
	result := state.poll()
	if len(result.resends) != 1 || result.resends[0].Seq != second.Seq {
		t.Fatalf("resends %+v, want only seq %d", result.resends, second.Seq)
	}
}
