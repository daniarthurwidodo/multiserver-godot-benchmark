package report

import (
	"os"
	"path/filepath"
	"testing"

	"mpbench/protocol/metrics"
)

const (
	liveMemFirst   = 100
	liveMemSecond  = 250
	liveMemOther   = 70
	liveFillerRows = 3000
)

func memLine(memBytes uint64, source string) metrics.Line {
	return metrics.Line{Source: metrics.SourceServer, MemBytes: memBytes, MemSource: source}
}

func TestNewestServerMemoryReadsLastLineOfOneFile(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, filepath.Join(dir, FileServer), []metrics.Line{memLine(liveMemFirst, metrics.MemSourceRuntime), memLine(liveMemSecond, metrics.MemSourceRuntime)})

	got, err := NewestServerMemory(dir)

	if err != nil || got != liveMemSecond {
		t.Fatalf("got %d, %v, want %d", got, err, liveMemSecond)
	}
}

func TestNewestServerMemoryReadsOnlyTheEndOfALargeFile(t *testing.T) {
	dir := t.TempDir()
	lines := make([]metrics.Line, liveFillerRows)
	for index := range lines {
		lines[index] = memLine(liveMemFirst, metrics.MemSourceRuntime)
	}
	lines[len(lines)-1] = memLine(liveMemSecond, metrics.MemSourceRuntime)
	writeLines(t, filepath.Join(dir, FileServer), lines)
	if info, err := os.Stat(filepath.Join(dir, FileServer)); err != nil || info.Size() <= tailBytes {
		t.Fatalf("the test file must be larger than the tail (%v, %v)", info, err)
	}

	if got, err := NewestServerMemory(dir); err != nil || got != liveMemSecond {
		t.Fatalf("got %d, %v, want %d", got, err, liveMemSecond)
	}
}

func TestNewestServerMemoryIgnoresAPartialLastLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileServer)
	writeLines(t, path, []metrics.Line{memLine(liveMemFirst, metrics.MemSourceRuntime)})
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, fileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(`{"mem_bytes": 9`); err != nil {
		t.Fatal(err)
	}

	if got, err := NewestServerMemory(dir); err != nil || got != liveMemFirst {
		t.Fatalf("got %d, %v, want %d", got, err, liveMemFirst)
	}
}

func TestNewestServerMemorySumsProcessesAndTakesMaxForCgroup(t *testing.T) {
	process := t.TempDir()
	writeLines(t, filepath.Join(process, FileServer+".0"), []metrics.Line{memLine(liveMemFirst, metrics.MemSourceRuntime)})
	writeLines(t, filepath.Join(process, FileServer+".1"), []metrics.Line{memLine(liveMemOther, metrics.MemSourceRuntime)})
	cgroup := t.TempDir()
	writeLines(t, filepath.Join(cgroup, FileServer+".0"), []metrics.Line{memLine(liveMemFirst, metrics.MemSourceCgroup)})
	writeLines(t, filepath.Join(cgroup, FileServer+".1"), []metrics.Line{memLine(liveMemSecond, metrics.MemSourceCgroup)})

	sum, errSum := NewestServerMemory(process)
	peak, errPeak := NewestServerMemory(cgroup)

	if errSum != nil || sum != liveMemFirst+liveMemOther {
		t.Fatalf("process sources: got %d, %v, want %d", sum, errSum, liveMemFirst+liveMemOther)
	}
	if errPeak != nil || peak != liveMemSecond {
		t.Fatalf("cgroup sources: got %d, %v, want %d", peak, errPeak, liveMemSecond)
	}
}

func TestNewestServerMemoryIsZeroForMissingOrEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if got, err := NewestServerMemory(dir); err != nil || got != 0 {
		t.Fatalf("missing file: got %d, %v, want 0", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileServer), nil, fileMode); err != nil {
		t.Fatal(err)
	}
	if got, err := NewestServerMemory(dir); err != nil || got != 0 {
		t.Fatalf("empty file: got %d, %v, want 0", got, err)
	}
}

func TestExportKeepsMemoryFieldsAndSourceOfOldAndNewRuns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mem.db")
	createOldSchemaDatabase(t, dbPath)
	run := loadRun(t, []bool{true})
	run.IdleMemBytes, run.HasIdleMem = memTestIdleBytes, true
	run.Steps[0].Server.MemSource = metrics.MemSourceCgroup
	run.Steps[0].MemPerClientBytes = 4096
	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, exported := range file.Runs {
		if exported.RunName != runTestID {
			continue
		}
		if exported.ServerMemIdleBytes != memTestIdleBytes || exported.Steps[0].MemSource != metrics.MemSourceCgroup || exported.Steps[0].ServerMemPerClientBytes != 4096 {
			t.Fatalf("unexpected memory export %+v", exported)
		}
	}
	if old := file.Runs[len(file.Runs)-1]; old.RunName == "old" && (old.ServerMemIdleBytes != 0 || len(old.Steps) != 0) {
		t.Fatalf("old run must export idle 0, got %+v", old)
	}
}
