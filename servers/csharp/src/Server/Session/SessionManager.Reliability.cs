using System.Buffers.Binary;
using MpBench.Logging;
using MpBench.Protocol;
using MpBench.Transport;

namespace MpBench.Session;

// The reliability layer of the UDP sessions. See protocol/SPEC.md "Reliability".
public sealed partial class SessionManager
{
    private const int AckEventSeqBytes = 4;
    private const string ReasonAckPayload = "ack event payload is not valid";
    private static readonly HashSet<Scenario> ReliableScenarios = [Scenario.Fighting];
    private static readonly TimeSpan ReliabilityTick = TimeSpan.FromMilliseconds(Constants.AckDelayMs / 2.0);
    private static readonly byte[] AckEventPayload = [(byte)EventKind.Ack];

    // The ack event payload for one seq: the kind byte and the seq (u32, little-endian).
    public static byte[] ExplicitAckPayload(uint seq)
    {
        var payload = new byte[1 + AckEventSeqBytes];
        payload[0] = (byte)EventKind.Ack;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(1), seq);
        return payload;
    }

    // Resends reliable packets and sends ack events until stop.
    public async Task RunReliabilityAsync(CancellationToken stop)
    {
        if (!useReliable) return;
        using var timer = new PeriodicTimer(ReliabilityTick);
        try
        {
            while (await timer.WaitForNextTickAsync(stop)) PollReliable();
        }
        catch (OperationCanceledException)
        {
            Log.Debug("reliability poller stopped");
        }
    }

    public void PollReliable()
    {
        foreach (var (_, candidate) in byId)
        {
            if (candidate.Reliability is not null) ServiceSafely(candidate, candidate.Reliability);
        }
    }

    private Reliability? NewReliability(IConn from) => useReliable && from.IsLossy ? new Reliability(ReliabilityClock) : null;

    // Reads the ack fields of a packet and tells if the session saw its seq before.
    // A duplicate counts as nothing: no packets_in, no error.
    private bool IsDuplicate(IConn from, Packet packet)
    {
        if (!useReliable || packet.Type == MessageType.Join) return false;
        if (!byId.TryGetValue(packet.Session, out var found) || found.Reliability is null) return false;
        return found.Conn.Remote == from.Remote && !found.Reliability.OnReceive(packet);
    }

    // Reads an ack event of a UDP session. The game never sees it.
    // The payload is the kind byte alone, or the kind byte and the seq that the sender can release.
    private bool HandleAckEvent(PlayerSession found, Packet packet)
    {
        var payload = packet.Payload.Span;
        bool isAck = packet.Type == MessageType.Event && payload.Length > 0 && payload[0] == (byte)EventKind.Ack;
        if (found.Reliability is null || !isAck) return false;
        int seqBytes = payload.Length - 1;
        if (seqBytes == AckEventSeqBytes) found.Reliability.Release(BinaryPrimitives.ReadUInt32LittleEndian(payload[1..]));
        else if (seqBytes != 0) Reject(ReasonAckPayload, found.Conn, "session", found.Id, "bytes", payload.Length);
        return true;
    }

    private void ServiceSafely(PlayerSession target, Reliability reliability)
    {
        try
        {
            Service(target, reliability);
        }
        catch (Exception error)
        {
            Log.Error("reliability poll failed", "session", target.Id, "error", error.ToString());
        }
    }

    private void Service(PlayerSession target, Reliability reliability)
    {
        var result = reliability.Poll();
        if (result.IsExpired)
        {
            Log.Warn("session ended: reliable packet not acknowledged", "session", target.Id, "remote", target.Conn.Remote.ToString());
            Remove(target);
            return;
        }
        foreach (var resend in result.Resends ?? []) Write(target, resend);
        foreach (uint seq in result.ExplicitAcks ?? []) Send(target, EventPacket(ExplicitAckPayload(seq)), 0);
        if (result.SendAck) Send(target, EventPacket(AckEventPayload), 0);
    }

    private static Packet EventPacket(byte[] payload) => new() { Type = MessageType.Event, Payload = payload };
}
