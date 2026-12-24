// Package report turns metrics lines into step summaries, a Markdown report and SQLite rows.
package report

import (
	"fmt"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	loadgenCPULimitPercent = 70.0
	percent                = 100.0
	msPerSecond            = 1000.0
	usecPerSecond          = 1_000_000.0
	quantileP50            = 0.50
	quantileP95            = 0.95
	quantileP99            = 0.99
	warmupToleranceMs      = 100
)

type StepSummary struct {
	Step       int64
	Clients    int64
	Seconds    float64
	RTTP50Us   uint32
	RTTP95Us   uint32
	RTTP99Us   uint32
	RTTMaxUs   uint32
	RTTCount   uint64
	PacketsOut uint64
	PacketsIn  uint64
	// FanoutIn counts room messages from other players. They are not in PacketsIn.
	FanoutIn     uint64
	FanoutPerSec float64
	LossRate     float64
	// ErrorRate is (lost packets + errors) / packets out.
	ErrorRate float64
	// DisconnectRate is disconnects / the most clients of the step.
	DisconnectRate float64
	Errors         uint64
	Disconnect     uint64
	Throughput     float64
	LoadgenCPU     float64
	HasServer      bool
	Server         ServerSummary
	// MemPerClientBytes is (server peak memory - idle memory) / clients. See perClientMemory.
	MemPerClientBytes uint64
	HasMemPerClient   bool
	Passed            bool
	Invalid           bool
	Reasons           []string
}

type ServerSummary struct {
	CPUPercent   float64
	MemPeakBytes uint64
	MemSource    string
	GCPauseMaxUs uint64
	ProcP99Us    uint32
	Errors       uint64
	PacketsIn    uint64
	ErrorRate    float64
}

type StepInput struct {
	Load     []metrics.Line
	Server   []metrics.Line
	Limits   scenario.Limits
	CPUCount int
}

// SummarizeStep judges one step. Load holds the load generator lines of the step
// after warm-up. Server holds the server lines of the whole run (it may be empty).
func SummarizeStep(input StepInput) StepSummary {
	summary := StepSummary{}
	if len(input.Load) == 0 {
		summary.Reasons = []string{"no data after warm-up"}
		return summary
	}
	var rtt metrics.Summary
	var cpuUsec uint64
	for _, line := range input.Load {
		summary.Seconds += float64(line.IntervalMs) / msPerSecond
		summary.PacketsOut += line.PacketsOut
		summary.PacketsIn += line.PacketsIn
		summary.FanoutIn += line.FanoutIn
		summary.Errors += line.Errors
		summary.Disconnect += line.Disconnects
		cpuUsec += line.CPUUsec
		summary.Clients = max(summary.Clients, line.Clients)
		if line.RTTUs != nil {
			rtt.Merge(*line.RTTUs)
		}
	}
	summary.Step = input.Load[0].Step
	summary.RTTCount = rtt.Total()
	summary.RTTP50Us, summary.RTTP95Us = rtt.Quantile(quantileP50), rtt.Quantile(quantileP95)
	summary.RTTP99Us, summary.RTTMaxUs = rtt.Quantile(quantileP99), rtt.Max
	summary.Throughput = float64(summary.PacketsIn) / summary.Seconds
	summary.FanoutPerSec = float64(summary.FanoutIn) / summary.Seconds
	summary.LoadgenCPU = float64(cpuUsec) / (summary.Seconds * usecPerSecond * float64(input.CPUCount)) * percent
	summary.fillRates()
	summary.attachServer(input)
	summary.judge(input.Limits)
	return summary
}

func (summary *StepSummary) fillRates() {
	summary.DisconnectRate = float64(summary.Disconnect) / float64(max(summary.Clients, 1))
	if summary.PacketsOut == 0 {
		return
	}
	lost := uint64(0)
	if summary.PacketsOut > summary.PacketsIn {
		lost = summary.PacketsOut - summary.PacketsIn
	}
	sent := float64(summary.PacketsOut)
	summary.LossRate = float64(lost) / sent
	summary.ErrorRate = float64(lost+summary.Errors) / sent
}

