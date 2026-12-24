package report

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	FileConfig   = "config.json"
	FileEnv      = "env.json"
	FileLoadgen  = "loadgen.jsonl"
	FileServer   = "server.jsonl"
	FileReport   = "report.md"
	FileBenchLog = "bench.log"
	noCommitName = "none"
	fileMode     = 0o644
)

// Env records where and how a run happened (run procedure step 1).
type Env struct {
	RunID         string   `json:"run_id"`
	StartedAt     string   `json:"started_at"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	CPUCount      int      `json:"cpu_count"`
	CPUModel      string   `json:"cpu_model"`
	HostLabel     string   `json:"host_label"`
	GoVersion     string   `json:"go_version"`
	Commit        string   `json:"commit"`
	Dirty         bool     `json:"dirty"`
	ServerCommand []string `json:"server_command"`
}

// CaptureEnv reads facts about this machine and the repository.
func CaptureEnv(runID, startedAt string, serverCommand []string) Env {
	commit := noCommitName
	if out, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
		commit = strings.TrimSpace(string(out))
	}
	return Env{
		RunID: runID, StartedAt: startedAt, OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUCount: runtime.NumCPU(), CPUModel: readCPUModel(), HostLabel: hostLabelFromEnv(), GoVersion: runtime.Version(), Commit: commit,
		Dirty: isWorkingTreeDirty(), ServerCommand: serverCommand,
	}
}

// isWorkingTreeDirty treats an unknown state as dirty, so a report never claims a clean tree by mistake.
func isWorkingTreeDirty() bool {
	status, err := exec.Command("git", "status", "--porcelain").Output()
	if err != nil {
		slog.Warn("git status failed, marking the run as dirty", "error", err)
		return true
	}
	return len(strings.TrimSpace(string(status))) > 0
}

// Run is one finished run, read from its folder.
type Run struct {
	Dir         string
	Config      scenario.Config
	Env         Env
	LoadLines   []metrics.Line
	ServerLines []metrics.Line
	Steps       []StepSummary
	// CapacityClients is the clients of the last step before the first failed step.
	CapacityClients int64
	// LimitFound is false when the run ended at max_clients with no failed step.
	LimitFound bool
	Valid      bool
	// IdleMemBytes is the median server memory before the first client joined. See idleMemory.
	IdleMemBytes uint64
	HasIdleMem   bool
}

func WriteJSON(path string, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), fileMode)
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// LoadEnv reads env.json of a run folder.
func LoadEnv(dir string) (Env, error) {
	var env Env
	err := readJSON(filepath.Join(dir, FileEnv), &env)
	return env, err
}

// Load reads a run folder and judges every step.
func Load(dir string) (*Run, error) {
	run := &Run{Dir: dir}
	if err := readJSON(filepath.Join(dir, FileConfig), &run.Config); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, FileEnv), &run.Env); err != nil {
		return nil, err
	}
	var err error
	if run.LoadLines, err = readRequiredLines(filepath.Join(dir, FileLoadgen)); err != nil {
		return nil, err
	}
	if run.ServerLines, err = readServerLines(dir, run.Config); err != nil {
		return nil, err
	}
	run.summarize()
	return run, nil
}

func readRequiredLines(path string) ([]metrics.Line, error) {
	lines, err := metrics.ReadLines(path)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("%s is missing or has no lines", path)
	}
	return lines, nil
}

// readServerLines needs the server file only when the scenario starts the server itself.
func readServerLines(dir string, config scenario.Config) ([]metrics.Line, error) {
	lines, err := readProcessFiles(dir)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 && len(config.Server.Command) > 0 {
		return nil, fmt.Errorf("%s is missing or has no lines", filepath.Join(dir, FileServer))
	}
	return lines, nil
}

func (run *Run) summarize() {
	data := RunData{Load: run.LoadLines, Server: run.ServerLines, CPUCount: run.Env.CPUCount}
	seen := map[int64]bool{}
	run.Valid = true
	for _, line := range run.LoadLines {
		if seen[line.Step] {
			continue
		}
		seen[line.Step] = true
		summary := JudgeStep(run.Config, data, line.Step)
		run.Steps = append(run.Steps, summary)
		run.Valid = run.Valid && !summary.Invalid
	}
	run.findCapacity()
	run.IdleMemBytes, run.HasIdleMem = idleMemory(run.LoadLines, run.ServerLines)
	for index := range run.Steps {
		run.Steps[index].setMemPerClient(run.IdleMemBytes, run.HasIdleMem)
	}
}

func (run *Run) findCapacity() {
	for _, summary := range run.Steps {
		if !summary.Passed {
			run.LimitFound = true
			return
		}
		run.CapacityClients = summary.Clients
	}
}
