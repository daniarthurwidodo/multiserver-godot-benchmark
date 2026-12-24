using System.Diagnostics;
using MpBench.Protocol;

namespace MpBench.Session;

// What one poll of a session found: packets to resend, seqs for explicit acks, an ack event that is due, or a dead session.
public readonly record struct PollResult(List<Packet>? Resends, List<uint>? ExplicitAcks, bool SendAck, bool IsExpired);

// The state of one UDP session: sequence numbers, acks and resends. See protocol/SPEC.md "Reliability".
// The clock returns Stopwatch ticks. A test can replace it.
public sealed class Reliability
{
    public const int ReceiveWindowSize = 64;
    public const int AckBitsCount = 32;
    private static readonly long RetransmitTicks = MillisToTicks(Constants.RetransmitMs);
    private static readonly long AckDelayTicks = MillisToTicks(Constants.AckDelayMs);

    private sealed class PendingPacket(Packet packet, long sentAt)
    {
        public Packet Packet { get; set; } = packet;
        public long LastSentAt { get; set; } = sentAt;
        public int Resends { get; set; }
    }

    private readonly object gate = new();
    private readonly Func<long> clock;
    private readonly List<PendingPacket> pending = [];
    private uint nextSeq;
    private uint highest;
    private ulong window;
    private bool isAckPending;
    private long lastSentAt;
    private List<uint>? explicitAcks;

    public Reliability(Func<long> clock)
    {
        this.clock = clock;
        lastSentAt = clock();
    }

    public static long MillisToTicks(int millis) => millis * Stopwatch.Frequency / 1000;

    // Gives the packet its seq and ack fields. It keeps a reliable packet for resend.
    public Packet Stamp(Packet packet)
    {
        lock (gate)
        {
            long now = clock();
            nextSeq = unchecked(nextSeq + 1);
            var stamped = FillAck(packet with { Seq = nextSeq });
            MarkSent(now);
            if ((stamped.Flags & Constants.FlagReliable) != 0) pending.Add(new PendingPacket(stamped, now));
            return stamped;
        }
    }

    // Reads the ack fields and records the seq. Returns false for a duplicate.
    public bool OnReceive(Packet packet)
    {
        lock (gate)
        {
            Acknowledge(packet.Ack, packet.AckBits);
            bool isReliable = (packet.Flags & Constants.FlagReliable) != 0;
            if (isReliable) isAckPending = true;
            bool isNew = Record(packet.Seq);
            if (isReliable && unchecked((int)(highest - packet.Seq)) > AckBitsCount) (explicitAcks ??= []).Add(packet.Seq);
            return isNew;
        }
    }

    // Removes one packet from the resend queue. An explicit ack event calls it.
    public void Release(uint seq)
    {
        lock (gate)
        {
            pending.RemoveAll(entry => entry.Packet.Seq == seq);
        }
    }

    // Returns the packets to resend and tells if an ack event is due or the session is dead.
    public PollResult Poll()
    {
        lock (gate)
        {
            long now = clock();
            var resends = CollectResends(now, out bool isExpired);
            if (isExpired) return new PollResult(null, null, false, true);
            var acks = explicitAcks;
            explicitAcks = null;
            if (resends is not null) MarkSent(now);
            bool isAckDue = isAckPending && now - lastSentAt >= AckDelayTicks;
            return new PollResult(resends, acks, isAckDue, false);
        }
    }

    private List<Packet>? CollectResends(long now, out bool isExpired)
    {
        isExpired = false;
        List<Packet>? resends = null;
        foreach (var entry in pending)
        {
            if (now - entry.LastSentAt < RetransmitTicks) continue;
            if (entry.Resends >= Constants.RetransmitAttempts)
            {
                isExpired = true;
                return null;
            }
            entry.Resends++;
            entry.LastSentAt = now;
            entry.Packet = FillAck(entry.Packet);
            (resends ??= []).Add(entry.Packet);
        }
        return resends;
    }

    private void MarkSent(long now)
    {
        lastSentAt = now;
        isAckPending = false;
    }

    private Packet FillAck(Packet packet) => packet with { Ack = highest, AckBits = (uint)(window >> 1) };

    private void Acknowledge(uint ack, uint ackBits)
    {
        int kept = 0;
        for (int index = 0; index < pending.Count; index++)
        {
            if (!Covers(ack, ackBits, pending[index].Packet.Seq)) pending[kept++] = pending[index];
        }
        pending.RemoveRange(kept, pending.Count - kept);
    }

    // True when seq is the ack itself or one of the 32 packets before it that ackBits marks.
    private static bool Covers(uint ack, uint ackBits, uint seq)
    {
        uint behind = unchecked(ack - seq);
        if (behind == 0) return true;
        return behind <= AckBitsCount && ((ackBits >> (int)(behind - 1)) & 1) == 1;
    }

    // Returns false when seq was seen before or is older than the receive window.
    private bool Record(uint seq)
    {
        if (seq == 0) return true;
        if (highest == 0)
        {
            highest = seq;
            window = 1;
            return true;
        }
        int ahead = unchecked((int)(seq - highest));
        if (ahead > 0)
        {
            Advance(seq, (uint)ahead);
            return true;
        }
        uint age = unchecked(highest - seq);
        if (age >= ReceiveWindowSize || (window & (1UL << (int)age)) != 0) return false;
        window |= 1UL << (int)age;
        return true;
    }

    private void Advance(uint seq, uint shift)
    {
        highest = seq;
        window = shift >= ReceiveWindowSize ? 1 : (window << (int)shift) | 1;
    }
}
