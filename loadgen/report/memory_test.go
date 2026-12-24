package report

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"mpbench/protocol/metrics"
)

const (
	memTestStartMs   = 10_000
	memTestIdleBytes = 100 << 20
	memTestPeakBytes = memTestIdleBytes + 50*memTestClients*1024
	memTestClients   = 10
	oldSchemaVersion = 0
)

func memTestLoadLines() []metrics.Line {
	return []metrics.Line{{TsMs: memTestStartMs + testIntervalMs, IntervalMs: testIntervalMs, Step: 1, Clients: memTestClients}}
}

func serverLine(tsMs int64, clients int64, memBytes uint64) metrics.Line {
	return metrics.Line{Source: metrics.SourceServer, TsMs: tsMs, IntervalMs: testIntervalMs, Clients: clients, MemBytes: memBytes}
}

func TestIdleMemoryIsMedianOfLinesBeforeFirstClient(t *testing.T) {
	server := []metrics.Line{
		serverLine(memTestStartMs-2*testIntervalMs, 0, memTestIdleBytes-1000),
		serverLine(memTestStartMs-testIntervalMs, 0, memTestIdleBytes+1000),
		serverLine(memTestStartMs-testIntervalMs/2, 0, memTestIdleBytes+9000),
		serverLine(memTestStartMs+testIntervalMs, memTestClients, memTestPeakBytes),
	}

	idle, ok := idleMemory(memTestLoadLines(), server)

	if !ok || idle != memTestIdleBytes+1000 {
		t.Fatalf("idle %d ok %v, want %d and true", idle, ok, memTestIdleBytes+1000)
	}
}

func TestIdleMemoryAveragesTwoMiddleLines(t *testing.T) {
	server := []metrics.Line{
		serverLine(memTestStartMs-2*testIntervalMs, 0, 100),
		serverLine(memTestStartMs-testIntervalMs, 0, 200),
	}

	if idle, ok := idleMemory(memTestLoadLines(), server); !ok || idle != 150 {
		t.Fatalf("idle %d ok %v, want 150 and true", idle, ok)
	}
}

func TestIdleMemoryIsUnavailableWithoutLineBeforeFirstClient(t *testing.T) {
	cases := map[string][]metrics.Line{
		"no server lines":            nil,
		"server already has clients": {serverLine(memTestStartMs-testIntervalMs, 1, memTestIdleBytes)},
		"server line after start":    {serverLine(memTestStartMs+testIntervalMs, 0, memTestIdleBytes)},
	}
	for name, server := range cases {
		if _, ok := idleMemory(memTestLoadLines(), server); ok {
			t.Errorf("%s: want idle memory unavailable", name)
		}
	}
}

func TestSetMemPerClientUsesPeakMinusIdle(t *testing.T) {
	summary := StepSummary{Clients: memTestClients, HasServer: true, Server: ServerSummary{MemPeakBytes: memTestPeakBytes}}

	summary.setMemPerClient(memTestIdleBytes, true)

	if !summary.HasMemPerClient || summary.MemPerClientBytes != 50*1024 {
		t.Fatalf("per client %d has %v, want %d", summary.MemPerClientBytes, summary.HasMemPerClient, 50*1024)
	}
}

func TestSetMemPerClientStaysUnsetWithoutIdleOrServer(t *testing.T) {
	withoutIdle := StepSummary{Clients: memTestClients, HasServer: true}
	withoutServer := StepSummary{Clients: memTestClients}

	withoutIdle.setMemPerClient(0, false)
	withoutServer.setMemPerClient(memTestIdleBytes, true)

	if withoutIdle.HasMemPerClient || withoutServer.HasMemPerClient {
		t.Fatal("per-client memory must stay unset")
	}
}

