namespace MpBench.Metrics;

// One line of the metrics file. See protocol/SPEC.md section 4.
public sealed record MetricsLine
{
    public long TsMs { get; init; }
    public long IntervalMs { get; init; }
    public string Source { get; init; } = string.Empty;
    public string Lang { get; init; } = string.Empty;
    public string Scenario { get; init; } = string.Empty;
    public long Clients { get; init; }
    public ulong PacketsIn { get; init; }
    public ulong PacketsOut { get; init; }
    public ulong BytesIn { get; init; }
    public ulong BytesOut { get; init; }
    public ulong FanoutIn { get; init; }
    public ulong Desyncs { get; init; }
    public ulong Errors { get; init; }
    public ulong Disconnects { get; init; }
    public ProcessSample Process { get; init; } = new();
    public HistogramSnapshot? ProcUs { get; init; }
    public HistogramSnapshot? TickUs { get; init; }
}
