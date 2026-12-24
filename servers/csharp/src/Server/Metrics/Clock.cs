using System.Diagnostics;

namespace MpBench.Metrics;

// A monotonic clock. A packet gets a stamp when it arrives. The server measures its processing time from that stamp.
public static class Clock
{
    public static long Now() => Stopwatch.GetTimestamp();

    public static long MicrosSince(long stamp) => Stopwatch.GetElapsedTime(stamp).Ticks / TimeSpan.TicksPerMicrosecond;
}
