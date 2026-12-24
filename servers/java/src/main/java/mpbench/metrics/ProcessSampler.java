package mpbench.metrics;

import java.io.IOException;
import java.lang.management.ManagementFactory;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.OptionalLong;
import mpbench.applog.Log;

/**
 * Reads CPU, memory and GC values. Inside a container it reads the cgroup files (SPEC section 6).
 * Outside a container it reads the values of the process.
 */
final class ProcessSampler {
    /** CPU and GC are values of one interval. Memory and heap are gauges. */
    record Sample(long cpuUsec, long memBytes, String memSource, long heapBytes, GcStats.Pauses gc) {
    }

    static final String MEM_SOURCE_CGROUP = "cgroup";
    static final String MEM_SOURCE_PROCESS = "process";

    private static final Path CGROUP_CPU_STAT = Path.of("/sys/fs/cgroup/cpu.stat");
    private static final Path CGROUP_MEMORY = Path.of("/sys/fs/cgroup/memory.current");
    private static final String CGROUP_CPU_KEY = "usage_usec";
    private static final long NANOS_PER_MICRO = 1000;

    private final GcStats gcStats = new GcStats();
    private long lastCpuUsec;

    ProcessSampler() {
        lastCpuUsec = readTotalCpuUsec();
    }

    Sample sample() {
        long totalCpuUsec = readTotalCpuUsec();
        long cpuUsec = Math.max(totalCpuUsec - lastCpuUsec, 0);
        lastCpuUsec = totalCpuUsec;
        Runtime runtime = Runtime.getRuntime();
        OptionalLong cgroupMemory = readLong(CGROUP_MEMORY);
        long memBytes = cgroupMemory.orElse(runtime.totalMemory());
        String memSource = cgroupMemory.isPresent() ? MEM_SOURCE_CGROUP : MEM_SOURCE_PROCESS;
        long heapBytes = runtime.totalMemory() - runtime.freeMemory();
        return new Sample(cpuUsec, memBytes, memSource, heapBytes, gcStats.drain());
    }

    private static long readTotalCpuUsec() {
        OptionalLong cgroupCpu = readCgroupCpuUsec();
        if (cgroupCpu.isPresent()) {
            return cgroupCpu.getAsLong();
        }
        var bean = (com.sun.management.OperatingSystemMXBean) ManagementFactory.getOperatingSystemMXBean();
        return Math.max(bean.getProcessCpuTime(), 0) / NANOS_PER_MICRO;
    }

    private static OptionalLong readCgroupCpuUsec() {
        List<String> lines;
        try {
            lines = Files.readAllLines(CGROUP_CPU_STAT);
        } catch (IOException error) {
            return OptionalLong.empty();
        }
        for (String line : lines) {
            String[] parts = line.split(" ");
            if (parts.length == 2 && parts[0].equals(CGROUP_CPU_KEY)) {
                return parseLong(parts[1]);
            }
        }
        return OptionalLong.empty();
    }

    private static OptionalLong readLong(Path path) {
        try {
            return parseLong(Files.readString(path).trim());
        } catch (IOException error) {
            return OptionalLong.empty();
        }
    }

    private static OptionalLong parseLong(String text) {
        try {
            return OptionalLong.of(Long.parseLong(text));
        } catch (NumberFormatException error) {
            Log.warn("read cgroup value failed", "value", text);
            return OptionalLong.empty();
        }
    }
}
