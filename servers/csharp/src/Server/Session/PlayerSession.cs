using MpBench.Metrics;
using MpBench.Transport;

namespace MpBench.Session;

internal sealed class PlayerSession
{
    private int outSeq;
    private long lastSeen;

    public PlayerSession(uint id, IConn conn, Reliability? reliability)
    {
        Id = id;
        Conn = conn;
        Reliability = reliability;
        Touch();
    }

    public uint Id { get; }

    public IConn Conn { get; }

    // Null when the scenario or the transport needs no reliability layer.
    public Reliability? Reliability { get; }

    public uint NextSeq() => unchecked((uint)Interlocked.Increment(ref outSeq));

    public void Touch() => Volatile.Write(ref lastSeen, Clock.Now());

    public bool IsIdleSince(long cutoff) => Volatile.Read(ref lastSeen) < cutoff;
}
