package report

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	runTestID          = "run-test"
	runTestStepSeconds = 3
	runTestWarmupSecs  = 1
	runTestStartTsMs   = 10_000
	runTestClientsStep = 10
)

func runTestConfig() scenario.Config {
	return scenario.Config{
		Scenario: "echo", Transport: scenario.TransportUDP, Lang: "go", Targets: []string{"127.0.0.1:9000"},
		Load:   scenario.Load{StepSeconds: runTestStepSeconds, WarmupSeconds: runTestWarmupSecs},
		Limits: scenario.Limits{RTTP99Us: testLimitRTTP99Us, ErrorRate: testLimitErrorRate},
	}
}

// stepLines returns runTestStepSeconds lines for one step. A failing step loses half of its replies.
func stepLines(step int64, isPassing bool) []metrics.Line {
	lines := make([]metrics.Line, runTestStepSeconds)
	for index := range lines {
		lines[index] = metrics.Line{
			Source: metrics.SourceLoadgen, Step: step, Clients: step * runTestClientsStep,
			TsMs:       runTestStartTsMs + (step-1)*runTestStepSeconds*testIntervalMs + int64(index)*testIntervalMs,
			IntervalMs: testIntervalMs, PacketsOut: testPacketsPerLine, PacketsIn: testPacketsPerLine,
			RTTUs: rttOf(testFastRTTUs),
		}
		if !isPassing {
			lines[index].PacketsIn = testPacketsPerLine / 2
		}
	}
	return lines
}

func writeLines(t *testing.T, path string, lines []metrics.Line) {
	t.Helper()
	writer, err := metrics.NewLineWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		if err := writer.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// writeRunFolder writes a run with one step per entry of stepsPass and returns its folder.
func writeRunFolder(t *testing.T, stepsPass []bool) string {
	t.Helper()
	dir := t.TempDir()
	env := Env{RunID: runTestID, StartedAt: "2026-01-01T00:00:00Z", CPUCount: testCPUCount, ServerCommand: []string{"server"}}
	if err := WriteJSON(filepath.Join(dir, FileConfig), runTestConfig()); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(filepath.Join(dir, FileEnv), env); err != nil {
		t.Fatal(err)
	}
	var loadLines []metrics.Line
	for index, isPassing := range stepsPass {
		loadLines = append(loadLines, stepLines(int64(index+1), isPassing)...)
	}
	serverLines := []metrics.Line{{Source: metrics.SourceServer, TsMs: runTestStartTsMs + testIntervalMs, IntervalMs: testIntervalMs}}
	writeLines(t, filepath.Join(dir, FileLoadgen), loadLines)
	writeLines(t, filepath.Join(dir, FileServer), serverLines)
	return dir
}

func loadRun(t *testing.T, stepsPass []bool) *Run {
	t.Helper()
	run, err := Load(writeRunFolder(t, stepsPass))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestLoadFindsCapacityBeforeFirstFailedStep(t *testing.T) {
	run := loadRun(t, []bool{true, true, false})

	if len(run.Steps) != 3 {
		t.Fatalf("got %d steps, want 3", len(run.Steps))
	}
	if !run.LimitFound || run.CapacityClients != 2*runTestClientsStep {
		t.Fatalf("limit found %v capacity %d, want true and %d", run.LimitFound, run.CapacityClients, 2*runTestClientsStep)
	}
	if !run.Valid {
		t.Fatal("run must be valid")
	}
}

func TestLoadReportsNoLimitWhenEveryStepPasses(t *testing.T) {
	run := loadRun(t, []bool{true, true, true})

	if run.LimitFound || run.CapacityClients != 3*runTestClientsStep {
		t.Fatalf("limit found %v capacity %d", run.LimitFound, run.CapacityClients)
	}
}

func TestLoadFailsWhenLoadgenFileIsMissingOrEmpty(t *testing.T) {
	dir := writeRunFolder(t, []bool{true})
	if err := os.Remove(filepath.Join(dir, FileLoadgen)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("want an error for a missing loadgen.jsonl")
	}
	if err := os.WriteFile(filepath.Join(dir, FileLoadgen), nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("want an error for an empty loadgen.jsonl")
	}
}

func TestLoadNeedsServerFileOnlyWhenScenarioStartsServer(t *testing.T) {
	dir := writeRunFolder(t, []bool{true})
	if err := os.Remove(filepath.Join(dir, FileServer)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err != nil {
		t.Fatalf("an external server needs no server.jsonl: %v", err)
	}

	config := runTestConfig()
	config.Server.Command = []string{"server"}
	if err := WriteJSON(filepath.Join(dir, FileConfig), config); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("want an error when the scenario has a command and server.jsonl is missing")
	}
}

func TestLoadFailsWhenConfigIsMissing(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("want an error for a folder without config.json")
	}
}

func TestWriteMarkdownCreatesReportWithCapacity(t *testing.T) {
	run := loadRun(t, []bool{true, true, false})

	text, err := WriteMarkdown(run)
	if err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(run.Dir, FileReport))
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != text || !strings.Contains(text, "Capacity") || !strings.Contains(text, "Srv proc p99") {
		t.Fatalf("report.md must hold the returned text with a Capacity line, got:\n%s", text)
	}
}

func countRows(t *testing.T, database *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestSaveSQLiteStoresRunStepsAndLines(t *testing.T) {
	run := loadRun(t, []bool{true, true, false})
	dbPath := filepath.Join(t.TempDir(), "report.db")

	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}

	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	wantLines := len(run.LoadLines) + len(run.ServerLines)
	if got := countRows(t, database, "runs"); got != 1 {
		t.Fatalf("runs rows %d, want 1", got)
	}
	if got := countRows(t, database, "steps"); got != len(run.Steps) {
		t.Fatalf("steps rows %d, want %d", got, len(run.Steps))
	}
	if got := countRows(t, database, "metric_lines"); got != wantLines {
		t.Fatalf("metric_lines rows %d, want %d", got, wantLines)
	}
}

func TestSaveSQLiteTwiceKeepsOneRunRow(t *testing.T) {
	run := loadRun(t, []bool{true, false})
	dbPath := filepath.Join(t.TempDir(), "report.db")

	for range 2 {
		if err := SaveSQLite(dbPath, run); err != nil {
			t.Fatal(err)
		}
	}

	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if got := countRows(t, database, "runs"); got != 1 {
		t.Fatalf("runs rows %d, want 1", got)
	}
	if got := countRows(t, database, "steps"); got != len(run.Steps) {
		t.Fatalf("steps rows %d, want %d", got, len(run.Steps))
	}
}
