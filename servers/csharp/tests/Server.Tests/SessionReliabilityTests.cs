using System.Net;
using MpBench.Metrics;
using MpBench.Protocol;
using MpBench.Session;
using MpBench.Transport;

namespace MpBench.Tests;

internal sealed class PacketListener : ISessionListener
{
    public List<Packet> Delivered { get; } = [];
    public List<uint> Left { get; } = [];

    public void OnJoin(uint player)
    {
    }

    public void OnPacket(uint player, Packet packet, long recvAt) => Delivered.Add(packet);

    public void OnLeave(uint player) => Left.Add(player);
}

// A client that plays the UDP side of the reliability rules against a manager.
internal sealed class SessionFixture
{
    private const int FirstPort = 40000;
    private readonly Scenario scenario;
    private uint clientSeq;

    public SessionFixture(Scenario scenario, bool isLossy = true, int port = FirstPort)
    {
        this.scenario = scenario;
        Collector = new Collector(new CollectorLabels("server", "csharp", scenario.ToString()), new ProcessSampler());
        Manager = new SessionManager(scenario, Collector) { ReliabilityClock = Clock.Read };
        Manager.SetListener(Listener);
        Conn = new FakeConn(Remote.From(IPAddress.Loopback, port)) { IsLossy = isLossy };
        Manager.OnPacket(Conn, Encode(new Packet { Type = MessageType.Join, Payload = new[] { (byte)scenario } }), MpBench.Metrics.Clock.Now());
        SessionId = Decode(Conn.Sent[0]).Session;
        Conn.Sent.Clear();
        Collector.Flush();
    }

    public FakeClock Clock { get; } = new();
    public PacketListener Listener { get; } = new();
    public Collector Collector { get; }
    public SessionManager Manager { get; }
    public FakeConn Conn { get; }
    public uint SessionId { get; }

    public static Packet Decode(byte[] wire)
    {
        Assert.Equal(PacketError.None, PacketCodec.Decode(wire, out var packet));
        return packet;
    }

    public List<Packet> SentPackets() => Conn.Sent.Select(Decode).ToList();

    public byte[] Encode(Packet packet)
    {
        var buffer = new byte[Constants.MaxPacketBytes];
        PacketCodec.Encode(packet with { Version = Constants.Version, Session = packet.Session == 0 ? SessionId : packet.Session }, buffer, out int length);
        return buffer[..length];
    }

    // Sends a packet with the next client seq. Returns the seq.
    public uint ClientSend(MessageType type, byte flags = 0, uint ack = 0, byte[]? payload = null)
    {
        clientSeq++;
        ClientResend(new Packet { Type = type, Flags = flags, Seq = clientSeq, Ack = ack, Payload = payload ?? [] });
        return clientSeq;
    }

    public void ClientResend(Packet packet) => Manager.OnPacket(Conn, Encode(packet), MpBench.Metrics.Clock.Now());

    public void ServerSendReliable() =>
        Manager.Send(SessionId, new Packet { Type = MessageType.Event, Flags = Constants.FlagReliable, Payload = new byte[] { (byte)EventKind.MatchStart } }, 0);

    public void Poll(TimeSpan step)
    {
        Clock.Advance(step);
        Manager.PollReliable();
    }
}

public class SessionReliabilityTests
{
    private static readonly TimeSpan RetransmitStep = TimeSpan.FromMilliseconds(Constants.RetransmitMs);
    private static readonly TimeSpan AckDelayStep = TimeSpan.FromMilliseconds(Constants.AckDelayMs);
    private static readonly byte[] AckKind = [(byte)EventKind.Ack];

