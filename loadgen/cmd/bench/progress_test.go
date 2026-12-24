package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	testProgressRunName = "20260101-000000-go-echo-udp"
	testStartClients    = 100
	testStepClients     = 100
	testMaxClients      = 1000
	testStepSeconds     = 10
	testCPUs            = "2"
	testRTTValueUs      = 1000
	testRTTSamples      = 20
	testLineErrors      = 3
)

var progressFieldNames = []string{
	"capacity_clients", "clients", "elapsed_seconds", "errors", "lang", "last_p99_us", "max_clients", "message",
	"queue", "run_name", "scenario", "server_mem_bytes", "started_at", "state", "step", "step_elapsed_seconds", "step_seconds",
	"steps_planned", "transport", "updated_at", "vcpu",
}

func progressTestConfig() scenario.Config {
	return scenario.Config{
		Scenario: "echo", Transport: scenario.TransportUDP, Lang: "go",
		Server: scenario.Server{Command: []string{"docker", "run", "--cpus", testCPUs, "image"}},
		Load: scenario.Load{
			StartClients: testStartClients, StepClients: testStepClients, MaxClients: testMaxClients, StepSeconds: testStepSeconds,
		},
	}
}

func newTestProgress(t *testing.T) (*progressWriter, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "progress.json")
	identity := runIdentity{id: testProgressRunName, startedAt: time.Now().UTC()}
	return newProgressWriter(path, progressTestConfig(), identity), path
}

func readProgress(t *testing.T, path string) progressFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file progressFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("progress file is not valid JSON: %v\n%s", err, raw)
	}
	return file
}

func TestProgressStartWritesRunningStateWithExactFieldNames(t *testing.T) {
	t.Setenv(queueEnvName, "")
	writer, path := newTestProgress(t)

	writer.Start()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, progressFieldNames) {
		t.Fatalf("field names %v, want %v", names, progressFieldNames)
	}
	file := readProgress(t, path)
	if file.State != stateRunning || file.Step != 0 || file.RunName != testProgressRunName || file.VCPU != 2 || file.Queue != nil {
		t.Fatalf("unexpected start file %+v", file)
	}
	if file.StepsPlanned != 10 || file.MaxClients != testMaxClients || file.StepSeconds != testStepSeconds || file.Message != "" {
		t.Fatalf("unexpected plan %+v", file)
	}
	if _, err := time.Parse(time.RFC3339, file.UpdatedAt); err != nil {
		t.Fatalf("updated_at %q is not RFC3339: %v", file.UpdatedAt, err)
	}
}

func TestProgressLineWrittenUpdatesStepClientsErrorsAndP99(t *testing.T) {
	writer, path := newTestProgress(t)
	var histogram metrics.Histogram
	for range testRTTSamples {
		histogram.Record(testRTTValueUs)
	}
	summary := histogram.Drain()

	writer.StepStarted(2, 2*testStepClients)
	writer.LineWritten(metrics.Line{Errors: testLineErrors, RTTUs: &summary})
	writer.LineWritten(metrics.Line{Errors: testLineErrors})

	file := readProgress(t, path)
	if file.Step != 2 || file.Clients != 2*testStepClients || file.Errors != 2*testLineErrors || file.LastP99Us != 0 {
		t.Fatalf("unexpected file %+v", file)
	}
	writer.LineWritten(metrics.Line{RTTUs: &summary})
	if file := readProgress(t, path); file.LastP99Us == 0 || file.StepElapsedSeconds < 0 {
		t.Fatalf("p99 must be set from the latest line, got %+v", file)
	}
}

func TestProgressFinishWritesCapacityOrFailureMessage(t *testing.T) {
	writer, path := newTestProgress(t)
	writer.Finish(300, nil)
	if file := readProgress(t, path); file.State != stateFinished || file.CapacityClients != 300 || file.Message != "" {
		t.Fatalf("unexpected finished file %+v", file)
	}

	writer.Finish(300, errors.New("server did not start"))

	file := readProgress(t, path)
	if file.State != stateFailed || file.Message != "server did not start" || file.CapacityClients != 0 {
		t.Fatalf("unexpected failed file %+v", file)
	}
}

func TestProgressWriteTwiceLeavesOneCompleteFile(t *testing.T) {
	writer, path := newTestProgress(t)

	writer.Start()
	writer.Finish(100, nil)

	if file := readProgress(t, path); file.State != stateFinished {
		t.Fatalf("second write must replace the first, got %+v", file)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("want only the progress file in the folder, got %d entries", len(entries))
	}
}

func TestProgressWithEmptyPathWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writer := newProgressWriter("", progressTestConfig(), runIdentity{id: testProgressRunName, startedAt: time.Now()})

	writer.Start()
	writer.StepStarted(1, testStartClients)
	writer.LineWritten(metrics.Line{})
	writer.Finish(0, errors.New("x"))

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("want an empty folder, got %v (%v)", entries, err)
	}
}

func TestProgressFailedWriteDoesNotStopTheRun(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, logFileMode); err != nil {
		t.Fatal(err)
	}
	writer := newProgressWriter(filepath.Join(blocker, "progress.json"), progressTestConfig(),
		runIdentity{id: testProgressRunName, startedAt: time.Now()})

	writer.Start()
	writer.LineWritten(metrics.Line{})
	writer.Finish(0, nil)

	if !writer.hasWarned {
		t.Fatal("a failed write must set the warning flag once")
	}
}

func TestParseQueue(t *testing.T) {
	cases := []struct {
		value string
		want  progressQueue
		isErr bool
	}{
		{"3/42", progressQueue{Index: 3, Total: 42}, false},
		{"1/1", progressQueue{Index: 1, Total: 1}, false},
		{"0/0", progressQueue{}, true},
		{"5/3", progressQueue{}, true},
		{"abc", progressQueue{}, true},
		{"a/b", progressQueue{}, true},
		{"", progressQueue{}, true},
	}
	for _, tc := range cases {
		got, err := parseQueue(tc.value)
		if (err != nil) != tc.isErr || got != tc.want {
			t.Errorf("parseQueue(%q) = %+v, %v; want %+v, error %v", tc.value, got, err, tc.want, tc.isErr)
		}
	}
}

func TestQueueFromEnvGivesNilForMissingOrBadValue(t *testing.T) {
	t.Setenv(queueEnvName, "")
	if queueFromEnv() != nil {
		t.Fatal("empty value must give nil")
	}
	t.Setenv(queueEnvName, "abc")
	if queueFromEnv() != nil {
		t.Fatal("bad value must give nil")
	}
	t.Setenv(queueEnvName, "3/42")
	if queue := queueFromEnv(); queue == nil || queue.Index != 3 || queue.Total != 42 {
		t.Fatalf("got %+v", queue)
	}
}

func TestStepsPlanned(t *testing.T) {
	cases := []struct {
		name string
		load scenario.Load
		want int
	}{
		{"exact", scenario.Load{StartClients: 100, StepClients: 100, MaxClients: 1000}, 10},
		{"rounds up", scenario.Load{StartClients: 100, StepClients: 100, MaxClients: 950}, 10},
		{"start equals max", scenario.Load{StartClients: 100, StepClients: 100, MaxClients: 100}, 1},
		{"one step above", scenario.Load{StartClients: 100, StepClients: 100, MaxClients: 101}, 2},
		{"bad step", scenario.Load{StartClients: 100, StepClients: 0, MaxClients: 500}, 1},
	}
	for _, tc := range cases {
		if got := stepsPlanned(tc.load); got != tc.want {
			t.Errorf("%s: stepsPlanned = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestProgressShowsNewestServerMemoryAndSurvivesMissingFile(t *testing.T) {
	writer, path := newTestProgress(t)
	runDir := t.TempDir()
	writer.SetRunDir(runDir)

	writer.LineWritten(metrics.Line{})
	if file := readProgress(t, path); file.ServerMemBytes != 0 {
		t.Fatalf("a missing server file must give 0, got %d", file.ServerMemBytes)
	}

	serverLine := `{"source":"server","mem_bytes":123456,"mem_source":"process"}` + "\n"
	if err := os.WriteFile(filepath.Join(runDir, "server.jsonl"), []byte(serverLine), logFileMode); err != nil {
		t.Fatal(err)
	}
	writer.LineWritten(metrics.Line{})

	if file := readProgress(t, path); file.ServerMemBytes != 123456 {
		t.Fatalf("server_mem_bytes %d, want 123456", file.ServerMemBytes)
	}
}

func TestProgressReadErrorOfServerMemoryDoesNotStopTheRun(t *testing.T) {
	writer, path := newTestProgress(t)
	runDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(runDir, "server.jsonl"), runDirMode); err != nil {
		t.Fatal(err)
	}
	writer.SetRunDir(runDir)

	writer.LineWritten(metrics.Line{Errors: testLineErrors})
	writer.LineWritten(metrics.Line{})

	if file := readProgress(t, path); file.Errors != testLineErrors || file.ServerMemBytes != 0 || !writer.hasWarnedMem {
		t.Fatalf("the file must still be written with one warning, got %+v", file)
	}
}
