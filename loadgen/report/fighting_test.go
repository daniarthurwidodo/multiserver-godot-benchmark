package report

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	fightTestDesyncs  = 2
	fightTestProcUs   = 800
	fightTestC2CUs    = 3000
	fightTestProcMax  = 500
	fightTestSamples  = 10
	fightTestOtherIn  = 7
	fightTestRelayIn  = 6000
	fightTestOutLimit = 6000
)

func histogramOf(valueUs int64) *metrics.Summary { return rttOf(valueUs) }

// fightingLines returns healthy fighting lines: c2c in rtt_us, relay time in proc_us, no reply to inputs.
func fightingLines() []metrics.Line {
	lines := goodLoadLines()
	for index := range lines {
		lines[index].PacketsOut = fightTestOutLimit
		lines[index].PacketsIn = fightTestOtherIn
		lines[index].FanoutIn = fightTestRelayIn
		lines[index].RTTUs = histogramOf(fightTestC2CUs)
		lines[index].ProcUs = histogramOf(fightTestProcUs)
	}
	return lines
}

func summarizeFighting(lines []metrics.Line, limits scenario.Limits) StepSummary {
	return SummarizeStep(StepInput{Scenario: "fighting", Load: lines, Limits: limits, CPUCount: testCPUCount})
}

func fightingLimits() scenario.Limits {
	return scenario.Limits{RTTP99Us: testLimitRTTP99Us, ErrorRate: testLimitErrorRate}
}

func TestFightingStepHasNoLossAndShowsC2CAndRelayTimes(t *testing.T) {
	summary := summarizeFighting(fightingLines(), fightingLimits())

	if !summary.Passed || summary.LossRate != 0 {
		t.Fatalf("a fighting step with no inputs answered must pass with loss 0: %+v", summary)
	}
	if summary.C2CP99Us() == 0 || summary.C2CP99Us() != summary.RTTP99Us || summary.RelayProcP99Us == 0 || summary.RelayProcP50Us == 0 {
		t.Fatalf("c2c p99 %d, relay p50 %d p99 %d", summary.C2CP99Us(), summary.RelayProcP50Us, summary.RelayProcP99Us)
	}
	if echo := SummarizeStep(StepInput{Load: goodLoadLines(), Limits: testLimits, CPUCount: testCPUCount}); echo.C2CP99Us() != 0 {
		t.Fatal("c2c fields must be 0 outside the fighting scenario")
	}
}

func TestFightingStepFailsOnDesync(t *testing.T) {
	lines := fightingLines()
	lines[1].Desyncs = fightTestDesyncs

	summary := summarizeFighting(lines, fightingLimits())

	if summary.Passed || summary.Desyncs != fightTestDesyncs || !strings.Contains(strings.Join(summary.Reasons, ";"), "desync") {
		t.Fatalf("want a failed step with reason desync, got %+v", summary)
	}
}

func TestFightingStepFailsWhenRelayP99IsAboveLimit(t *testing.T) {
	limits := fightingLimits()
	limits.ProcP99Us = fightTestProcMax

	summary := summarizeFighting(fightingLines(), limits)

	if summary.Passed || !strings.Contains(strings.Join(summary.Reasons, ";"), "relay p99") {
		t.Fatalf("want a failed step with reason relay p99, got %+v", summary)
	}
	limits.ProcP99Us = 0
	if !summarizeFighting(fightingLines(), limits).Passed {
		t.Fatal("proc_p99_us 0 means no limit")
	}
}

func TestFightingStepFailsWhenServerCountsDesync(t *testing.T) {
	load := fightingLines()
	server := []metrics.Line{{TsMs: load[1].TsMs, IntervalMs: testIntervalMs, Desyncs: 1}}

	summary := SummarizeStep(StepInput{Scenario: "fighting", Load: load, Server: server, Limits: fightingLimits(), CPUCount: testCPUCount})

	if summary.Passed || summary.Server.Desyncs != 1 {
		t.Fatalf("want a failed step with one server desync, got %+v", summary)
	}
}

func TestMergeProcessLinesSumsDesyncs(t *testing.T) {
	first := []metrics.Line{{Desyncs: 1, Clients: 1}}
	second := []metrics.Line{{Desyncs: 2, Clients: 1}}

	merged := mergeProcessLines([][]metrics.Line{first, second})

	if merged[0].Desyncs != 3 {
		t.Fatalf("desyncs %d, want 3", merged[0].Desyncs)
	}
}

func fightingRun(t *testing.T) *Run {
	t.Helper()
	run := loadRun(t, []bool{true})
	run.Config.Scenario = "fighting"
	run.Steps[0] = summarizeFighting(fightingLines(), fightingLimits())
	run.Steps[0].Desyncs = fightTestDesyncs
	return run
}

func TestMarkdownShowsFightingTableOnlyForFighting(t *testing.T) {
	text, err := WriteMarkdown(fightingRun(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Desyncs", "c2c p99", "Relay p99", "client-to-client"} {
		if !strings.Contains(text, want) {
			t.Errorf("report.md must contain %q, got:\n%s", want, text)
		}
	}

	other, err := WriteMarkdown(loadRun(t, []bool{true}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(other, "c2c p99") {
		t.Errorf("an echo report must have no fighting table, got:\n%s", other)
	}
}

func TestMigrateVersionTwoDatabaseAddsFightingColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v2.db")
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	for _, step := range migrations[:2] {
		for _, statement := range step {
			if _, err := database.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := database.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}

	if err := migrate(database); err != nil {
		t.Fatal(err)
	}

	if got := readUserVersion(t, database); got != len(migrations) {
		t.Fatalf("user_version %d, want %d", got, len(migrations))
	}
	if _, err := database.Exec("SELECT desyncs, c2c_p50_us, c2c_p99_us, proc_p50_us, proc_p99_us FROM steps"); err != nil {
		t.Fatalf("the fighting columns must exist: %v", err)
	}
}

func TestDownStepOfVersionThreeRemovesFightingColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "down.db")
	database, err := openPrepared(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, column := range []string{"proc_p99_us", "proc_p50_us", "c2c_p99_us", "c2c_p50_us", "desyncs"} {
		if _, err := database.Exec("ALTER TABLE steps DROP COLUMN " + column); err != nil {
			t.Fatalf("the down step must work for %s: %v", column, err)
		}
	}
}

func TestSaveSQLiteAndExportKeepFightingFields(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fight.db")

	if err := SaveSQLite(dbPath, fightingRun(t)); err != nil {
		t.Fatal(err)
	}
	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	step := file.Runs[0].Steps[0]
	if step.Desyncs != fightTestDesyncs || step.C2CP99Us == 0 || step.C2CP50Us == 0 || step.ProcP99Us == 0 || step.ProcP50Us == 0 {
		t.Fatalf("unexpected fighting step export %+v", step)
	}
}
