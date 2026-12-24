using System.Collections.Concurrent;
using System.Diagnostics;
using MpBench.Logging;
using MpBench.Metrics;
using MpBench.Protocol;
using MpBench.Transport;

namespace MpBench.Session;

// Owns the player sessions. It checks every packet before a game sees it.
public sealed partial class SessionManager : ITransportHandler
{
    public const int MaxSessions = 200_000;
    public static readonly TimeSpan IdleTimeout = TimeSpan.FromSeconds(30);
    private static readonly TimeSpan IdleSweepInterval = TimeSpan.FromSeconds(1);
    private const string ReasonSessionLimit = "session limit reached";
    private const string ReasonOtherScenario = "join for another scenario";
    private const string ReasonUnknownSession = "unknown session";
    private const string ReasonOtherRemote = "session used from another remote";
    private const string ReasonInvalidPrefix = "invalid packet: ";

    private readonly Scenario scenario;
    private readonly Collector collector;
    private readonly int maxSessions;
    private readonly bool useReliable;
    private readonly RateLimitedLog rejected = new();
    private readonly ConcurrentDictionary<uint, PlayerSession> byId = new();
    private readonly ConcurrentDictionary<Remote, PlayerSession> byRemote = new();
    private readonly object createGate = new();
    private ISessionListener listener = null!;
    private int sessionCount;
    private uint lastId;

    public SessionManager(Scenario scenario, Collector collector, int maxSessions = MaxSessions)
    {
        this.scenario = scenario;
        this.collector = collector;
        this.maxSessions = maxSessions;
        useReliable = ReliableScenarios.Contains(scenario);
    }

    // The clock of the reliability layer, in Stopwatch ticks. A test can replace it.
    public Func<long> ReliabilityClock { get; init; } = Stopwatch.GetTimestamp;

    public void SetListener(ISessionListener value) => listener = value;

    public void OnPacket(IConn from, ReadOnlySpan<byte> data, long recvAt)
    {
        var error = PacketCodec.Decode(data, out var packet);
        if (error == PacketError.None && IsDuplicate(from, packet)) return;
        collector.AddPacketIn(data.Length);
        if (error != PacketError.None)
        {
            Reject(ReasonInvalidPrefix + PacketErrors.Describe(error), from, "bytes", data.Length);
            return;
        }
        if (packet.Type == MessageType.Join) HandleJoin(from, packet, recvAt);
        else HandleSessionPacket(from, packet, recvAt);
    }

    public void OnInvalid(IConn from, string reason) => Reject(reason, from);

    public void OnClose(IConn from)
    {
        if (byRemote.TryGetValue(from.Remote, out var found)) Remove(found);
    }

    // The game calls this to send a packet to one player. recvAt is the arrival stamp of the packet that caused the reply.
    public void Send(uint player, in Packet packet, long recvAt)
    {
        if (byId.TryGetValue(player, out var target)) Send(target, packet, recvAt);
    }

    // Counts one error for a packet that a game dropped.
    public void Reject(uint player, string reason)
    {
        collector.AddError();
        rejected.Warn("packet rejected", "reason", reason, "session", player);
    }

    public async Task RunSweeperAsync(CancellationToken stop)
    {
        using var timer = new PeriodicTimer(IdleSweepInterval);
        try
        {
            while (await timer.WaitForNextTickAsync(stop)) RemoveIdle();
        }
        catch (OperationCanceledException)
        {
            Log.Debug("idle sweeper stopped");
        }
    }

    private void Reject(string reason, IConn from, params object?[] fields)
    {
        collector.AddError();
        rejected.Warn("packet rejected", [.. new object?[] { "reason", reason, "remote", from.Remote.ToString() }, .. fields]);
    }

    private void HandleJoin(IConn from, Packet packet, long recvAt)
    {
        byte requested = packet.Payload.Span[0];
        if (requested != (byte)scenario)
        {
            Reject(ReasonOtherScenario, from, "got", requested, "want", (byte)scenario);
            return;
        }
        var joined = FindOrCreate(from, out bool isNew);
        if (joined is null)
        {
            Reject(ReasonSessionLimit, from);
            return;
        }
        if (isNew) listener.OnJoin(joined.Id);
        Send(joined, new Packet { Type = MessageType.Welcome, ClientTime = packet.ClientTime }, recvAt);
    }

