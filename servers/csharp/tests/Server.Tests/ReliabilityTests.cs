using System.Diagnostics;
using MpBench.Protocol;
using MpBench.Session;

namespace MpBench.Tests;

internal sealed class FakeClock
{
    public long Now { get; private set; }

    public long Read() => Now;

    public void Advance(TimeSpan step) => Now += step.Ticks * Stopwatch.Frequency / TimeSpan.TicksPerSecond;
}

public class ReliabilityTests
{
    private const uint FirstSeq = 1;
    private const uint ThirdSeq = 3;
    private const uint FarSeq = 100;
    private static readonly TimeSpan RetransmitStep = TimeSpan.FromMilliseconds(Constants.RetransmitMs);
    private static readonly TimeSpan AckDelayStep = TimeSpan.FromMilliseconds(Constants.AckDelayMs);
    private static readonly TimeSpan AlmostStep = TimeSpan.FromMilliseconds(1);

    private readonly FakeClock clock = new();
    private readonly Reliability state;

    public ReliabilityTests() => state = new Reliability(clock.Read);

    private static Packet ReliablePacket() => new() { Type = MessageType.Event, Flags = Constants.FlagReliable, Payload = new byte[] { 1 } };

    private static Packet Incoming(uint seq, byte flags = 0) => new() { Type = MessageType.Input, Seq = seq, Flags = flags };

    [Fact]
    public void StampNumbersPacketsFromOne()
    {
        for (uint want = FirstSeq; want <= ThirdSeq; want++) Assert.Equal(want, state.Stamp(new Packet()).Seq);
    }

    [Fact]
    public void StampFillsAckAndAckBitsFromReceivedPackets()
    {
        state.OnReceive(Incoming(FirstSeq));
        state.OnReceive(Incoming(ThirdSeq));
        var stamped = state.Stamp(new Packet());
        Assert.Equal(ThirdSeq, stamped.Ack);
        Assert.Equal(0b10u, stamped.AckBits);
    }

    [Fact]
    public void AckIsZeroBeforeAnyPacketArrives()
    {
        var stamped = state.Stamp(new Packet());
        Assert.Equal((0u, 0u), (stamped.Ack, stamped.AckBits));
    }

    [Fact]
    public void DuplicateIsDropped()
    {
        Assert.True(state.OnReceive(Incoming(FarSeq)));
        Assert.False(state.OnReceive(Incoming(FarSeq)));
    }

    [Fact]
    public void OutOfOrderPacketInsideWindowIsNewOnce()
    {
        state.OnReceive(Incoming(FarSeq));
        Assert.True(state.OnReceive(Incoming(FarSeq - 1)));
        Assert.False(state.OnReceive(Incoming(FarSeq - 1)));
    }

    [Fact]
    public void WindowEdgeIsTheOldestOfSixtyFourSeqs()
    {
        state.OnReceive(Incoming(FarSeq));
        Assert.True(state.OnReceive(Incoming(FarSeq - (Reliability.ReceiveWindowSize - 1))));
        Assert.False(state.OnReceive(Incoming(FarSeq - Reliability.ReceiveWindowSize)));
    }

    [Fact]
    public void BigJumpForgetsOldWindow()
    {
        state.OnReceive(Incoming(FirstSeq));
        state.OnReceive(Incoming(FarSeq * 10));
        Assert.Equal(0u, state.Stamp(new Packet()).AckBits);
    }

    [Fact]
    public void SeqZeroIsNeverADuplicate()
    {
        Assert.True(state.OnReceive(Incoming(0)));
        Assert.True(state.OnReceive(Incoming(0)));
    }

    [Fact]
    public void ReliablePacketIsResentEveryIntervalWithSameSeq()
    {
        var sent = state.Stamp(ReliablePacket());
        clock.Advance(RetransmitStep - AlmostStep);
        Assert.Null(state.Poll().Resends);
        clock.Advance(AlmostStep);
        var resends = state.Poll().Resends;
        Assert.Equal(sent.Seq, Assert.Single(resends!).Seq);
        clock.Advance(RetransmitStep / 2);
        Assert.Null(state.Poll().Resends);
        clock.Advance(RetransmitStep / 2);
        Assert.Single(state.Poll().Resends!);
    }

    [Fact]
    public void UnreliablePacketIsNeverResent()
    {
        state.Stamp(new Packet());
        clock.Advance(10 * RetransmitStep);
        var result = state.Poll();
        Assert.Null(result.Resends);
        Assert.False(result.IsExpired);
    }