func TestSetMemPerClientIsZeroWhenPeakIsBelowIdle(t *testing.T) {
	summary := StepSummary{Clients: memTestClients, HasServer: true, Server: ServerSummary{MemPeakBytes: 1}}

	summary.setMemPerClient(memTestIdleBytes, true)

	if !summary.HasMemPerClient || summary.MemPerClientBytes != 0 {
		t.Fatalf("per client %d has %v, want 0 and true", summary.MemPerClientBytes, summary.HasMemPerClient)
	}
}

func TestMarkdownShowsMemoryAndFanout(t *testing.T) {
	run := loadRun(t, []bool{true})
	run.IdleMemBytes, run.HasIdleMem = memTestIdleBytes, true
	run.Steps[0].FanoutIn, run.Steps[0].FanoutPerSec = 100, 33
	run.Steps[0].setMemPerClient(memTestIdleBytes, true)

	text, err := WriteMarkdown(run)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"idle 100.0 MiB", "Srv mem/client KiB", "Fan-out in/s", "| 1 | 10 | 33 |"} {
		if !strings.Contains(text, want) {
			t.Errorf("report.md must contain %q, got:\n%s", want, text)
		}
	}
}

func TestMarkdownShowsWhyIdleMemoryIsMissingAndNoFanoutTable(t *testing.T) {
	run := loadRun(t, []bool{true})

	text, err := WriteMarkdown(run)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(text, "idle n/a (no server line with 0 clients before the first step)") {
		t.Errorf("report.md must say why idle memory is n/a, got:\n%s", text)
	}
	if strings.Contains(text, "Fan-out in/s") {
		t.Errorf("report.md must have no fan-out table without fan-out, got:\n%s", text)
	}
}

func TestSummarizeStepSumsFanout(t *testing.T) {
	lines := goodLoadLines()
	for index := range lines {
		lines[index].FanoutIn = 50
	}

	summary := SummarizeStep(StepInput{Load: lines, Limits: testLimits, CPUCount: testCPUCount})

	if summary.FanoutIn != 150 || summary.FanoutPerSec != 50 {
		t.Fatalf("fanout %d (%.1f/s), want 150 (50/s)", summary.FanoutIn, summary.FanoutPerSec)
	}
	if summary.PacketsIn != 3*testPacketsPerLine || summary.LossRate != 0 {
		t.Fatalf("fan-out must not change packets_in or loss: in %d loss %f", summary.PacketsIn, summary.LossRate)
	}
}

