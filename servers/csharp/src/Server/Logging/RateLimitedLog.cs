using System.Diagnostics;

namespace MpBench.Logging;

// Lets a hot path log a repeated problem without slowing down or filling the disk.
// It passes five lines each second. The next line that passes tells how many it dropped.
public sealed class RateLimitedLog
{
    public const int MaxLinesPerWindow = 5;
    public const string SuppressedField = "suppressed_since_last_log";
    private static readonly TimeSpan Window = TimeSpan.FromSeconds(1);

    private readonly object gate = new();
    private long windowStart = Stopwatch.GetTimestamp() - Stopwatch.Frequency * 2;
    private int used;
    private int suppressed;

    public void Warn(string message, params object?[] fields)
    {
        if (!TryTake(out int suppressedCount)) return;
        if (suppressedCount > 0) fields = [.. fields, SuppressedField, suppressedCount];
        Log.Warn(message, fields);
    }

    public bool TryTake(out int suppressedCount)
    {
        lock (gate)
        {
            if (Stopwatch.GetElapsedTime(windowStart) >= Window)
            {
                windowStart = Stopwatch.GetTimestamp();
                used = 0;
            }
            suppressedCount = 0;
            if (used >= MaxLinesPerWindow)
            {
                suppressed++;
                return false;
            }
            used++;
            suppressedCount = suppressed;
            suppressed = 0;
            return true;
        }
    }
}
