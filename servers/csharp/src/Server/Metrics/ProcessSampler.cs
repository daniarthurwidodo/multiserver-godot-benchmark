using System.Runtime;

namespace MpBench.Metrics;

public sealed record ProcessSample
{
    public ulong CpuUsec { get; init; }
    public ulong MemBytes { get; init; }
    public string MemSource { get; init; } = ProcessSampler.MemSourceProcess;
    public ulong HeapBytes { get; init; }
    public ulong GcCount { get; init; }
    public ulong GcPauseMaxUs { get; init; }
    public ulong GcPauseTotalUs { get; init; }
}

// Reads CPU, memory and GC values. A call to Sample returns the CPU and GC change since the previous call.
public sealed class ProcessSampler
{
    public const string MemSourceCgroup = "cgroup";
    public const string MemSourceProcess = "process";
    private const string CgroupCpuStatPath = "/sys/fs/cgroup/cpu.stat";
    private const string CgroupMemoryPath = "/sys/fs/cgroup/memory.current";
    private const string CgroupCpuKey = "usage_usec";
    private static readonly GCKind[] PauseKinds = [GCKind.Ephemeral, GCKind.FullBlocking, GCKind.Background];

    private readonly string cpuStatPath;
    private readonly string memoryPath;
    private readonly Dictionary<GCKind, long> lastGcIndex = [];
    private ulong lastCpuUsec;
    private int lastGcCount;
    private TimeSpan lastPauseTotal;

    public ProcessSampler() : this(CgroupCpuStatPath, CgroupMemoryPath) { }

    public ProcessSampler(string cpuStatPath, string memoryPath)
    {
        this.cpuStatPath = cpuStatPath;
        this.memoryPath = memoryPath;
        Sample();
    }

    public ProcessSample Sample()
    {
        ulong totalCpu = ReadCpuUsec();
        int gcCount = GC.CollectionCount(0);
        var pauseTotal = GC.GetTotalPauseDuration();
        var (memBytes, memSource) = ReadMemory();
        var sample = new ProcessSample
        {
            CpuUsec = totalCpu >= lastCpuUsec ? totalCpu - lastCpuUsec : 0,
            MemBytes = memBytes,
            MemSource = memSource,
            HeapBytes = (ulong)GC.GetTotalMemory(false),
            GcCount = (ulong)(gcCount - lastGcCount),
            GcPauseMaxUs = MaxNewPauseUs(),
            GcPauseTotalUs = (ulong)((pauseTotal - lastPauseTotal).Ticks / TimeSpan.TicksPerMicrosecond),
        };
        lastCpuUsec = totalCpu;
        lastGcCount = gcCount;
        lastPauseTotal = pauseTotal;
        return sample;
    }

    // The runtime keeps only the latest GC of each kind. When several GCs of one kind run in an interval, the sample sees the last one.
    private ulong MaxNewPauseUs()
    {
        ulong maxPauseUs = 0;
        foreach (var kind in PauseKinds)
        {
            var info = GC.GetGCMemoryInfo(kind);
            if (info.Index <= lastGcIndex.GetValueOrDefault(kind)) continue;
            lastGcIndex[kind] = info.Index;
            double pauseUs = 0;
            foreach (var pause in info.PauseDurations) pauseUs += pause.TotalMicroseconds;
            maxPauseUs = Math.Max(maxPauseUs, (ulong)pauseUs);
        }
        return maxPauseUs;
    }

    private ulong ReadCpuUsec()
    {
        if (TryReadCgroupCpuUsec(out ulong usec)) return usec;
        return (ulong)Environment.CpuUsage.TotalTime.TotalMicroseconds;
    }

    private bool TryReadCgroupCpuUsec(out ulong usec)
    {
        usec = 0;
        if (!File.Exists(cpuStatPath)) return false;
        foreach (string line in File.ReadLines(cpuStatPath))
        {
            var parts = line.Split(' ');
            if (parts.Length == 2 && parts[0] == CgroupCpuKey) return ulong.TryParse(parts[1], out usec);
        }
        return false;
    }

    private (ulong Bytes, string Source) ReadMemory()
    {
        if (File.Exists(memoryPath) && ulong.TryParse(File.ReadAllText(memoryPath).Trim(), out ulong bytes))
        {
            return (bytes, MemSourceCgroup);
        }
        return ((ulong)Environment.WorkingSet, MemSourceProcess);
    }
}
