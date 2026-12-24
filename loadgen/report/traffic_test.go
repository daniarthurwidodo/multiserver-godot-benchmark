package report

import (
	"math"
	"path/filepath"
	"testing"

	"mpbench/protocol/metrics"
)

const (
	trafficBytesOut   = 600_000
	trafficBytesIn    = 120_000
	trafficClients    = 10
	trafficTolerance  = 1e-9
	trafficServerRows = 3
)

func trafficServerLines(clients int64) []metrics.Line {
	lines := make([]metrics.Line, trafficServerRows)
	for index := range lines {
		lines[index] = metrics.Line{
			Source: metrics.SourceServer, TsMs: int64(testFirstTsMs + index*testIntervalMs), IntervalMs: testIntervalMs,
			Clients: clients, BytesOut: trafficBytesOut, BytesIn: trafficBytesIn,
		}
	}
	return lines
}

func TestStepBytesPerClientPerSecondFromServerLines(t *testing.T) {
	summary := SummarizeStep(StepInput{Load: goodLoadLines(), Server: trafficServerLines(trafficClients), Limits: testLimits, CPUCount: testCPUCount})

	wantOut := float64(trafficBytesOut) / float64(summary.Clients) // one second for each line, three lines, three seconds
	wantIn := float64(trafficBytesIn) / float64(summary.Clients)
	if summary.ServerPacketsOutPerClientPerSec != 0 {
		t.Fatalf("lines without packets_out must give 0, got %f", summary.ServerPacketsOutPerClientPerSec)
	}
	if math.Abs(summary.ServerBytesOutPerClientPerSec-wantOut) > trafficTolerance || math.Abs(summary.ServerBytesInPerClientPerSec-wantIn) > trafficTolerance {
		t.Fatalf("out %f in %f, want %f and %f", summary.ServerBytesOutPerClientPerSec, summary.ServerBytesInPerClientPerSec, wantOut, wantIn)
	}
}

func TestStepPacketsOutPerClientPerSecondFromServerLines(t *testing.T) {
	server := trafficServerLines(trafficClients)
	for index := range server {
		server[index].PacketsOut = trafficBytesIn
	}

	summary := SummarizeStep(StepInput{Load: goodLoadLines(), Server: server, Limits: testLimits, CPUCount: testCPUCount})

	if want := float64(trafficBytesIn) / float64(summary.Clients); math.Abs(summary.ServerPacketsOutPerClientPerSec-want) > trafficTolerance {
		t.Fatalf("packets out %f, want %f", summary.ServerPacketsOutPerClientPerSec, want)
	}
}

func TestStepBytesPerClientIsZeroWithoutClientsOrServerLines(t *testing.T) {
	noClients := goodLoadLines()
	for index := range noClients {
		noClients[index].Clients = 0
	}

	withoutClients := SummarizeStep(StepInput{Load: noClients, Server: trafficServerLines(0), Limits: testLimits, CPUCount: testCPUCount})
	withoutServer := SummarizeStep(StepInput{Load: goodLoadLines(), Limits: testLimits, CPUCount: testCPUCount})

	for name, summary := range map[string]StepSummary{"no clients": withoutClients, "no server": withoutServer} {
		if summary.ServerBytesOutPerClientPerSec != 0 || summary.ServerBytesInPerClientPerSec != 0 ||
			math.IsNaN(summary.ServerBytesOutPerClientPerSec) || math.IsInf(summary.ServerBytesOutPerClientPerSec, 0) {
			t.Errorf("%s: want 0, got %f and %f", name, summary.ServerBytesOutPerClientPerSec, summary.ServerBytesInPerClientPerSec)
		}
	}
}

func TestExportHasTrafficFieldsForOldAndNewDatabases(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "traffic.db")
	createOldSchemaDatabase(t, dbPath)
	run := loadRun(t, []bool{true})
	run.Steps[0].ServerBytesOutPerClientPerSec = 1234.5
	run.Steps[0].ServerBytesInPerClientPerSec = 67.25
	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, exported := range file.Runs {
		if exported.RunName != runTestID {
			continue
		}
		found = true
		step := exported.Steps[0]
		if step.ServerBytesOutPerClientPerSec != 1234.5 || step.ServerBytesInPerClientPerSec != 67.25 {
			t.Fatalf("unexpected traffic export %+v", step)
		}
	}
	if !found || readUserVersionOf(t, dbPath) != len(migrations) {
		t.Fatal("the new run must be exported from a migrated old database")
	}
}

func readUserVersionOf(t *testing.T, dbPath string) int {
	t.Helper()
	database, err := openPrepared(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	return readUserVersion(t, database)
}
