using MpBench.Metrics;
using MpBench.Transport;

namespace MpBench.Session;

internal sealed class PlayerSession
{
    private int outSeq;
    private long lastSeen;

    public PlayerSession(uint id, IConn conn)
    {
        Id = id;
        Conn = conn;
        Touch();
    }

    public uint Id { get; }

    public IConn Conn { get; }

    public uint NextSeq() => unchecked((uint)Interlocked.Increment(ref outSeq));

    public void Touch() => Volatile.Write(ref lastSeen, Clock.Now());

    public bool IsIdleSince(long cutoff) => Volatile.Read(ref lastSeen) < cutoff;
}