// createOldSchemaDatabase makes a database as the code made it before migrations: version 0, no memory columns.
func createOldSchemaDatabase(t *testing.T, path string) {
	t.Helper()
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO runs (run_name, started_at, lang, scenario, transport, commit_hash, is_dirty,
		is_valid, has_limit, capacity_clients, config_json, env_json) VALUES ('old', 'x', 'go', 'echo', 'udp', 'c', 0, 1, 1, 5, '{}', '{}')`); err != nil {
		t.Fatal(err)
	}
}

func readUserVersion(t *testing.T, database *sql.DB) int {
	t.Helper()
	var version int
	if err := database.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func TestSaveSQLiteMigratesOldDatabaseAndKeepsOldRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	createOldSchemaDatabase(t, dbPath)
	run := loadRun(t, []bool{true})
	run.IdleMemBytes, run.HasIdleMem = memTestIdleBytes, true
	run.Steps[0].MemPerClientBytes = 4096

	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}

	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if got := readUserVersion(t, database); got != len(migrations) {
		t.Fatalf("user_version %d, want %d", got, len(migrations))
	}
	var oldIdle, newIdle, perClient int64
	if err := database.QueryRow("SELECT server_mem_idle_bytes FROM runs WHERE run_name = 'old'").Scan(&oldIdle); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow("SELECT server_mem_idle_bytes FROM runs WHERE run_name = ?", runTestID).Scan(&newIdle); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow("SELECT server_mem_per_client_bytes FROM steps").Scan(&perClient); err != nil {
		t.Fatal(err)
	}
	if oldIdle != 0 || newIdle != memTestIdleBytes || perClient != 4096 {
		t.Fatalf("old idle %d, new idle %d, per client %d", oldIdle, newIdle, perClient)
	}
}

func TestMigrateTwiceChangesNothing(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	createOldSchemaDatabase(t, dbPath)
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if got := readUserVersion(t, database); got != oldSchemaVersion {
		t.Fatalf("old database version %d, want %d", got, oldSchemaVersion)
	}

	for range 2 {
		if err := migrate(database); err != nil {
			t.Fatal(err)
		}
	}

	if got := readUserVersion(t, database); got != len(migrations) {
		t.Fatalf("user_version %d, want %d", got, len(migrations))
	}
}

func TestExportDatabaseMigratesOldDatabaseAndExportsMemoryFields(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	createOldSchemaDatabase(t, dbPath)

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Runs) != 1 || file.Runs[0].ServerMemIdleBytes != 0 {
		t.Fatalf("want the old run with idle 0, got %+v", file.Runs)
	}

	run := loadRun(t, []bool{true})
	run.IdleMemBytes, run.HasIdleMem = memTestIdleBytes, true
	run.Steps[0].MemPerClientBytes = 4096
	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}
	file, err = ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var last ExportRun
	for _, exported := range file.Runs {
		if exported.RunName == runTestID {
			last = exported
		}
	}
	if len(last.Steps) == 0 {
		t.Fatalf("run %s is missing in the export", runTestID)
	}
	if last.ServerMemIdleBytes != memTestIdleBytes || last.Steps[0].ServerMemPerClientBytes != 4096 {
		t.Fatalf("export idle %d per client %d", last.ServerMemIdleBytes, last.Steps[0].ServerMemPerClientBytes)
	}
}

func TestMigrateOldVersionOneDatabaseAddsBuildsTable(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v1.db")
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	for _, statement := range migrations[0] {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}

	if err := migrate(database); err != nil {
		t.Fatal(err)
	}

	if got := readUserVersion(t, database); got != len(migrations) {
		t.Fatalf("user_version %d, want %d", got, len(migrations))
	}
	if got := countRows(t, database, "builds"); got != 0 {
		t.Fatalf("builds rows %d, want 0", got)
	}
}

func TestExportListsBuildsNewestFirstPerLanguage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "builds.db")
	if err := SaveSQLite(dbPath, loadRun(t, []bool{true})); err != nil {
		t.Fatal(err)
	}
	builds := []Build{
		{Lang: "go", BuiltAt: "2026-01-01T00:00:00Z", BuildSeconds: 10, ImageBytes: 100, Engine: "docker", OS: "linux", Arch: "arm64", CPUCount: 4},
		{Lang: "go", BuiltAt: "2026-01-02T00:00:00Z", BuildSeconds: 12, ImageBytes: 120, Engine: "docker", OS: "linux", Arch: "arm64", CPUCount: 4},
		{Lang: "java", BuiltAt: "2026-01-01T00:00:00Z", BuildSeconds: 60, ImageBytes: 300, Engine: "podman", OS: "linux", Arch: "arm64", CPUCount: 4},
	}
	for _, build := range builds {
		if err := SaveBuild(dbPath, build); err != nil {
			t.Fatal(err)
		}
	}

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	if len(file.Builds) != 3 || file.Builds[0].ImageBytes != 120 || file.Builds[1].ImageBytes != 100 || file.Builds[2].Lang != "java" {
		t.Fatalf("unexpected builds %+v", file.Builds)
	}
	if file.Builds[0].Host.CPUCount != 4 || file.Builds[0].Engine != "docker" {
		t.Fatalf("unexpected host %+v", file.Builds[0])
	}
}

func TestExportHasEmptyBuildsArrayWhenNone(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	createOldSchemaDatabase(t, dbPath)

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	if file.Builds == nil || len(file.Builds) != 0 {
		t.Fatalf("builds must be an empty array, got %#v", file.Builds)
	}
}
