package report

import (
	"slices"
	"strings"
	"testing"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	testIntervalMs      = 1000
	testFirstTsMs       = 3000
	testLineCount       = 3
	testPacketsPerLine  = 100
	testFastRTTUs       = 1000
	testSlowRTTUs       = 500_000
	testRTTSamples      = 50
	testLimitRTTP99Us   = 100_000
	testLimitErrorRate  = 0.001
	testCPUCount        = 1
	testBusyCPUUsec     = 800_000
	testServerCPUUsec   = 250_000
	testPercentTolerant = 0.001
)

var testLimits = scenario.Limits{RTTP99Us: testLimitRTTP99Us, ErrorRate: testLimitErrorRate}

func rttOf(valueUs int64) *metrics.Summary {
	var histogram metrics.Histogram
	for range testRTTSamples {
		histogram.Record(valueUs)
	}
	summary := histogram.Drain()
	return &summary
}

// goodLoadLines returns testLineCount healthy lines at 3 s, 4 s and 5 s.
func goodLoadLines() []metrics.Line {
	lines := make([]metrics.Line, testLineCount)
	for index := range lines {
		lines[index] = metrics.Line{
			TsMs: int64(testFirstTsMs + index*testIntervalMs), IntervalMs: testIntervalMs, Step: 1, Clients: 10,
			PacketsOut: testPacketsPerLine, PacketsIn: testPacketsPerLine, RTTUs: rttOf(testFastRTTUs),
		}
	}
	return lines
}

func summarize(load, server []metrics.Line) StepSummary {
	return SummarizeStep(StepInput{Load: load, Server: server, Limits: testLimits, CPUCount: testCPUCount})
}

func hasReason(summary StepSummary, fragment string) bool {
	return slices.ContainsFunc(summary.Reasons, func(reason string) bool { return strings.Contains(reason, fragment) })
}

func TestSummarizeStepPassesHealthyStep(t *testing.T) {
	summary := summarize(goodLoadLines(), nil)

	if !summary.Passed || summary.Invalid || len(summary.Reasons) != 0 {
		t.Fatalf("want pass, got passed=%v invalid=%v reasons=%v", summary.Passed, summary.Invalid, summary.Reasons)
	}
	if summary.PacketsOut != testLineCount*testPacketsPerLine || summary.PacketsIn != summary.PacketsOut {
		t.Fatalf("packets out %d in %d", summary.PacketsOut, summary.PacketsIn)
	}
	if summary.Seconds != testLineCount || summary.Clients != 10 || summary.Step != 1 {
		t.Fatalf("seconds %v clients %d step %d", summary.Seconds, summary.Clients, summary.Step)
	}
	if summary.HasServer {
		t.Fatal("no server lines were given")
	}
}

func TestSummarizeStepFailsOnLimits(t *testing.T) {
	slowRTT := goodLoadLines()
	for index := range slowRTT {
		slowRTT[index].RTTUs = rttOf(testSlowRTTUs)
	}
	lossy := goodLoadLines()
	for index := range lossy {
		lossy[index].PacketsIn = testPacketsPerLine / 2
	}
	noReplies := goodLoadLines()
	for index := range noReplies {
		noReplies[index].RTTUs = nil
	}
	cases := []struct {
		name     string
		lines    []metrics.Line
		fragment string
	}{
		{"p99 RTT above limit", slowRTT, "p99 RTT"},
		{"loss above error rate", lossy, "loss and errors"},
		{"no replies", noReplies, "no replies"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := summarize(tc.lines, nil)
			if summary.Passed || summary.Invalid {
				t.Fatalf("want failed and valid, got passed=%v invalid=%v", summary.Passed, summary.Invalid)
			}
			if !hasReason(summary, tc.fragment) {
				t.Fatalf("reasons %v lack %q", summary.Reasons, tc.fragment)
			}
		})
	}
}

func TestSummarizeStepCountsLossFromMissingReplies(t *testing.T) {
	lines := goodLoadLines()
	for index := range lines {
		lines[index].PacketsIn = testPacketsPerLine / 2
	}

	summary := summarize(lines, nil)

	if diff := summary.LossRate - 0.5; diff > testPercentTolerant || diff < -testPercentTolerant {
		t.Fatalf("loss rate %v, want 0.5", summary.LossRate)
	}
}

