using MpBench.Games;
using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.Tests;

internal sealed class RecordingOutput : IPlayerOutput
{
    public List<(uint Player, Packet Packet, long RecvAt)> Sent { get; } = [];
    public List<(uint Player, string Reason)> Rejected { get; } = [];

    public void Send(uint player, in Packet packet, long recvAt) => Sent.Add((player, packet, recvAt));

    public void Reject(uint player, string reason) => Rejected.Add((player, reason));
}

public class GameTests
{
    private static Packet Ping(byte[] payload, ulong clientTime = 99) =>
        new() { Type = MessageType.Ping, ClientTime = clientTime, Payload = payload };

    [Fact]
    public void EchoSendsThePingBackToTheSender()
    {
        var output = new RecordingOutput();
        new Echo(output).OnPacket(7, Ping([1, 2, 3]), 55);
        var (player, packet, recvAt) = Assert.Single(output.Sent);
        Assert.Equal(7u, player);
        Assert.Equal(99UL, packet.ClientTime);
        Assert.Equal(new byte[] { 1, 2, 3 }, packet.Payload.ToArray());
        Assert.Equal(55, recvAt);
    }

    [Fact]
    public void RoomSendsToEveryMemberInJoinOrderIncludingTheSender()
    {
        var output = new RecordingOutput();
        var room = new Room(output);
        foreach (uint member in new uint[] { 30, 10, 20 }) room.OnJoin(member);
        room.OnPacket(10, Ping([10, 0, 0, 0, 9]), 5);
        Assert.Equal([30u, 10u, 20u], output.Sent.Select(sent => sent.Player));
        Assert.All(output.Sent, sent => Assert.Equal(5, sent.RecvAt));
    }

    [Fact]
    public void RoomDropsAShortPayloadAndCountsOneRejection()
    {
        var output = new RecordingOutput();
        var room = new Room(output);
        room.OnJoin(1);
        room.OnPacket(1, Ping([1, 2, 3]), 5);
        Assert.Empty(output.Sent);
        Assert.Equal(1u, Assert.Single(output.Rejected).Player);
    }

    [Fact]
    public void RoomStopsSendingToAMemberThatLeft()
    {
        var output = new RecordingOutput();
        var room = new Room(output);
        room.OnJoin(1);
        room.OnJoin(2);
        room.OnLeave(1);
        room.OnPacket(2, Ping([2, 0, 0, 0]), 5);
        Assert.Equal(2u, Assert.Single(output.Sent).Player);
    }
}
