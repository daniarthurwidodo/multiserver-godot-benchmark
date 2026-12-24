using System.Buffers;
using System.Text.Json;

namespace MpBench.Metrics;

// Appends one JSON line for each MetricsLine. The field names follow protocol/SPEC.md section 4.
public sealed class MetricsLineWriter : IDisposable
{
    private readonly object gate = new();
    private readonly FileStream file;
    private readonly ArrayBufferWriter<byte> buffer = new();

    public MetricsLineWriter(string path)
    {
        file = new FileStream(path, FileMode.Append, FileAccess.Write, FileShare.ReadWrite);
    }

    public void Write(MetricsLine line)
    {
        lock (gate)
        {
            buffer.Clear();
            using (var json = new Utf8JsonWriter(buffer))
            {
                WriteObject(json, line);
            }
            buffer.GetSpan(1)[0] = (byte)'\n';
            buffer.Advance(1);
            file.Write(buffer.WrittenSpan);
            file.Flush();
        }
    }

    public void Dispose()
    {
        lock (gate)
        {
            file.Dispose();
        }
    }

    private static void WriteObject(Utf8JsonWriter json, MetricsLine line)
    {
        json.WriteStartObject();
        json.WriteNumber("ts_ms", line.TsMs);
        json.WriteNumber("interval_ms", line.IntervalMs);
        json.WriteString("source", line.Source);
        json.WriteString("lang", line.Lang);
        json.WriteString("scenario", line.Scenario);
        json.WriteNumber("clients", line.Clients);
        WriteCounters(json, line);
        WriteProcess(json, line.Process);
        WriteHistogram(json, "proc_us", line.ProcUs);
        WriteHistogram(json, "tick_us", line.TickUs);
        json.WriteEndObject();
    }

    private static void WriteCounters(Utf8JsonWriter json, MetricsLine line)
    {
        json.WriteNumber("packets_in", line.PacketsIn);
        json.WriteNumber("packets_out", line.PacketsOut);
        json.WriteNumber("bytes_in", line.BytesIn);
        json.WriteNumber("bytes_out", line.BytesOut);
        json.WriteNumber("fanout_in", line.FanoutIn);
        json.WriteNumber("desyncs", line.Desyncs);
        json.WriteNumber("errors", line.Errors);
        json.WriteNumber("disconnects", line.Disconnects);
    }

    private static void WriteProcess(Utf8JsonWriter json, ProcessSample sample)
    {
        json.WriteNumber("cpu_usec", sample.CpuUsec);
        json.WriteNumber("mem_bytes", sample.MemBytes);
        json.WriteString("mem_source", sample.MemSource);
        json.WriteNumber("heap_bytes", sample.HeapBytes);
        json.WriteNumber("gc_count", sample.GcCount);
        json.WriteNumber("gc_pause_max_us", sample.GcPauseMaxUs);
        json.WriteNumber("gc_pause_total_us", sample.GcPauseTotalUs);
    }

    private static void WriteHistogram(Utf8JsonWriter json, string name, HistogramSnapshot? snapshot)
    {
        if (snapshot is null) return;
        json.WriteStartObject(name);
        json.WriteNumber("max", snapshot.Max);
        json.WriteStartArray("b");
        foreach (var (index, count) in snapshot.Buckets)
        {
            json.WriteStartArray();
            json.WriteNumberValue(index);
            json.WriteNumberValue(count);
            json.WriteEndArray();
        }
        json.WriteEndArray();
        json.WriteEndObject();
    }
}
