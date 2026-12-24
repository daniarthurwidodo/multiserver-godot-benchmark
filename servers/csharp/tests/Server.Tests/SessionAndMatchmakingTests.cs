using MpBench.Match;
using MpBench.Matchmaking;
using MpBench.Metrics;
using MpBench.Protocol;
using MpBench.Session;
using MpBench.Transport;

namespace MpBench.Tests;

internal sealed class FakeConn(Remote remote) : IConn
{
    public Remote Remote { get; } = remote;
    public bool IsLossy { get; init; } = true;
    public List<byte[]> Sent { get; } = [];
    public bool IsClosed { get; private set; }

    public void Send(ReadOnlySpan<byte> data) => Sent.Add(data.ToArray());

    public void Close() => IsClosed = true;

    public Packet LastPacket()
    {
        Assert.Equal(PacketError.None, PacketCodec.Decode(Sent[^1], out var packet));
        return packet;
    }
}

internal sealed class RecordingListener : ISessionListener
{
    public List<uint> Joined { get; } = [];
    public List<uint> Left { get; } = [];
    public List<uint> PacketPlayers { get; } = [];

    public void OnJoin(uint player) => Joined.Add(player);

    public void OnLeave(uint player) => Left.Add(player);

    public void OnPacket(uint player, Packet packet, long recvAt) => PacketPlayers.Add(player);
}

public class SessionManagerTests
{
    private readonly Collector collector = new(new CollectorLabels("server", "csharp", "echo"), new ProcessSampler());
    private readonly RecordingListener listener = new();

    private SessionManager NewManager(int maxSessions = SessionManager.MaxSessions)
    {
        var manager = new SessionManager(Scenario.Echo, collector, maxSessions);
        manager.SetListener(listener);
        return manager;
    }

    private static FakeConn Conn(int port) => new(Remote.From(System.Net.IPAddress.Loopback, port));

    private static byte[] Wire(MessageType type, uint session, byte[]? payload = null)
    {
        var buffer = new byte[Constants.MaxPacketBytes];
        var packet = new Packet { Version = 1, Type = type, Session = session, Seq = 1, ClientTime = 5, Payload = payload ?? [] };
        PacketCodec.Encode(packet, buffer, out int length);
        return buffer[..length];
    }

    private uint Join(SessionManager manager, FakeConn conn)
    {
        manager.OnPacket(conn, Wire(MessageType.Join, 0, [(byte)Scenario.Echo]), Clock.Now());
        return conn.LastPacket().Session;
    }

    [Fact]
    public void JoinCreatesASessionAndSendsWelcomeWithTheClientTime()
    {
        var manager = NewManager();
        var conn = Conn(1000);
        uint session = Join(manager, conn);
        Assert.NotEqual(0u, session);
        Assert.Equal(MessageType.Welcome, conn.LastPacket().Type);
        Assert.Equal(5UL, conn.LastPacket().ClientTime);
        Assert.Equal([session], listener.Joined);
        Assert.Equal(session, Join(manager, conn));
        Assert.Single(listener.Joined);
    }

    [Fact]
    public void ASessionIsValidOnlyFromTheAddressOfTheJoin()
    {
        var manager = NewManager();
        var owner = Conn(1000);
        var thief = Conn(2000);
        uint session = Join(manager, owner);
        manager.OnPacket(thief, Wire(MessageType.Ping, session), Clock.Now());
        Assert.Empty(listener.PacketPlayers);
        manager.OnPacket(owner, Wire(MessageType.Ping, session), Clock.Now());
        Assert.Equal([session], listener.PacketPlayers);
        Assert.Equal(1UL, collector.Flush().Errors);
    }

    [Fact]
    public void InvalidPacketsAndOtherScenariosCountErrorsAndGetNoReply()
    {
        var manager = NewManager();
        var conn = Conn(1000);
        manager.OnPacket(conn, [1, 2, 3], Clock.Now());
        manager.OnPacket(conn, Wire(MessageType.Join, 0, [(byte)Scenario.Racing]), Clock.Now());
        manager.OnPacket(conn, Wire(MessageType.Ping, 12345), Clock.Now());
        Assert.Empty(conn.Sent);
        Assert.Equal(3UL, collector.Flush().Errors);
    }

    [Fact]
    public void AJoinAboveTheSessionLimitIsRejected()
    {
        var manager = NewManager(maxSessions: 1);
        Join(manager, Conn(1));
        var second = Conn(2);
        manager.OnPacket(second, Wire(MessageType.Join, 0, [(byte)Scenario.Echo]), Clock.Now());
        Assert.Empty(second.Sent);
        Assert.Equal(1UL, collector.Flush().Errors);
    }

    [Fact]
    public void CloseRemovesTheSessionOnce()
    {
        var manager = NewManager();
        var conn = Conn(1000);
        uint session = Join(manager, conn);
        manager.OnClose(conn);
        manager.OnClose(conn);
        Assert.Equal([session], listener.Left);
        Assert.True(conn.IsClosed);
        var line = collector.Flush();
        Assert.Equal(0, line.Clients);
        Assert.Equal(1UL, line.Disconnects);
    }

    [Fact]
    public void RepliesGrowInSequenceAndReportProcessingTime()
    {
        var manager = NewManager();
        var conn = Conn(1000);
        uint session = Join(manager, conn);
        uint firstSeq = conn.LastPacket().Seq;
        manager.Send(session, new Packet { Type = MessageType.Ping, Payload = new byte[] { 1 } }, Clock.Now());
        Assert.True(conn.LastPacket().Seq > firstSeq);
        Assert.Equal(2UL, collector.Flush().PacketsOut);
    }
}

public class MatchmakerTests
{
    private readonly Collector collector = new(new CollectorLabels("server", "csharp", "room"), new ProcessSampler());

    private sealed class CountingGame(List<uint> joined) : IGame
    {
        public void OnJoin(uint player) => joined.Add(player);

        public void OnLeave(uint player)
        {
        }

        public void OnPacket(uint player, Packet packet, long recvAt)
        {
        }
    }

    [Fact]
    public async Task AFullRoomClosesAndTheNextPlayerOpensAnotherRoom()
    {
        var games = new List<List<uint>>();
        var matchmaker = new Matchmaker(() =>
        {
            var joined = new List<uint>();
            games.Add(joined);
            return new CountingGame(joined);
        }, 3, collector);
        for (uint player = 1; player <= 4; player++) matchmaker.OnJoin(player);
        await Task.Delay(200);
        Assert.Equal(2, games.Count);
        Assert.Equal([1u, 2u, 3u], games[0]);
        Assert.Equal([4u], games[1]);
    }

    [Fact]
    public void APacketOfAPlayerWithoutAMatchCountsOneError()
    {
        var matchmaker = new Matchmaker(() => new CountingGame([]), 1, collector);
        matchmaker.OnPacket(9, new Packet(), 0);
        Assert.Equal(1UL, collector.Flush().Errors);
    }

    [Fact]
    public async Task ALeavingPlayerDoesNotFreeItsPlace()
    {
        var games = new List<List<uint>>();
        var matchmaker = new Matchmaker(() =>
        {
            var joined = new List<uint>();
            games.Add(joined);
            return new CountingGame(joined);
        }, 2, collector);
        matchmaker.OnJoin(1);
        matchmaker.OnLeave(1);
        matchmaker.OnJoin(2);
        await Task.Delay(200);
        Assert.Equal(2, games.Count);
    }
}