func TestSummarizeStepWithoutLinesReportsNoData(t *testing.T) {
	summary := summarize(nil, nil)

	if summary.Passed || !slices.Equal(summary.Reasons, []string{"no data after warm-up"}) {
		t.Fatalf("passed=%v reasons=%v", summary.Passed, summary.Reasons)
	}
}

func TestSummarizeStepMarksBusyLoadgenInvalid(t *testing.T) {
	lines := goodLoadLines()
	for index := range lines {
		lines[index].CPUUsec = testBusyCPUUsec
	}

	summary := summarize(lines, nil)

	if !summary.Invalid || summary.Passed {
		t.Fatalf("invalid=%v passed=%v cpu=%.1f", summary.Invalid, summary.Passed, summary.LoadgenCPU)
	}
	if !hasReason(summary, "load generator CPU") {
		t.Fatalf("reasons %v", summary.Reasons)
	}
}

func TestSummarizeStepAttachesOnlyServerLinesInsideStepWindow(t *testing.T) {
	const (
		insideMemLow   = 100
		insideMemPeak  = 300
		insideGCPause  = 7
		outsideMem     = 999_999
		outsideGCPause = 9999
		wantServerCPU  = 25.0
	)
	// The step window is (2000, 5000] ms: first line ts minus its interval, up to the last line ts.
	serverLine := func(tsMs int64, memBytes, gcPauseMaxUs uint64) metrics.Line {
		return metrics.Line{TsMs: tsMs, IntervalMs: testIntervalMs, CPUUsec: testServerCPUUsec,
			MemBytes: memBytes, MemSource: "cgroup", GCPauseMaxUs: gcPauseMaxUs}
	}
	server := []metrics.Line{
		serverLine(2000, outsideMem, outsideGCPause),
		serverLine(3000, insideMemLow, insideGCPause-2),
		serverLine(4000, insideMemPeak, insideGCPause),
		serverLine(5000, insideMemLow, insideGCPause-2),
		serverLine(5001, outsideMem, outsideGCPause),
	}

	summary := summarize(goodLoadLines(), server)

	if !summary.HasServer {
		t.Fatal("server lines in the window were not attached")
	}
	if summary.Server.MemPeakBytes != insideMemPeak || summary.Server.GCPauseMaxUs != insideGCPause {
		t.Fatalf("mem peak %d gc max %d", summary.Server.MemPeakBytes, summary.Server.GCPauseMaxUs)
	}
	if diff := summary.Server.CPUPercent - wantServerCPU; diff > testPercentTolerant || diff < -testPercentTolerant {
		t.Fatalf("server CPU %.3f, want %.1f", summary.Server.CPUPercent, wantServerCPU)
	}
}

func TestSummarizeStepIgnoresServerLinesOutsideWindow(t *testing.T) {
	server := []metrics.Line{{TsMs: 1000, IntervalMs: testIntervalMs}, {TsMs: 9000, IntervalMs: testIntervalMs}}

	summary := summarize(goodLoadLines(), server)

	if summary.HasServer {
		t.Fatal("lines outside the window must not count")
	}
}

func TestStepLinesDropsOtherStepsAndLinesStartingBeforeCutoff(t *testing.T) {
	const cutoffMs = 2000
	lines := []metrics.Line{
		{Step: 1, TsMs: 2500, IntervalMs: testIntervalMs},
		{Step: 1, TsMs: 3000, IntervalMs: testIntervalMs},
		{Step: 1, TsMs: 4000, IntervalMs: testIntervalMs},
		{Step: 2, TsMs: 4000, IntervalMs: testIntervalMs},
	}

	selected := StepLines(lines, 1, cutoffMs)

	if len(selected) != 2 || selected[0].TsMs != 3000 || selected[1].TsMs != 4000 {
		t.Fatalf("selected %+v, want the lines at 3000 and 4000", selected)
	}
}

