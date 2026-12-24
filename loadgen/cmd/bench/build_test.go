package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpbench/loadgen/report"

	_ "modernc.org/sqlite"
)

const (
	fakeImageBytes   = 123456789
	fakeBuildSeconds = 0.1
	fakeScriptMode   = 0o755
	fakeEngineScript = `#!/bin/sh
echo "$@" >> "$FAKE_ENGINE_ARGS"
case "$1" in
build)
  echo "step 1/2"
  echo "step 2/2"
  sleep 0.1
  if [ -n "$FAKE_BUILD_FAIL" ]; then echo "boom"; exit 3; fi
  ;;
image)
  echo 123456789
  ;;
esac
`
)

// setupFakeBuild puts a fake docker on PATH and makes a repo root with a Dockerfile for go.
func setupFakeBuild(t *testing.T) (root, argsFile string) {
	t.Helper()
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, engineDocker), []byte(fakeEngineScript), fakeScriptMode); err != nil {
		t.Fatal(err)
	}
	argsFile = filepath.Join(t.TempDir(), "args.txt")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_ENGINE_ARGS", argsFile)
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "servers", "go"), runDirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "servers", "go", "Dockerfile"), []byte("FROM scratch\n"), logFileMode); err != nil {
		t.Fatal(err)
	}
	return root, argsFile
}

func countBuildRows(t *testing.T, dbPath string) int {
	t.Helper()
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM builds").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestBuildCommandStoresBuildWithTimeAndImageSize(t *testing.T) {
	root, argsFile := setupFakeBuild(t)
	dbPath := filepath.Join(t.TempDir(), "report.db")

	if err := buildCommand(context.Background(), []string{"go", "-db", dbPath, "-root", root}); err != nil {
		t.Fatal(err)
	}

	file, err := report.ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Builds) != 1 {
		t.Fatalf("got %d builds, want 1", len(file.Builds))
	}
	build := file.Builds[0]
	if build.Lang != "go" || build.ImageBytes != fakeImageBytes || build.Engine != engineDocker {
		t.Fatalf("unexpected build %+v", build)
	}
	if build.BuildSeconds < fakeBuildSeconds || build.BuildSeconds > fakeBuildSeconds*100 {
		t.Fatalf("build seconds %f is not plausible", build.BuildSeconds)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	wantBuild := "build --no-cache -f servers/go/Dockerfile -t mpbench-go-server ."
	wantInspect := "image inspect --format {{.Size}} mpbench-go-server"
	if !strings.Contains(string(args), wantBuild) || !strings.Contains(string(args), wantInspect) {
		t.Fatalf("engine calls:\n%s", args)
	}
	logs, err := filepath.Glob(filepath.Join(root, buildLogDir, "go-*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("want one build log, got %v (%v)", logs, err)
	}
}

func TestBuildCommandFailureWritesLogAndNoRow(t *testing.T) {
	root, _ := setupFakeBuild(t)
	t.Setenv("FAKE_BUILD_FAIL", "1")
	dbPath := filepath.Join(t.TempDir(), "report.db")

	err := buildCommand(context.Background(), []string{"go", "-db", dbPath, "-root", root})

	if err == nil || !strings.Contains(err.Error(), buildLogDir) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want an error with the log path and the log tail, got %v", err)
	}
	logs, globErr := filepath.Glob(filepath.Join(root, buildLogDir, "go-*.log"))
	if globErr != nil || len(logs) != 1 {
		t.Fatalf("want one build log, got %v (%v)", logs, globErr)
	}
	if _, statErr := os.Stat(dbPath); statErr == nil && countBuildRows(t, dbPath) != 0 {
		t.Fatal("a failed build must not write a row")
	}
}

func TestBuildCommandRejectsBadInput(t *testing.T) {
	root, _ := setupFakeBuild(t)
	cases := map[string][]string{
		"no language":      {},
		"unknown language": {"cobol", "-root", root},
		"no dockerfile":    {"java", "-root", root},
		"bad engine":       {"go", "-engine", "kubectl", "-root", root},
		"extra argument":   {"go", "extra", "-root", root},
	}
	for name, args := range cases {
		if err := buildCommand(context.Background(), args); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
