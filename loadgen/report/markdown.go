package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	bytesPerMiB = 1 << 20
	bytesPerKiB = 1 << 10
	usPerMs     = 1000.0
)

// WriteMarkdown writes report.md in the run folder and returns its text.
func WriteMarkdown(run *Run) (string, error) {
	var text strings.Builder
	config, env := run.Config, run.Env
	fmt.Fprintf(&text, "# %s %s over %s\n\n", config.Lang, config.Scenario, config.Transport)
	fmt.Fprintf(&text, "- Run: `%s`\n- Started: %s\n- Host: %s/%s, %d CPUs, %s\n- Commit: `%s`%s\n- Server command: `%s`\n",
		env.RunID, env.StartedAt, env.OS, env.Arch, env.CPUCount, env.GoVersion, env.Commit,
		dirtyMark(env.Dirty), strings.Join(env.ServerCommand, " "))
	fmt.Fprintf(&text, "- Limits: p99 RTT below %.0f ms; lost packets and errors below %.2f%% of sent packets; disconnects below %.2f%% of clients\n",
		float64(config.Limits.RTTP99Us)/usPerMs, config.Limits.ErrorRate*percent, config.Limits.ErrorRate*percent)
	text.WriteString(memoryText(run))
	text.WriteString(capacityText(run))
	text.WriteString(stepTable(run))
	text.WriteString(fanoutTable(run))
	text.WriteString(fightingTable(run))
	text.WriteString("\nRTT and Srv proc p99 in ms. Throughput is replies per second. CPU is the share of the whole machine for the load generator and of one CPU for the server. ")
	text.WriteString("Loss % is lost packets (sent minus replies) of sent packets. A step fails when (lost packets + errors) / sent packets, or disconnects / clients, is above the error rate limit. ")
	text.WriteString("Srv mem/client is (step peak memory - idle memory) / clients. Warm-up data is not in the table.\n")
	err := os.WriteFile(filepath.Join(run.Dir, FileReport), []byte(text.String()), fileMode)
	return text.String(), err
}

func dirtyMark(dirty bool) string {
	if dirty {
		return " (uncommitted changes)"
	}
	return ""
}

func capacityText(run *Run) string {
	var text strings.Builder
	switch {
	case !run.Valid:
		text.WriteString("**INVALID RUN.** The load generator used too much CPU. Do not use this result.\n\n")
	case run.LimitFound:
		fmt.Fprintf(&text, "**Capacity: %d clients** (last step inside all limits).\n\n", run.CapacityClients)
	default:
		fmt.Fprintf(&text, "**No limit found.** All steps passed up to %d clients. Raise `max_clients`.\n\n", run.CapacityClients)
	}
	return text.String()
}

func stepTable(run *Run) string {
	var text strings.Builder
	text.WriteString("| Step | Clients | p50 | p95 | p99 | Max | Replies/s | Loss % | Errors | Disc. | LG CPU % | Srv CPU % | Srv proc p99 | Srv mem MiB | Srv mem/client KiB | GC max us | Result |\n")
	text.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, step := range run.Steps {
		fmt.Fprintf(&text, "| %d | %d | %.2f | %.2f | %.2f | %.2f | %.0f | %.3f | %d | %d | %.0f | %s | %s | %s | %s | %s | %s |\n",
			step.Step, step.Clients, microsToMillis(step.RTTP50Us), microsToMillis(step.RTTP95Us), microsToMillis(step.RTTP99Us), microsToMillis(step.RTTMaxUs),
			step.Throughput, step.LossRate*percent, step.Errors, step.Disconnect, step.LoadgenCPU,
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.0f", s.CPUPercent) }),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.2f", microsToMillis(s.ProcP99Us)) }),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.1f", float64(s.MemPeakBytes)/bytesPerMiB) }),
			memPerClientCell(step),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%d", s.GCPauseMaxUs) }),
			resultCell(step))
	}
	return text.String()
}

func memPerClientCell(step StepSummary) string {
	if !step.HasMemPerClient {
		return "n/a"
	}
	return fmt.Sprintf("%.1f", float64(step.MemPerClientBytes)/bytesPerKiB)
}

// memoryText shows the idle and peak server memory (AC15). It says why idle memory is missing.
func memoryText(run *Run) string {
	if len(run.ServerLines) == 0 {
		return "- Server memory: n/a (no server metrics)\n\n"
	}
	peak := uint64(0)
	for _, line := range run.ServerLines {
		peak = max(peak, line.MemBytes)
	}
	peakMiB := float64(peak) / bytesPerMiB
	if !run.HasIdleMem {
		return fmt.Sprintf("- Server memory: idle n/a (no server line with 0 clients before the first step); peak %.1f MiB\n\n", peakMiB)
	}
	return fmt.Sprintf("- Server memory: idle %.1f MiB (median before the first client); peak %.1f MiB\n\n",
		float64(run.IdleMemBytes)/bytesPerMiB, peakMiB)
}

// fanoutTable shows fan-out in/s for each step. It is empty when the run has no fan-out.
func fanoutTable(run *Run) string {
	var rows strings.Builder
	hasFanout := false
	for _, step := range run.Steps {
		hasFanout = hasFanout || step.FanoutIn > 0
		fmt.Fprintf(&rows, "| %d | %d | %.0f |\n", step.Step, step.Clients, step.FanoutPerSec)
	}
	if !hasFanout {
		return ""
	}
	return "\n| Step | Clients | Fan-out in/s |\n| --- | --- | --- |\n" + rows.String() +
		"\nFan-out in/s is room messages or relayed fighting inputs from other players per second. They are not in Replies/s or Loss %.\n"
}

// fightingTable shows the fighting metrics. In a fighting run, p50 to Max in the main table are the
// client-to-client delay (c2c), and Loss % is 0 because inputs get no reply. Relay is the server relay time.
func fightingTable(run *Run) string {
	if run.Config.Scenario != fightingScenario {
		return ""
	}
	var text strings.Builder
	text.WriteString("\n| Step | Clients | Desyncs | c2c p50 | c2c p99 | Relay p50 | Relay p99 |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, step := range run.Steps {
		fmt.Fprintf(&text, "| %d | %d | %d | %.2f | %.2f | %.2f | %.2f |\n", step.Step, step.Clients, step.Desyncs,
			microsToMillis(step.C2CP50Us()), microsToMillis(step.C2CP99Us()),
			microsToMillis(step.RelayProcP50Us), microsToMillis(step.RelayProcP99Us))
	}
	text.WriteString("\nFighting: c2c is the client-to-client delay of relayed inputs in ms (it is the RTT of the limits and of the main table). ")
	text.WriteString("Relay is the server relay time in ms. A desync fails the step.\n")
	return text.String()
}

func microsToMillis(us uint32) float64 { return float64(us) / usPerMs }

func serverCell(step StepSummary, format func(ServerSummary) string) string {
	if !step.HasServer {
		return "-"
	}
	return format(step.Server)
}

func resultCell(step StepSummary) string {
	if step.Passed {
		return "pass"
	}
	return "FAIL: " + strings.Join(step.Reasons, "; ")
}
