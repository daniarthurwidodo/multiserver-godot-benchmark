using System.Buffers.Binary;
using System.Net;
using MpBench.Metrics;
using MpBench.Protocol;
using MpBench.Session;
using MpBench.Transport;

namespace MpBench.Tests;

// With 5% loss in both directions every reliable message arrives exactly once and no session ends.
// One message each step is 100 packets each second in each direction. The ack_bits field covers
// 32 packets, so a much higher rate would stop an ack for a packet that was lost twice.
public class LossyLinkTests
{
    private const double LossRate = 0.05;
    private const int LossSeed = 20260101;
    private const int MessagesPerDirection = 2000;
    private const int MaxSteps = 4000;
    private const int ClientCount = 2;
    private const int FirstPort = 41000;
    private const int MessagePayloadBytes = 5;
    private static readonly TimeSpan StepDuration = TimeSpan.FromMilliseconds(10);

    private sealed class LossyLink(int seed)
    {
        private readonly Random random = new(seed);

        public bool IsEnabled { get; set; }
        public int Dropped { get; private set; }

        public bool Drops()
        {
            bool isDropped = IsEnabled && random.NextDouble() < LossRate;
            if (isDropped) Dropped++;
            return isDropped;
        }
    }

    // The server's view of one client. A packet to the client can get lost.
    private sealed class LossyConn(Remote remote, LossyLink link) : IConn
    {
        public Remote Remote { get; } = remote;
        public bool IsLossy => true;
        public List<byte[]> Inbox { get; private set; } = [];

        public void Send(ReadOnlySpan<byte> data)
        {
            if (!link.Drops()) Inbox.Add(data.ToArray());
        }

        public void Close()
        {
        }

        public List<byte[]> TakeInbox()
        {
            var taken = Inbox;
            Inbox = [];
            return taken;
        }
    }

    private sealed class MessageCounter : ISessionListener
    {
        public Dictionary<uint, Dictionary<uint, int>> Received { get; } = [];
        public List<uint> Left { get; } = [];

        public void OnJoin(uint player) => Received[player] = [];

        public void OnLeave(uint player) => Left.Add(player);

        public void OnPacket(uint player, Packet packet, long recvAt)
        {
            if (IsMessage(packet)) Count(Received[player], packet);
        }
    }

    private sealed class LossyClient(SessionManager manager, LossyConn conn, LossyLink link, FakeClock clock, uint sessionId)
    {
        public Reliability State { get; } = new(clock.Read);
        public Dictionary<uint, int> Received { get; } = [];
        public uint SessionId { get; } = sessionId;

        public void SendMessage(uint index) => Transmit(State.Stamp(MessagePacket(index)));

        public void ReceiveAll()
        {
            foreach (var wire in conn.TakeInbox())
            {
                var packet = SessionFixture.Decode(wire);
                bool isNew = State.OnReceive(packet);
                ReleaseExplicitAck(packet);
                if (isNew && IsMessage(packet)) Count(Received, packet);
            }
        }

        public void Service()
        {
            var result = State.Poll();
            Assert.False(result.IsExpired, "client session expired");
            foreach (var resend in result.Resends ?? []) Transmit(resend);
            foreach (uint seq in result.ExplicitAcks ?? []) Transmit(State.Stamp(EventPacket(SessionManager.ExplicitAckPayload(seq))));
            if (result.SendAck) Transmit(State.Stamp(EventPacket([(byte)EventKind.Ack])));
        }

        private void Transmit(Packet packet)
        {
            var buffer = new byte[Constants.MaxPacketBytes];
            PacketCodec.Encode(packet with { Version = Constants.Version, Session = SessionId }, buffer, out int length);
            if (!link.Drops()) manager.OnPacket(conn, buffer.AsSpan(0, length), MpBench.Metrics.Clock.Now());
        }

