package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"mpbench/loadgen/report"
	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	defaultProgressPath = "dashboard/public/data/progress.json"
	queueEnvName        = "MPBENCH_QUEUE"
	queueSeparator      = "/"
	progressTempPattern = ".progress-*.tmp"
	progressP99Quantile = 0.99
	stateRunning        = "running"
	stateFinished       = "finished"
	stateFailed         = "failed"
)

// progressQueue is the place of this run in a batch of runs.
type progressQueue struct {
	Index int `json:"index"`
	Total int `json:"total"`
}

// progressFile is the JSON contract of the dashboard (the progress file). Do not rename a field.
type progressFile struct {
	UpdatedAt          string         `json:"updated_at"`
	State              string         `json:"state"`
	RunName            string         `json:"run_name"`
	Lang               string         `json:"lang"`
	Scenario           string         `json:"scenario"`
	Transport          string         `json:"transport"`
	VCPU               int            `json:"vcpu"`
	StartedAt          string         `json:"started_at"`
	Step               int64          `json:"step"`
	StepsPlanned       int            `json:"steps_planned"`
	Clients            int            `json:"clients"`
	MaxClients         int            `json:"max_clients"`
	StepElapsedSeconds float64        `json:"step_elapsed_seconds"`
	StepSeconds        int            `json:"step_seconds"`
	ElapsedSeconds     float64        `json:"elapsed_seconds"`
	LastP99Us          uint32         `json:"last_p99_us"`
	Errors             uint64         `json:"errors"`
	ServerMemBytes     uint64         `json:"server_mem_bytes"`
	CapacityClients    int64          `json:"capacity_clients"`
	Message            string         `json:"message"`
	Queue              *progressQueue `json:"queue"`
}

// progressWriter keeps the progress of one run and writes it to a file. It is safe for concurrent use.
// An empty path turns it off. A failed write is logged once and never stops the run.
type progressWriter struct {
	path          string
	mutex         sync.Mutex
	current       progressFile
	startedAt     time.Time
	stepStartedAt time.Time
	hasWarned     bool
	// runDir is the run folder: the newest server memory comes from its server metrics files.
	runDir       string
	hasWarnedMem bool
}

func newProgressWriter(path string, config scenario.Config, identity runIdentity) *progressWriter {
	return &progressWriter{
		path:      path,
		startedAt: identity.startedAt,
		current: progressFile{
			State: stateRunning, RunName: identity.id, Lang: config.Lang, Scenario: config.Scenario,
			Transport: config.Transport, VCPU: report.VCPUOf(config.Server.Command),
			StartedAt:    identity.startedAt.Format(time.RFC3339),
			StepsPlanned: stepsPlanned(config.Load), MaxClients: config.Load.MaxClients,
			StepSeconds: config.Load.StepSeconds, Queue: queueFromEnv(),
		},
	}
}

// stepsPlanned is the most steps that a run can have: ceil((max - start) / step) + 1.
func stepsPlanned(load scenario.Load) int {
	if load.StepClients < 1 {
		return 1
	}
	growth := max(load.MaxClients-load.StartClients, 0)
	return (growth+load.StepClients-1)/load.StepClients + 1
}

// queueFromEnv reads MPBENCH_QUEUE ("3/42"). A missing value gives nil. A bad value gives nil and one WARN.
func queueFromEnv() *progressQueue {
	value := os.Getenv(queueEnvName)
	if value == "" {
		return nil
	}
	queue, err := parseQueue(value)
	if err != nil {
		slog.Warn("ignoring bad queue value", "env", queueEnvName, "value", value, "error", err)
		return nil
	}
	return &queue
}

// parseQueue reads "index/total". Both numbers must be at least 1 and the index must not be above the total.
func parseQueue(value string) (progressQueue, error) {
	indexText, totalText, found := strings.Cut(value, queueSeparator)
	if !found {
		return progressQueue{}, fmt.Errorf("want index%stotal", queueSeparator)
	}
	index, indexErr := strconv.Atoi(indexText)
	total, totalErr := strconv.Atoi(totalText)
	if indexErr != nil || totalErr != nil || index < 1 || index > total {
		return progressQueue{}, fmt.Errorf("want 1 <= index <= total, got %q", value)
	}
	return progressQueue{Index: index, Total: total}, nil
}

// Start writes the first file: state running, step 0.
func (writer *progressWriter) Start() {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.write()
}

// StepStarted records the step and the target clients. The next metrics line writes them.
func (writer *progressWriter) StepStarted(step int64, clients int) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.current.Step, writer.current.Clients = step, clients
	writer.stepStartedAt = time.Now()
}

// SetRunDir tells the writer where the server metrics files are.
func (writer *progressWriter) SetRunDir(dir string) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.runDir = dir
}

// readServerMemory updates the live server memory. A read error is logged once and keeps the last value.
// It must run with the mutex held.
func (writer *progressWriter) readServerMemory() {
	if writer.path == "" || writer.runDir == "" {
		return
	}
	memBytes, err := report.NewestServerMemory(writer.runDir)
	if err != nil {
		if !writer.hasWarnedMem {
			writer.hasWarnedMem = true
			slog.Warn("server memory not read for the progress file, the run goes on", "dir", writer.runDir, "error", err)
		}
		return
	}
	writer.current.ServerMemBytes = memBytes
}

// LineWritten records a load generator metrics line and writes the file.
func (writer *progressWriter) LineWritten(line metrics.Line) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.current.Errors += line.Errors
	writer.readServerMemory()
	writer.current.LastP99Us = 0
	if line.RTTUs != nil {
		writer.current.LastP99Us = line.RTTUs.Quantile(progressP99Quantile)
	}
	writer.write()
}

// Finish writes the last file: finished with the capacity, or failed with the error text.
func (writer *progressWriter) Finish(capacityClients int64, runErr error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	writer.current.State = stateFinished
	writer.current.CapacityClients = capacityClients
	if runErr != nil {
		writer.current.State = stateFailed
		writer.current.CapacityClients = 0
		writer.current.Message = runErr.Error()
	}
	writer.write()
}

// write must run with the mutex held.
func (writer *progressWriter) write() {
	if writer.path == "" {
		return
	}
	now := time.Now()
	writer.current.UpdatedAt = now.UTC().Format(time.RFC3339)
	writer.current.ElapsedSeconds = now.Sub(writer.startedAt).Seconds()
	writer.current.StepElapsedSeconds = 0
	if !writer.stepStartedAt.IsZero() {
		writer.current.StepElapsedSeconds = now.Sub(writer.stepStartedAt).Seconds()
	}
	if err := writeFileAtomic(writer.path, writer.current); err != nil && !writer.hasWarned {
		writer.hasWarned = true
		slog.Warn("progress file not written, the run goes on", "path", writer.path, "error", err)
	}
}

// writeFileAtomic writes JSON to a temp file in the same folder and renames it, so a reader never sees half a file.
func writeFileAtomic(path string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, runDirMode); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, progressTempPattern)
	if err != nil {
		return err
	}
	_, writeErr := temp.Write(append(encoded, '\n'))
	closeErr := temp.Close()
	if err := firstError(writeErr, closeErr, os.Chmod(temp.Name(), logFileMode)); err != nil {
		os.Remove(temp.Name())
		return err
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		os.Remove(temp.Name())
		return err
	}
	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
