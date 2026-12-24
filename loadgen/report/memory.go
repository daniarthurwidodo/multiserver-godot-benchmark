package report

import (
	"slices"

	"mpbench/protocol/metrics"
)

// idleMemory returns the median server mem_bytes of the server lines that end before the first
// load generator line starts and that have 0 clients. It returns false when there is no such line.
func idleMemory(load, server []metrics.Line) (uint64, bool) {
	if len(load) == 0 {
		return 0, false
	}
	runStartMs := load[0].TsMs - load[0].IntervalMs
	var samples []uint64
	for _, line := range server {
		if line.TsMs <= runStartMs && line.Clients == 0 {
			samples = append(samples, line.MemBytes)
		}
	}
	if len(samples) == 0 {
		return 0, false
	}
	slices.Sort(samples)
	middle := len(samples) / 2
	if len(samples)%2 == 0 {
		return (samples[middle-1] + samples[middle]) / 2, true
	}
	return samples[middle], true
}

// setMemPerClient sets (peak - idle) / clients. It stays unset without idle memory, server data or clients.
// A peak below the idle value counts as 0.
func (summary *StepSummary) setMemPerClient(idleBytes uint64, hasIdle bool) {
	if !hasIdle || !summary.HasServer || summary.Clients < 1 {
		return
	}
	summary.HasMemPerClient = true
	if summary.Server.MemPeakBytes > idleBytes {
		summary.MemPerClientBytes = (summary.Server.MemPeakBytes - idleBytes) / uint64(summary.Clients)
	}
}
