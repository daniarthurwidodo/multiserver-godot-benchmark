package report

import (
	"testing"

	"mpbench/protocol/metrics"
)

func TestMergeProcessLines(t *testing.T) {
	first := metrics.Line{Clients: 10, PacketsIn: 5, Errors: 1, MemSource: metrics.MemSourceCgroup, MemBytes: 900, CPUUsec: 400}
	second := metrics.Line{Clients: 20, PacketsIn: 7, Errors: 2, MemSource: metrics.MemSourceCgroup, MemBytes: 910, CPUUsec: 410}
	first.ProcUs, second.ProcUs = &metrics.Summary{Max: 5}, &metrics.Summary{Max: 9}
	first.ProcUs.Counts[3], second.ProcUs.Counts[3] = 2, 3

	merged := mergeProcessLines([][]metrics.Line{{first, first}, {second}})

	if len(merged) != 1 {
		t.Fatalf("merged %d lines, want 1 (the shortest file)", len(merged))
	}
	line := merged[0]
	if line.Clients != 30 || line.PacketsIn != 12 || line.Errors != 3 {
		t.Errorf("counters not added: %+v", line)
	}
	if line.MemBytes != 910 || line.CPUUsec != 410 {
		t.Errorf("cgroup values must take the maximum: mem %d cpu %d", line.MemBytes, line.CPUUsec)
	}
	if line.ProcUs.Total() != 5 || line.ProcUs.Max != 9 {
		t.Errorf("histograms not merged: total %d max %d", line.ProcUs.Total(), line.ProcUs.Max)
	}
}

func TestMergeProcessLinesAddsProcessMemory(t *testing.T) {
	first := metrics.Line{MemSource: metrics.MemSourceRuntime, MemBytes: 100, CPUUsec: 10}
	second := metrics.Line{MemSource: metrics.MemSourceRuntime, MemBytes: 200, CPUUsec: 20}

	line := mergeProcessLines([][]metrics.Line{{first}, {second}})[0]

	if line.MemBytes != 300 || line.CPUUsec != 30 {
		t.Errorf("process values must add: mem %d cpu %d", line.MemBytes, line.CPUUsec)
	}
}