        private void ReleaseExplicitAck(Packet packet)
        {
            bool isExplicit = packet.Type == MessageType.Event && packet.Payload.Length == MessagePayloadBytes;
            if (isExplicit && packet.Payload.Span[0] == (byte)EventKind.Ack) State.Release(BinaryPrimitives.ReadUInt32LittleEndian(packet.Payload.Span[1..]));
        }
    }

    private static Packet EventPacket(byte[] payload) => new() { Type = MessageType.Event, Payload = payload };

    private static Packet MessagePacket(uint index)
    {
        var payload = new byte[MessagePayloadBytes];
        payload[0] = (byte)EventKind.MatchStart;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(1), index);
        return new Packet { Type = MessageType.Event, Flags = Constants.FlagReliable, Payload = payload };
    }

    private static bool IsMessage(Packet packet) =>
        (packet.Flags & Constants.FlagReliable) != 0 && packet.Payload.Length == MessagePayloadBytes && packet.Payload.Span[0] == (byte)EventKind.MatchStart;

    private static void Count(Dictionary<uint, int> counts, Packet packet)
    {
        uint index = BinaryPrimitives.ReadUInt32LittleEndian(packet.Payload.Span[1..]);
        counts[index] = counts.GetValueOrDefault(index) + 1;
    }

    private static void AssertEachIndexOnce(string receiver, Dictionary<uint, int> counts)
    {
        Assert.True(counts.Count == MessagesPerDirection, $"{receiver} got {counts.Count} of {MessagesPerDirection} messages");
        foreach (var (index, count) in counts) Assert.True(count == 1, $"{receiver} got message {index} {count} times");
    }

    [Fact]
    public void EveryReliableMessageArrivesOnceWithFivePercentLoss()
    {
        var link = new LossyLink(LossSeed);
        var clock = new FakeClock();
        var counter = new MessageCounter();
        var collector = new Collector(new CollectorLabels("server", "csharp", "fighting"), new ProcessSampler());
        var manager = new SessionManager(Scenario.Fighting, collector) { ReliabilityClock = clock.Read };
        manager.SetListener(counter);
        var clients = Enumerable.Range(0, ClientCount).Select(number => Join(manager, clock, link, FirstPort + number)).ToList();
        link.IsEnabled = true;

        for (int step = 0; step < MaxSteps && !IsDone(clients, counter); step++)
        {
            clock.Advance(StepDuration);
            if (step < MessagesPerDirection) SendBatch(manager, clients, (uint)step);
            foreach (var client in clients)
            {
                client.ReceiveAll();
                client.Service();
            }
            manager.PollReliable();
        }

        Assert.True(link.Dropped > 0, "the link dropped no packet, the test proves nothing");
        Assert.Empty(counter.Left);
        foreach (var client in clients)
        {
            AssertEachIndexOnce("client", client.Received);
            AssertEachIndexOnce("server", counter.Received[client.SessionId]);
        }
    }

    private static LossyClient Join(SessionManager manager, FakeClock clock, LossyLink link, int port)
    {
        var conn = new LossyConn(Remote.From(IPAddress.Loopback, port), link);
        var buffer = new byte[Constants.MaxPacketBytes];
        var join = new Packet { Version = Constants.Version, Type = MessageType.Join, Payload = new[] { (byte)Scenario.Fighting } };
        PacketCodec.Encode(join, buffer, out int length);
        manager.OnPacket(conn, buffer.AsSpan(0, length), MpBench.Metrics.Clock.Now());
        uint sessionId = SessionFixture.Decode(conn.TakeInbox()[0]).Session;
        return new LossyClient(manager, conn, link, clock, sessionId);
    }

    private static void SendBatch(SessionManager manager, List<LossyClient> clients, uint index)
    {
        foreach (var client in clients)
        {
            client.SendMessage(index);
            manager.Send(client.SessionId, MessagePacket(index), 0);
        }
    }

    private static bool IsDone(List<LossyClient> clients, MessageCounter counter) =>
        clients.All(client => client.Received.Count >= MessagesPerDirection && counter.Received[client.SessionId].Count >= MessagesPerDirection);
}