func TestStepLinesSelectionIgnoresOneMillisecondJitter(t *testing.T) {
	// The run starts at 2000 ms and the warm-up is 2 s, so the cutoff is 4000 ms.
	// The line at 5000 ms is the first one whose whole interval is after the cutoff.
	cases := []struct {
		name  string
		jitMs int64
	}{{"on time", 0}, {"1 ms late", 1}, {"1 ms early", -1}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := make([]metrics.Line, 0, testLineCount+2)
			for index := range testLineCount + 2 {
				lines = append(lines, metrics.Line{
					Step: 1, TsMs: testFirstTsMs + int64(index)*testIntervalMs + tc.jitMs, IntervalMs: testIntervalMs,
				})
			}
			cutoff := WarmupCutoffMs(lines, 2)

			selected := StepLines(lines, 1, cutoff)

			if len(selected) != 3 || selected[0].TsMs != 5000+tc.jitMs {
				t.Fatalf("cutoff %d selected %+v, want the last 3 lines", cutoff, selected)
			}
		})
	}
}

func TestJudgeStepUsesWarmupAndServerLines(t *testing.T) {
	config := scenario.Config{Load: scenario.Load{WarmupSeconds: 1}, Limits: testLimits}
	lossyWarmup := goodLoadLines()
	lossyWarmup[0].PacketsIn = 0
	data := RunData{Load: lossyWarmup, CPUCount: testCPUCount}

	summary := JudgeStep(config, data, 1)

	if !summary.Passed || summary.Seconds != testLineCount-1 || summary.Step != 1 {
		t.Fatalf("passed=%v seconds=%v step=%d reasons=%v", summary.Passed, summary.Seconds, summary.Step, summary.Reasons)
	}
}

func TestSummarizeStepFailsOnDisconnectRate(t *testing.T) {
	lines := goodLoadLines()
	lines[0].Disconnects = 1

	summary := summarize(lines, nil)

	if summary.Passed || !hasReason(summary, "disconnects") {
		t.Fatalf("passed=%v reasons=%v", summary.Passed, summary.Reasons)
	}
	if want := 1.0 / 10; summary.DisconnectRate != want {
		t.Fatalf("disconnect rate %v, want %v", summary.DisconnectRate, want)
	}
	if summary.ErrorRate != 0 {
		t.Fatalf("a disconnect must not change the error rate, got %v", summary.ErrorRate)
	}
}

func TestSummarizeStepCountsErrorsInErrorRate(t *testing.T) {
	lines := goodLoadLines()
	lines[0].Errors = testPacketsPerLine

	summary := summarize(lines, nil)

	if summary.Passed || !hasReason(summary, "loss and errors") || hasReason(summary, "disconnects") {
		t.Fatalf("passed=%v reasons=%v", summary.Passed, summary.Reasons)
	}
}

func TestSummarizeStepServerCPUUsesServerInterval(t *testing.T) {
	const wantServerCPU = 50.0
	server := []metrics.Line{
		{TsMs: 4000, IntervalMs: testIntervalMs / 2, CPUUsec: testServerCPUUsec},
		{TsMs: 5000, IntervalMs: testIntervalMs / 2, CPUUsec: testServerCPUUsec},
	}

	summary := summarize(goodLoadLines(), server)

	if diff := summary.Server.CPUPercent - wantServerCPU; diff > testPercentTolerant || diff < -testPercentTolerant {
		t.Fatalf("server CPU %.3f, want %.1f", summary.Server.CPUPercent, wantServerCPU)
	}
}

func TestWarmupCutoffMs(t *testing.T) {
	const warmupSeconds = 2
	lines := []metrics.Line{{TsMs: 5000, IntervalMs: testIntervalMs}}
	cases := []struct {
		name   string
		lines  []metrics.Line
		warmup int
		want   int64
	}{
		{"no lines", nil, warmupSeconds, 0},
		{"zero warm-up starts at run start", lines, 0, 4000},
		{"warm-up added to run start", lines, warmupSeconds, 6000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := WarmupCutoffMs(tc.lines, tc.warmup); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
