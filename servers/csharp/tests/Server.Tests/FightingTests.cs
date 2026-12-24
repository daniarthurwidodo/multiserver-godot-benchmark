using System.Buffers.Binary;
using MpBench.Games;
using MpBench.Protocol;

namespace MpBench.Tests;

public class FightingTests
{
    private const uint MatchId = 7;
    private const uint FirstPlayer = 11;
    private const uint SecondPlayer = 22;
    private const long ArrivalStamp = 123;
    private const ulong ClientTime = 456;

    private readonly RecordingOutput output = new();
    private readonly Fighting game;
    private int desyncs;

    public FightingTests() => game = new Fighting(output, () => desyncs++, MatchId);

    private void StartMatch()
    {
        game.OnJoin(FirstPlayer);
        game.OnJoin(SecondPlayer);
        output.Sent.Clear();
    }

    private static Packet Input(byte[] payload) => new() { Type = MessageType.Input, ClientTime = ClientTime, Payload = payload };

    private static byte[] ValidInput(uint frame, int count)
    {
        var payload = new byte[5 + 2 * count];
        BinaryPrimitives.WriteUInt32LittleEndian(payload, frame);
        payload[4] = (byte)count;
        return payload;
    }

    private static Packet Checksum(uint frame, uint hash)
    {
        var payload = new byte[9];
        payload[0] = (byte)EventKind.Checksum;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(1), frame);
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(5), hash);
        return new Packet { Type = MessageType.Event, Flags = Constants.FlagReliable, ClientTime = ClientTime, Payload = payload };
    }

    private static Packet Result(byte winner, uint frame, uint hash)
    {
        var payload = new byte[9];
        payload[0] = winner;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(1), frame);
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(5), hash);
        return new Packet { Type = MessageType.Result, Flags = Constants.FlagReliable, ClientTime = ClientTime, Payload = payload };
    }

    [Fact]
    public void MatchStartGoesToBothPlayersOnlyAfterTheSecondJoin()
    {
        game.OnJoin(FirstPlayer);
        Assert.Empty(output.Sent);
        game.OnJoin(SecondPlayer);
        Assert.Equal([FirstPlayer, SecondPlayer], output.Sent.Select(sent => sent.Player));
        uint seed = MatchId ^ Constants.Xorshift32Seed;
        for (int slot = 0; slot < 2; slot++)
        {
            var packet = output.Sent[slot].Packet;
            Assert.Equal((MessageType.Event, Constants.FlagReliable), (packet.Type, packet.Flags));
            Assert.Equal((byte)EventKind.MatchStart, packet.Payload.Span[0]);
            Assert.Equal((byte)slot, packet.Payload.Span[1]);
            Assert.Equal(seed, BinaryPrimitives.ReadUInt32LittleEndian(packet.Payload.Span[2..]));
        }
    }

    [Fact]
    public void ThirdPlayerGetsNoSeat()
    {
        StartMatch();
        game.OnJoin(33);
        game.OnPacket(33, Input(ValidInput(1, 1)), ArrivalStamp);
        Assert.Empty(output.Sent);
    }

    [Fact]
    public void InputGoesToTheOtherPlayerOnlyAndKeepsPayloadAndClientTime()
    {
        StartMatch();
        byte[] payload = ValidInput(9, 4);
        payload[6] = 0xAB;
        game.OnPacket(FirstPlayer, Input(payload), ArrivalStamp);
        var (player, packet, recvAt) = Assert.Single(output.Sent);
        Assert.Equal(SecondPlayer, player);
        Assert.Equal((MessageType.Input, (byte)0, ClientTime, ArrivalStamp), (packet.Type, packet.Flags, packet.ClientTime, recvAt));
        Assert.Equal(payload, packet.Payload.ToArray());
        game.OnPacket(SecondPlayer, Input(payload), ArrivalStamp);
        Assert.Equal(FirstPlayer, output.Sent[^1].Player);
    }

    [Theory]
    [InlineData(6)]
    [InlineData(0)]
    public void ShortInputIsDroppedWithOneError(int length)
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Input(new byte[length]), ArrivalStamp);
        Assert.Empty(output.Sent);
        Assert.Equal(FirstPlayer, Assert.Single(output.Rejected).Player);
    }

    [Theory]
    [InlineData(0, 7)]
    [InlineData(5, 15)]
    [InlineData(2, 8)]
    [InlineData(2, 10)]
    public void InputWithWrongCountOrLengthIsDroppedWithOneError(int count, int length)
    {
        StartMatch();
        var payload = new byte[length];
        payload[4] = (byte)count;
        game.OnPacket(FirstPlayer, Input(payload), ArrivalStamp);
        Assert.Empty(output.Sent);
        Assert.Single(output.Rejected);
    }

    [Fact]
    public void InputToAPlayerThatLeftIsNotSentAndIsNotAnError()
    {
        StartMatch();
        game.OnLeave(SecondPlayer);
        game.OnPacket(FirstPlayer, Input(ValidInput(1, 1)), ArrivalStamp);
        Assert.Empty(output.Sent);
        Assert.Empty(output.Rejected);
    }

    [Fact]
    public void EqualChecksumsAreForgottenWithoutDesync()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Checksum(59, 0xABCD), ArrivalStamp);
        game.OnPacket(SecondPlayer, Checksum(59, 0xABCD), ArrivalStamp);
        game.OnPacket(FirstPlayer, Checksum(59, 0xABCD), ArrivalStamp);
        Assert.Empty(output.Sent);
        Assert.Equal(0, desyncs);
    }

    [Fact]
    public void DifferentChecksumsCountOneDesyncAndTellBothPlayers()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Checksum(119, 1), ArrivalStamp);
        game.OnPacket(SecondPlayer, Checksum(119, 2), ArrivalStamp);
        Assert.Equal(1, desyncs);
        Assert.Equal([FirstPlayer, SecondPlayer], output.Sent.Select(sent => sent.Player));
        foreach (var (_, packet, recvAt) in output.Sent)
        {
            Assert.Equal((MessageType.Event, Constants.FlagReliable, ClientTime, ArrivalStamp), (packet.Type, packet.Flags, packet.ClientTime, recvAt));
            Assert.Equal((byte)EventKind.Desync, packet.Payload.Span[0]);
            Assert.Equal(119u, BinaryPrimitives.ReadUInt32LittleEndian(packet.Payload.Span[1..]));
        }
    }

    [Fact]
    public void WaitingChecksumListIsBoundedAndDropsTheOldestFrame()
    {
        StartMatch();
        for (uint frame = 0; frame <= Fighting.MaxWaitingFrames; frame++) game.OnPacket(FirstPlayer, Checksum(frame, 1), ArrivalStamp);
        game.OnPacket(SecondPlayer, Checksum(0, 2), ArrivalStamp);
        Assert.Equal(0, desyncs);
        game.OnPacket(SecondPlayer, Checksum(Fighting.MaxWaitingFrames, 2), ArrivalStamp);
        Assert.Equal(1, desyncs);
    }

    [Fact]
    public void RepeatedChecksumOfTheSamePlayerDoesNotCompareWithItself()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Checksum(59, 1), ArrivalStamp);
        game.OnPacket(FirstPlayer, Checksum(59, 2), ArrivalStamp);
        game.OnPacket(SecondPlayer, Checksum(59, 1), ArrivalStamp);
        Assert.Equal(0, desyncs);
        Assert.Empty(output.Rejected);
    }

    [Fact]
    public void InvalidChecksumAndUnknownEventsAreRejected()
    {
        StartMatch();
        var shortChecksum = Checksum(59, 1) with { Payload = new byte[] { (byte)EventKind.Checksum, 1, 2 } };
        game.OnPacket(FirstPlayer, shortChecksum, ArrivalStamp);
        foreach (byte kind in new[] { (byte)EventKind.MatchStart, (byte)EventKind.Desync, (byte)99 })
        {
            game.OnPacket(FirstPlayer, new Packet { Type = MessageType.Event, Payload = new[] { kind } }, ArrivalStamp);
        }
        game.OnPacket(FirstPlayer, new Packet { Type = MessageType.Event }, ArrivalStamp);
        Assert.Equal(5, output.Rejected.Count);
        Assert.Empty(output.Sent);
    }

    [Fact]
    public void AckEventIsIgnored()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, new Packet { Type = MessageType.Event, Payload = new[] { (byte)EventKind.Ack } }, ArrivalStamp);
        Assert.Empty(output.Rejected);
        Assert.Empty(output.Sent);
    }

    [Fact]
    public void EqualResultsAnswerBothPlayersWithStatusZero()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Result(0, 600, 0xFEED), ArrivalStamp);
        Assert.Empty(output.Sent);
        game.OnPacket(SecondPlayer, Result(0, 600, 0xFEED), ArrivalStamp);
        Assert.Equal([FirstPlayer, SecondPlayer], output.Sent.Select(sent => sent.Player));
        foreach (var (_, packet, _) in output.Sent)
        {
            Assert.Equal((MessageType.Result, Constants.FlagReliable), (packet.Type, packet.Flags));
            Assert.Equal(Result(0, 600, 0xFEED).Payload.ToArray().Prepend((byte)0).ToArray(), packet.Payload.ToArray());
        }
        Assert.Equal(0, desyncs);
    }

    [Fact]
    public void DifferentResultsCountDesyncAndSendTheFirstPlayersFields()
    {
        StartMatch();
        var first = Result(1, 600, 5);
        game.OnPacket(FirstPlayer, first, ArrivalStamp);
        game.OnPacket(SecondPlayer, Result(0, 600, 6), ArrivalStamp);
        Assert.Equal(1, desyncs);
        foreach (var (_, packet, _) in output.Sent) Assert.Equal(first.Payload.ToArray().Prepend((byte)1).ToArray(), packet.Payload.ToArray());
    }

    [Fact]
    public void ResultIsAnsweredOnceAndMalformedResultIsRejected()
    {
        StartMatch();
        game.OnPacket(FirstPlayer, Result(0, 1, 1), ArrivalStamp);
        game.OnPacket(SecondPlayer, Result(0, 1, 1), ArrivalStamp);
        game.OnPacket(SecondPlayer, Result(0, 1, 1), ArrivalStamp);
        Assert.Equal(2, output.Sent.Count);
        game.OnPacket(FirstPlayer, Result(0, 1, 1) with { Payload = new byte[3] }, ArrivalStamp);
        Assert.Single(output.Rejected);
    }

    [Fact]
    public void PacketsOfAnUnknownPlayerAndOtherTypesAreIgnored()
    {
        StartMatch();
        game.OnPacket(99, Input(ValidInput(1, 1)), ArrivalStamp);
        game.OnPacket(FirstPlayer, new Packet { Type = MessageType.Ping, Payload = new byte[4] }, ArrivalStamp);
        Assert.Empty(output.Sent);
        Assert.Empty(output.Rejected);
    }
}