func (summary *StepSummary) attachServer(input StepInput) {
	first, last := input.Load[0], input.Load[len(input.Load)-1]
	windowStart, windowEnd := first.TsMs-first.IntervalMs, last.TsMs
	var proc metrics.Summary
	var cpuUsec uint64
	var serverMs int64
	for _, line := range input.Server {
		if line.TsMs <= windowStart || line.TsMs > windowEnd {
			continue
		}
		summary.HasServer = true
		server := &summary.Server
		cpuUsec += line.CPUUsec
		serverMs += line.IntervalMs
		server.PacketsIn += line.PacketsIn
		server.Errors += line.Errors
		server.GCPauseMaxUs = max(server.GCPauseMaxUs, line.GCPauseMaxUs)
		server.MemPeakBytes = max(server.MemPeakBytes, line.MemBytes)
		server.MemSource = line.MemSource
		if line.ProcUs != nil {
			proc.Merge(*line.ProcUs)
		}
	}
	if !summary.HasServer {
		return
	}
	summary.Server.ProcP99Us = proc.Quantile(quantileP99)
	if serverMs > 0 {
		summary.Server.CPUPercent = float64(cpuUsec) / (float64(serverMs) / msPerSecond * usecPerSecond) * percent
	}
	if summary.Server.PacketsIn > 0 {
		summary.Server.ErrorRate = float64(summary.Server.Errors) / float64(summary.Server.PacketsIn)
	}
}

func (summary *StepSummary) judge(limits scenario.Limits) {
	if summary.RTTCount == 0 {
		summary.Reasons = append(summary.Reasons, "no replies received")
	}
	if summary.RTTP99Us > limits.RTTP99Us {
		summary.Reasons = append(summary.Reasons, fmt.Sprintf("p99 RTT %d us above %d us", summary.RTTP99Us, limits.RTTP99Us))
	}
	if summary.ErrorRate > limits.ErrorRate {
		summary.Reasons = append(summary.Reasons, fmt.Sprintf("loss and errors %.4f above %.4f", summary.ErrorRate, limits.ErrorRate))
	}
	if summary.DisconnectRate > limits.ErrorRate {
		summary.Reasons = append(summary.Reasons, fmt.Sprintf("disconnects %.4f of clients above %.4f", summary.DisconnectRate, limits.ErrorRate))
	}
	if summary.HasServer && summary.Server.ErrorRate > limits.ErrorRate {
		summary.Reasons = append(summary.Reasons, fmt.Sprintf("server errors %.4f above %.4f", summary.Server.ErrorRate, limits.ErrorRate))
	}
	if summary.LoadgenCPU > loadgenCPULimitPercent {
		summary.Invalid = true
		summary.Reasons = append(summary.Reasons, fmt.Sprintf("load generator CPU %.0f%% above %.0f%%", summary.LoadgenCPU, loadgenCPULimitPercent))
	}
	summary.Passed = len(summary.Reasons) == 0
}

// RunData holds the metrics lines of a whole run. Server may be empty.
type RunData struct {
	Load     []metrics.Line
	Server   []metrics.Line
	CPUCount int
}

// JudgeStep picks the lines of one step and judges them. The ramp and the report both
// call it, so a step gets the same verdict while it runs and in the report.
func JudgeStep(config scenario.Config, data RunData, step int64) StepSummary {
	cutoff := WarmupCutoffMs(data.Load, config.Load.WarmupSeconds)
	summary := SummarizeStep(StepInput{
		Load: StepLines(data.Load, step, cutoff), Server: data.Server, Limits: config.Limits, CPUCount: data.CPUCount,
	})
	summary.Step = step
	return summary
}

// StepLines returns the lines of one step whose whole interval is after cutoffMs.
// The tolerance keeps a line that starts a few ms before the cutoff: the interval
// start and the cutoff come from different clock reads.
func StepLines(lines []metrics.Line, step int64, cutoffMs int64) []metrics.Line {
	var selected []metrics.Line
	for _, line := range lines {
		if line.Step == step && line.TsMs-line.IntervalMs+warmupToleranceMs >= cutoffMs {
			selected = append(selected, line)
		}
	}
	return selected
}

// WarmupCutoffMs returns the time before which the runner ignores data.
func WarmupCutoffMs(lines []metrics.Line, warmupSeconds int) int64 {
	if len(lines) == 0 {
		return 0
	}
	runStart := lines[0].TsMs - lines[0].IntervalMs
	return runStart + int64(warmupSeconds)*int64(msPerSecond)
}
