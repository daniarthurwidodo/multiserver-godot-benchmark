package report

import (
	"path/filepath"
	"sort"

	"mpbench/protocol/metrics"
)

const processFileGlob = FileServer + ".*"

// readProcessFiles reads the metrics file of a server with one process, or the files of a server
// with several processes (server.jsonl.0, server.jsonl.1 ...), and merges them into one series.
func readProcessFiles(dir string) ([]metrics.Line, error) {
	paths, err := filepath.Glob(filepath.Join(dir, processFileGlob))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return metrics.ReadLines(filepath.Join(dir, FileServer))
	}
	perProcess := make([][]metrics.Line, 0, len(paths))
	for _, path := range paths {
		lines, err := metrics.ReadLines(path)
		if err != nil {
			return nil, err
		}
		perProcess = append(perProcess, lines)
	}
	return mergeProcessLines(perProcess), nil
}

// mergeProcessLines joins the k-th line of every process. All processes start within one interval,
// so the k-th lines cover the same second. It stops at the shortest file.
func mergeProcessLines(perProcess [][]metrics.Line) []metrics.Line {
	shortest := len(perProcess[0])
	for _, lines := range perProcess {
		shortest = min(shortest, len(lines))
	}
	merged := make([]metrics.Line, 0, shortest)
	for index := range shortest {
		line := perProcess[0][index]
		for _, lines := range perProcess[1:] {
			addProcessLine(&line, lines[index])
		}
		merged = append(merged, line)
	}
	return merged
}

// addProcessLine adds the line of another process. Processes of one container read the same
// cgroup, so the cgroup CPU and memory are the same in each line: they are not added.
func addProcessLine(total *metrics.Line, other metrics.Line) {
	total.Clients += other.Clients
	total.PacketsIn += other.PacketsIn
	total.PacketsOut += other.PacketsOut
	total.BytesIn += other.BytesIn
	total.BytesOut += other.BytesOut
	total.FanoutIn += other.FanoutIn
	total.Desyncs += other.Desyncs
	total.Errors += other.Errors
	total.Disconnects += other.Disconnects
	total.HeapBytes += other.HeapBytes
	total.GCCount += other.GCCount
	total.GCPauseTotalUs += other.GCPauseTotalUs
	total.GCPauseMaxUs = max(total.GCPauseMaxUs, other.GCPauseMaxUs)
	total.IntervalMs = max(total.IntervalMs, other.IntervalMs)
	if other.MemSource == metrics.MemSourceCgroup {
		total.CPUUsec = max(total.CPUUsec, other.CPUUsec)
		total.MemBytes = max(total.MemBytes, other.MemBytes)
	} else {
		total.CPUUsec += other.CPUUsec
		total.MemBytes += other.MemBytes
	}
	total.ProcUs = mergeSummary(total.ProcUs, other.ProcUs)
	total.TickUs = mergeSummary(total.TickUs, other.TickUs)
}

func mergeSummary(total, other *metrics.Summary) *metrics.Summary {
	if other == nil {
		return total
	}
	if total == nil {
		copied := *other
		return &copied
	}
	total.Merge(*other)
	return total
}
