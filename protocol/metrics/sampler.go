package metrics

import (
	"bufio"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

const (
	cgroupCPUStatPath      = "/sys/fs/cgroup/cpu.stat"
	cgroupMemoryPath       = "/sys/fs/cgroup/memory.current"
	cgroupCPUKey           = "usage_usec"
	MemSourceCgroup        = "cgroup"
	MemSourceRuntime       = "process"
	nanosPerMicro          = 1000
	microsPerSecond        = 1_000_000
	gcPauseRingSize        = 256
	gcPauseRingLatestShift = 255
)

// ProcessSample holds CPU and GC values for one interval and memory gauges.
type ProcessSample struct {
	CPUUsec        uint64
	MemBytes       uint64
	MemSource      string
	HeapBytes      uint64
	GCCount        uint64
	GCPauseMaxUs   uint64
	GCPauseTotalUs uint64
}

// Sampler remembers the previous cumulative values to return interval values.
type Sampler struct {
	// useCgroup is true for servers. They run in their own container, so the cgroup shows only them.
	// On a Linux host the cgroup root shows the whole machine, so the load generator uses its own usage.
	useCgroup      bool
	lastCPUUsec    uint64
	lastGCCount    uint32
	lastPauseTotal uint64
}

func (sampler *Sampler) Sample() ProcessSample {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	sample := ProcessSample{
		HeapBytes: memStats.HeapAlloc,
		GCCount:   uint64(memStats.NumGC - sampler.lastGCCount),
	}
	if totalCPU, err := sampler.readCPUUsec(); err == nil {
		sample.CPUUsec = deltaOrZero(totalCPU, sampler.lastCPUUsec)
		sampler.lastCPUUsec = totalCPU
	} else {
		slog.Warn("read CPU time failed", "error", err)
	}
	sample.MemBytes, sample.MemSource = sampler.readMemory(memStats)
	sample.GCPauseTotalUs = deltaOrZero(memStats.PauseTotalNs, sampler.lastPauseTotal) / nanosPerMicro
	sample.GCPauseMaxUs = maxNewPauseUs(memStats, sampler.lastGCCount)
	sampler.lastGCCount = memStats.NumGC
	sampler.lastPauseTotal = memStats.PauseTotalNs
	return sample
}

func maxNewPauseUs(memStats runtime.MemStats, lastGCCount uint32) uint64 {
	var maxPauseNs uint64
	newCycles := min(memStats.NumGC-lastGCCount, gcPauseRingSize)
	for offset := range newCycles {
		cycle := memStats.NumGC - offset
		maxPauseNs = max(maxPauseNs, memStats.PauseNs[(cycle+gcPauseRingLatestShift)%gcPauseRingSize])
	}
	return maxPauseNs / nanosPerMicro
}

// deltaOrZero returns current - previous, or 0 if a counter went backwards.
func deltaOrZero(current, previous uint64) uint64 {
	if current < previous {
		return 0
	}
	return current - previous
}

func (sampler *Sampler) readCPUUsec() (uint64, error) {
	if sampler.useCgroup {
		if usec, found := readCgroupCPUUsec(); found {
			return usec, nil
		}
	}
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, err
	}
	return timevalMicros(usage.Utime) + timevalMicros(usage.Stime), nil
}

func timevalMicros(value syscall.Timeval) uint64 {
	return uint64(value.Sec)*microsPerSecond + uint64(value.Usec)
}

func readCgroupCPUUsec() (uint64, bool) {
	file, err := os.Open(cgroupCPUStatPath)
	if err != nil {
		return 0, false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		key, value, found := strings.Cut(scanner.Text(), " ")
		if !found || key != cgroupCPUKey {
			continue
		}
		usec, err := strconv.ParseUint(value, 10, 64)
		return usec, err == nil
	}
	return 0, false
}

func (sampler *Sampler) readMemory(memStats runtime.MemStats) (uint64, string) {
	if !sampler.useCgroup {
		return memStats.Sys, MemSourceRuntime
	}
	raw, err := os.ReadFile(cgroupMemoryPath)
	if err == nil {
		if bytes, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); err == nil {
			return bytes, MemSourceCgroup
		}
	}
	return memStats.Sys, MemSourceRuntime
}
