using System.Text.Json;
using MpBench.Metrics;

namespace MpBench.Tests;

public class MetricsLineWriterTests
{
    private static readonly string[] RequiredFields =
    [
        "ts_ms", "interval_ms", "source", "lang", "scenario", "clients", "packets_in", "packets_out", "bytes_in", "bytes_out",
        "fanout_in", "desyncs", "errors", "disconnects", "cpu_usec", "mem_bytes", "mem_source", "heap_bytes", "gc_count",
        "gc_pause_max_us", "gc_pause_total_us",
    ];

    [Fact]
    public void WritesOneJsonLineWithTheSpecFields()
    {
        string path = Path.GetTempFileName();
        var collector = new Collector(new CollectorLabels("server", "csharp", "echo"), new ProcessSampler());
        collector.AddClients(2);
        collector.AddPacketIn(40);
        collector.AddPacketOut(31);
        collector.AddError();
        collector.AddDesync();
        collector.RecordProc(37);
        using (var writer = new MetricsLineWriter(path))
        {
            writer.Write(collector.Flush());
            writer.Write(collector.Flush());
        }
        string[] lines = File.ReadAllLines(path);
        File.Delete(path);
        Assert.Equal(2, lines.Length);
        using var first = JsonDocument.Parse(lines[0]);
        foreach (string field in RequiredFields) Assert.True(first.RootElement.TryGetProperty(field, out _), field);
        Assert.Equal("server", first.RootElement.GetProperty("source").GetString());
        Assert.Equal(2, first.RootElement.GetProperty("clients").GetInt64());
        Assert.Equal(40, first.RootElement.GetProperty("bytes_in").GetInt64());
        Assert.Equal(1, first.RootElement.GetProperty("errors").GetInt64());
        Assert.Equal(1, first.RootElement.GetProperty("desyncs").GetInt64());
        Assert.Equal(37, first.RootElement.GetProperty("proc_us").GetProperty("max").GetInt64());
        Assert.Equal(37, first.RootElement.GetProperty("proc_us").GetProperty("b")[0][0].GetInt32());
        using var second = JsonDocument.Parse(lines[1]);
        Assert.Equal(0, second.RootElement.GetProperty("packets_in").GetInt64());
        Assert.Equal(2, second.RootElement.GetProperty("clients").GetInt64());
        Assert.False(second.RootElement.TryGetProperty("proc_us", out _));
    }

    [Fact]
    public void SamplerReadsCgroupFilesWhenTheyExist()
    {
        string directory = Directory.CreateTempSubdirectory().FullName;
        string cpuStat = Path.Combine(directory, "cpu.stat");
        string memory = Path.Combine(directory, "memory.current");
        File.WriteAllText(cpuStat, "usage_usec 5000\nuser_usec 3000\n");
        File.WriteAllText(memory, "123456\n");
        var sampler = new ProcessSampler(cpuStat, memory);
        File.WriteAllText(cpuStat, "usage_usec 7500\nuser_usec 3000\n");
        var sample = sampler.Sample();
        Assert.Equal(2500UL, sample.CpuUsec);
        Assert.Equal(123456UL, sample.MemBytes);
        Assert.Equal("cgroup", sample.MemSource);
        Assert.Equal("process", new ProcessSampler(Path.Combine(directory, "none"), Path.Combine(directory, "none")).Sample().MemSource);
    }
}