    [Fact]
    public void ReliableSendIsResentWithSameSeqAndCounted()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ServerSendReliable();
        fixture.Poll(RetransmitStep);
        var packets = fixture.SentPackets();
        Assert.Equal(2, packets.Count);
        Assert.Equal(packets[0].Seq, packets[1].Seq);
        Assert.Equal(2UL, fixture.Collector.Flush().PacketsOut);
    }

    [Fact]
    public void AckFromClientStopsResend()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ServerSendReliable();
        fixture.ClientSend(MessageType.Input, ack: fixture.SentPackets()[0].Seq);
        fixture.Poll(RetransmitStep);
        Assert.Single(fixture.SentPackets());
    }

    [Fact]
    public void SessionEndsAfterResendsWithoutAckAndCountsOneDisconnect()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ServerSendReliable();
        for (int attempt = 0; attempt <= Constants.RetransmitAttempts; attempt++) fixture.Poll(RetransmitStep);
        Assert.Equal([fixture.SessionId], fixture.Listener.Left);
        Assert.True(fixture.Conn.IsClosed);
        Assert.Equal(1 + Constants.RetransmitAttempts, fixture.Conn.Sent.Count);
        var line = fixture.Collector.Flush();
        Assert.Equal((1UL, 0L), (line.Disconnects, line.Clients));
    }

    [Fact]
    public void DuplicateReachesListenerOnceAndCountsAsNothing()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        uint seq = fixture.ClientSend(MessageType.Input);
        fixture.ClientResend(new Packet { Type = MessageType.Input, Seq = seq });
        Assert.Single(fixture.Listener.Delivered);
        var line = fixture.Collector.Flush();
        Assert.Equal((1UL, 0UL), (line.PacketsIn, line.Errors));
    }

    [Fact]
    public void AckEventIsSentAfterDelayAndCarriesAckFields()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        uint seq = fixture.ClientSend(MessageType.Event, Constants.FlagReliable, payload: [(byte)EventKind.Checksum]);
        fixture.Poll(AckDelayStep - TimeSpan.FromMilliseconds(1));
        Assert.Empty(fixture.Conn.Sent);
        fixture.Poll(TimeSpan.FromMilliseconds(1));
        var ack = Assert.Single(fixture.SentPackets());
        Assert.Equal((MessageType.Event, (byte)0, seq), (ack.Type, ack.Flags, ack.Ack));
        Assert.Equal(AckKind, ack.Payload.ToArray());
        fixture.Poll(AckDelayStep);
        Assert.Single(fixture.Conn.Sent);
    }

    [Fact]
    public void AckEventIsNotSentWhenAnotherPacketCarriedTheAck()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ClientSend(MessageType.Event, Constants.FlagReliable, payload: [(byte)EventKind.Checksum]);
        fixture.Manager.Send(fixture.SessionId, new Packet { Type = MessageType.Input }, 0);
        fixture.Poll(AckDelayStep);
        Assert.Single(fixture.Conn.Sent);
    }

    [Fact]
    public void WebSocketSessionHasNoReliabilityLayer()
    {
        var fixture = new SessionFixture(Scenario.Fighting, isLossy: false);
        fixture.ServerSendReliable();
        uint seq = fixture.ClientSend(MessageType.Input);
        fixture.ClientResend(new Packet { Type = MessageType.Input, Seq = seq });
        fixture.Poll(10 * RetransmitStep);
        Assert.Equal(2, fixture.Listener.Delivered.Count);
        Assert.Single(fixture.Conn.Sent);
        Assert.Empty(fixture.Listener.Left);
    }

    [Fact]
    public void EchoSessionOnUdpKeepsAckFieldsZero()
    {
        var fixture = new SessionFixture(Scenario.Echo);
        fixture.ClientSend(MessageType.Ping);
        fixture.Manager.Send(fixture.SessionId, new Packet { Type = MessageType.Ping }, 0);
        var sent = fixture.SentPackets()[0];
        Assert.Equal((0u, 0u), (sent.Ack, sent.AckBits));
        fixture.Poll(10 * RetransmitStep);
        Assert.Single(fixture.Conn.Sent);
    }

    [Fact]
    public void LateResendBeyond32SeqsGetsAnExplicitAckThatStopsTheSenderResend()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        const uint LateSeq = 5;
        const uint HighSeq = 100;
        fixture.ClientResend(new Packet { Type = MessageType.Input, Seq = HighSeq });
        fixture.ClientResend(new Packet { Type = MessageType.Event, Flags = Constants.FlagReliable, Seq = LateSeq, Payload = new[] { (byte)EventKind.Checksum } });
        fixture.ClientResend(new Packet { Type = MessageType.Event, Flags = Constants.FlagReliable, Seq = LateSeq, Payload = new[] { (byte)EventKind.Checksum } });
        fixture.Poll(TimeSpan.FromMilliseconds(1));
        var explicitAcks = fixture.SentPackets().Where(packet => packet.Payload.Length == 5).ToList();
        Assert.Equal(2, explicitAcks.Count);
        Assert.Equal(SessionManager.ExplicitAckPayload(LateSeq), explicitAcks[0].Payload.ToArray());
        Assert.Equal(MessageType.Event, explicitAcks[0].Type);
        Assert.Equal((byte)0, explicitAcks[0].Flags);
    }

    [Fact]
    public void AckEventWithSeqClearsThatPacketFromTheResendQueue()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ServerSendReliable();
        fixture.ServerSendReliable();
        var sent = fixture.SentPackets();
        fixture.ClientSend(MessageType.Event, payload: SessionManager.ExplicitAckPayload(sent[0].Seq));
        fixture.Conn.Sent.Clear();
        fixture.Poll(RetransmitStep);
        Assert.Equal(sent[1].Seq, Assert.Single(fixture.SentPackets()).Seq);
        Assert.Empty(fixture.Listener.Delivered);
    }

    [Theory]
    [InlineData(2)]
    [InlineData(4)]
    [InlineData(6)]
    public void AckEventWithWrongPayloadLengthCountsOneError(int payloadLength)
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        var payload = new byte[payloadLength];
        payload[0] = (byte)EventKind.Ack;
        fixture.ClientSend(MessageType.Event, payload: payload);
        Assert.Equal(1UL, fixture.Collector.Flush().Errors);
        Assert.Empty(fixture.Listener.Delivered);
    }

    [Fact]
    public void AckEventWithoutSeqIsValidAndNeverReachesTheGame()
    {
        var fixture = new SessionFixture(Scenario.Fighting);
        fixture.ClientSend(MessageType.Event, payload: AckKind);
        Assert.Empty(fixture.Listener.Delivered);
        Assert.Equal(0UL, fixture.Collector.Flush().Errors);
    }

    [Fact]
    public void AckEventOnWebSocketReachesTheGame()
    {
        var fixture = new SessionFixture(Scenario.Fighting, isLossy: false);
        fixture.ClientSend(MessageType.Event, payload: AckKind);
        Assert.Single(fixture.Listener.Delivered);
    }
}
