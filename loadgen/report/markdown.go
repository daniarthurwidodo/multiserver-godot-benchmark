package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	bytesPerMiB = 1 << 20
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
	fmt.Fprintf(&text, "- Limits: p99 RTT below %.0f ms; lost packets and errors below %.2f%% of sent packets; disconnects below %.2f%% of clients\n\n",
		float64(config.Limits.RTTP99Us)/usPerMs, config.Limits.ErrorRate*percent, config.Limits.ErrorRate*percent)
	text.WriteString(capacityText(run))
	text.WriteString(stepTable(run))
	text.WriteString("\nRTT and Srv proc p99 in ms. Throughput is replies per second. CPU is the share of the whole machine for the load generator and of one CPU for the server. ")
	text.WriteString("Loss % is lost packets (sent minus replies) of sent packets. A step fails when (lost packets + errors) / sent packets, or disconnects / clients, is above the error rate limit. ")
	text.WriteString("Warm-up data is not in the table.\n")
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
	text.WriteString("| Step | Clients | p50 | p95 | p99 | Max | Replies/s | Loss % | Errors | Disc. | LG CPU % | Srv CPU % | Srv proc p99 | Srv mem MiB | GC max us | Result |\n")
	text.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, step := range run.Steps {
		fmt.Fprintf(&text, "| %d | %d | %.2f | %.2f | %.2f | %.2f | %.0f | %.3f | %d | %d | %.0f | %s | %s | %s | %s | %s |\n",
			step.Step, step.Clients, microsToMillis(step.RTTP50Us), microsToMillis(step.RTTP95Us), microsToMillis(step.RTTP99Us), microsToMillis(step.RTTMaxUs),
			step.Throughput, step.LossRate*percent, step.Errors, step.Disconnect, step.LoadgenCPU,
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.0f", s.CPUPercent) }),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.2f", microsToMillis(s.ProcP99Us)) }),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%.1f", float64(s.MemPeakBytes)/bytesPerMiB) }),
			serverCell(step, func(s ServerSummary) string { return fmt.Sprintf("%d", s.GCPauseMaxUs) }),
			resultCell(step))
	}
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