    private PlayerSession? FindOrCreate(IConn from, out bool isNew)
    {
        isNew = false;
        lock (createGate)
        {
            if (byRemote.TryGetValue(from.Remote, out var existing))
            {
                existing.Touch();
                return existing;
            }
            if (sessionCount >= maxSessions) return null;
            var created = new PlayerSession(AllocateId(), from, NewReliability(from));
            byId[created.Id] = created;
            byRemote[from.Remote] = created;
            Interlocked.Increment(ref sessionCount);
            collector.AddClients(1);
            Log.Debug("session created", "session", created.Id, "remote", from.Remote.ToString());
            isNew = true;
            return created;
        }
    }

    // Skips 0, which means "no session" on the wire, and IDs still in use after a wrap.
    // The caller holds createGate and has checked the limit, so a free ID exists.
    private uint AllocateId()
    {
        while (true)
        {
            lastId = unchecked(lastId + 1);
            if (lastId != 0 && !byId.ContainsKey(lastId)) return lastId;
        }
    }

    private void HandleSessionPacket(IConn from, Packet packet, long recvAt)
    {
        if (!byId.TryGetValue(packet.Session, out var found))
        {
            Reject(ReasonUnknownSession, from, "session", packet.Session, "type", packet.Type.ToString());
            return;
        }
        if (found.Conn.Remote != from.Remote)
        {
            Reject(ReasonOtherRemote, from, "session", packet.Session);
            return;
        }
        found.Touch();
        if (HandleAckEvent(found, packet)) return;
        listener.OnPacket(found.Id, packet, recvAt);
    }

    private void Send(PlayerSession target, in Packet packet, long recvAt)
    {
        long procUs = recvAt == 0 ? 0 : Clock.MicrosSince(recvAt);
        var outgoing = packet with { Version = Constants.Version, Session = target.Id };
        outgoing = target.Reliability is null ? outgoing with { Seq = target.NextSeq() } : target.Reliability.Stamp(outgoing);
        outgoing = outgoing with { ServerProcUs = (uint)Math.Clamp(procUs, 0, uint.MaxValue) };
        if (recvAt != 0) collector.RecordProc(procUs);
        Write(target, outgoing);
    }

    // Encodes the packet, sends it and counts it. A resend uses it too.
    private void Write(PlayerSession target, in Packet packet)
    {
        Span<byte> wire = stackalloc byte[Constants.MaxPacketBytes];
        try
        {
            var error = PacketCodec.Encode(packet, wire, out int length);
            if (error != PacketError.None) throw new InvalidOperationException(PacketErrors.Describe(error));
            target.Conn.Send(wire[..length]);
            collector.AddPacketOut(length);
        }
        catch (Exception error)
        {
            collector.AddError();
            rejected.Warn("send failed", "session", target.Id, "remote", target.Conn.Remote.ToString(), "error", error.Message);
        }
    }

    private void Remove(PlayerSession target)
    {
        if (!byId.TryRemove(target.Id, out _)) return;
        byRemote.TryRemove(new KeyValuePair<Remote, PlayerSession>(target.Conn.Remote, target));
        Interlocked.Decrement(ref sessionCount);
        collector.AddClients(-1);
        collector.AddDisconnect();
        Log.Debug("session removed", "session", target.Id, "remote", target.Conn.Remote.ToString());
        listener.OnLeave(target.Id);
        target.Conn.Close();
    }

    private void RemoveIdle()
    {
        long cutoff = Stopwatch.GetTimestamp() - (long)(IdleTimeout.TotalSeconds * Stopwatch.Frequency);
        foreach (var candidate in byId.Values)
        {
            if (candidate.IsIdleSince(cutoff)) Remove(candidate);
        }
    }
}