    [Fact]
    public void AckFieldStopsResend()
    {
        var sent = state.Stamp(ReliablePacket());
        state.OnReceive(new Packet { Seq = FirstSeq, Ack = sent.Seq });
        clock.Advance(RetransmitStep);
        Assert.Null(state.Poll().Resends);
    }

    [Fact]
    public void AckBitsStopResendOfEarlierPacket()
    {
        state.Stamp(ReliablePacket());
        state.Stamp(ReliablePacket());
        var third = state.Stamp(ReliablePacket());
        const uint BitForSeqOne = 1u << (int)(ThirdSeq - FirstSeq - 1);
        state.OnReceive(new Packet { Seq = FirstSeq, Ack = third.Seq, AckBits = BitForSeqOne });
        clock.Advance(RetransmitStep);
        Assert.Equal(2u, Assert.Single(state.Poll().Resends!).Seq);
    }

    [Fact]
    public void ResentPacketCarriesCurrentAckFields()
    {
        state.Stamp(ReliablePacket());
        state.OnReceive(Incoming(ThirdSeq));
        clock.Advance(RetransmitStep);
        Assert.Equal(ThirdSeq, state.Poll().Resends![0].Ack);
    }

    [Fact]
    public void SessionExpiresAfterAllResendsWithoutAck()
    {
        state.Stamp(ReliablePacket());
        for (int attempt = 1; attempt <= Constants.RetransmitAttempts; attempt++)
        {
            clock.Advance(RetransmitStep);
            var result = state.Poll();
            Assert.Single(result.Resends!);
            Assert.False(result.IsExpired);
        }
        clock.Advance(RetransmitStep);
        Assert.True(state.Poll().IsExpired);
    }

    [Fact]
    public void AckEventIsDueAfterDelayWhenNothingWasSent()
    {
        state.OnReceive(Incoming(FirstSeq, Constants.FlagReliable));
        clock.Advance(AckDelayStep - AlmostStep);
        Assert.False(state.Poll().SendAck);
        clock.Advance(AlmostStep);
        Assert.True(state.Poll().SendAck);
    }

    [Fact]
    public void AckEventIsNotDueForUnreliablePacketOrAfterAnyPacketWasSent()
    {
        state.OnReceive(Incoming(FirstSeq));
        clock.Advance(AckDelayStep);
        Assert.False(state.Poll().SendAck);
        state.OnReceive(Incoming(FarSeq, Constants.FlagReliable));
        state.Stamp(new Packet());
        clock.Advance(AckDelayStep);
        Assert.False(state.Poll().SendAck);
    }

    [Fact]
    public void DuplicateReliablePacketStartsAckAgain()
    {
        var reliable = Incoming(FirstSeq, Constants.FlagReliable);
        state.OnReceive(reliable);
        clock.Advance(AckDelayStep);
        state.Stamp(new Packet());
        Assert.False(state.OnReceive(reliable));
        clock.Advance(AckDelayStep);
        Assert.True(state.Poll().SendAck);
    }

    [Fact]
    public void ReliablePacketMoreThan32BelowHighestGetsAnExplicitAck()
    {
        state.OnReceive(Incoming(FarSeq));
        var late = Incoming(FarSeq - Reliability.AckBitsCount - 1, Constants.FlagReliable);
        Assert.True(state.OnReceive(late));
        Assert.False(state.OnReceive(late));
        var acks = state.Poll().ExplicitAcks!;
        Assert.Equal([late.Seq, late.Seq], acks);
        Assert.Null(state.Poll().ExplicitAcks);
    }

    [Fact]
    public void PacketsThatAckBitsCanNameGetNoExplicitAck()
    {
        state.OnReceive(Incoming(FarSeq));
        state.OnReceive(Incoming(FarSeq - Reliability.AckBitsCount, Constants.FlagReliable));
        state.OnReceive(Incoming(FarSeq - Reliability.AckBitsCount - 1));
        Assert.Null(state.Poll().ExplicitAcks);
    }

    [Fact]
    public void ReleaseRemovesOnePacketFromTheResendQueue()
    {
        var first = state.Stamp(ReliablePacket());
        var second = state.Stamp(ReliablePacket());
        state.Release(first.Seq);
        clock.Advance(RetransmitStep);
        Assert.Equal(second.Seq, Assert.Single(state.Poll().Resends!).Seq);
    }
}
