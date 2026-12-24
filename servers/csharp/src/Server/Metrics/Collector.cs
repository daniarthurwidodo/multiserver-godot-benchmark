using MpBench.Logging;

namespace MpBench.Metrics;

public sealed record CollectorLabels(string Source, string Lang, string Scenario);

// Gathers counters and histograms. Every method is safe for concurrent use. Only one thread calls Flush.
public sealed class Collector
{
    public const string SourceServer = "server";
    private static readonly TimeSpan FlushInterval = TimeSpan.FromSeconds(1);

    private readonly CollectorLabels labels;
    private readonly ProcessSampler sampler;
    private readonly Histogram proc = new();
    private readonly Histogram tick = new();
    private long clients;
    private long packetsIn;
    private long packetsOut;
    private long bytesIn;
    private long bytesOut;
    private long fanoutIn;
    private long desyncs;
    private long errors;
    private long disconnects;
    private DateTime lastFlush = DateTime.UtcNow;

    public Collector(CollectorLabels labels, ProcessSampler sampler)
    {
        this.labels = labels;
        this.sampler = sampler;
    }

    public void AddClients(long delta) => Interlocked.Add(ref clients, delta);
    public void AddDesync() => Interlocked.Increment(ref desyncs);
    public void AddError() => Interlocked.Increment(ref errors);
    public void AddDisconnect() => Interlocked.Increment(ref disconnects);
    public void AddFanoutIn() => Interlocked.Increment(ref fanoutIn);
    public void RecordProc(long micros) => proc.Record(micros);
    public void RecordTick(long micros) => tick.Record(micros);

    public void AddPacketIn(int byteCount)
    {
        Interlocked.Increment(ref packetsIn);
        Interlocked.Add(ref bytesIn, byteCount);
    }

    public void AddPacketOut(int byteCount)
    {
        Interlocked.Increment(ref packetsOut);
        Interlocked.Add(ref bytesOut, byteCount);
    }

    // Returns the values since the previous Flush and resets them.
    public MetricsLine Flush()
    {
        var now = DateTime.UtcNow;
        var line = new MetricsLine
        {
            TsMs = new DateTimeOffset(now).ToUnixTimeMilliseconds(),
            IntervalMs = (long)(now - lastFlush).TotalMilliseconds,
            Source = labels.Source,
            Lang = labels.Lang,
            Scenario = labels.Scenario,
            Clients = Interlocked.Read(ref clients),
            PacketsIn = Take(ref packetsIn),
            PacketsOut = Take(ref packetsOut),
            BytesIn = Take(ref bytesIn),
            BytesOut = Take(ref bytesOut),
            FanoutIn = Take(ref fanoutIn),
            Desyncs = Take(ref desyncs),
            Errors = Take(ref errors),
            Disconnects = Take(ref disconnects),
            Process = sampler.Sample(),
            ProcUs = proc.Drain(),
            TickUs = tick.Drain(),
        };
        lastFlush = now;
        return line;
    }

    // Writes a line every second until stop, then one last line.
    public async Task RunAsync(MetricsLineWriter writer, CancellationToken stop)
    {
        using var timer = new PeriodicTimer(FlushInterval);
        bool isStopped = false;
        while (!isStopped)
        {
            isStopped = !await WaitForTickAsync(timer, stop);
            WriteLine(writer, Flush());
        }
    }

    private static async Task<bool> WaitForTickAsync(PeriodicTimer timer, CancellationToken stop)
    {
        try
        {
            return await timer.WaitForNextTickAsync(stop);
        }
        catch (OperationCanceledException)
        {
            return false;
        }
    }

    private static void WriteLine(MetricsLineWriter writer, MetricsLine line)
    {
        try
        {
            writer.Write(line);
        }
        catch (IOException error)
        {
            Log.Error("write metrics line failed", "error", error.Message);
        }
    }

    private static ulong Take(ref long counter) => (ulong)Interlocked.Exchange(ref counter, 0);
}
