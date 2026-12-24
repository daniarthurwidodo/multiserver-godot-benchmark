package report

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

const (
	cpusFlag       = "--cpus"
	cpusetFlag     = "--cpuset-cpus"
	exportDirMode  = 0o755
	quantileP99Raw = 0.99
)

// ExportFile is the JSON contract of the dashboard (dashboard/src/data/types.ts).
type ExportFile struct {
	GeneratedAt string      `json:"generated_at"`
	Sample      bool        `json:"sample"`
	Runs        []ExportRun `json:"runs"`
	// Builds lists the image builds, newest first within each language.
	Builds []ExportBuild `json:"builds"`
}

type ExportBuild struct {
	Lang         string     `json:"lang"`
	BuiltAt      string     `json:"built_at"`
	Commit       string     `json:"commit"`
	Dirty        bool       `json:"dirty"`
	BuildSeconds float64    `json:"build_seconds"`
	ImageBytes   int64      `json:"image_bytes"`
	Engine       string     `json:"engine"`
	Host         ExportHost `json:"host"`
}

type ExportRun struct {
	RunName            string       `json:"run_name"`
	StartedAt          string       `json:"started_at"`
	Lang               string       `json:"lang"`
	Scenario           string       `json:"scenario"`
	Transport          string       `json:"transport"`
	VCPU               int          `json:"vcpu"`
	Commit             string       `json:"commit"`
	Dirty              bool         `json:"dirty"`
	Valid              bool         `json:"valid"`
	LimitFound         bool         `json:"limit_found"`
	CapacityClients    int64        `json:"capacity_clients"`
	ServerMemIdleBytes int64        `json:"server_mem_idle_bytes"`
	CPUModel           string       `json:"cpu_model"`
	HostLabel          string       `json:"host_label"`
	Host               ExportHost   `json:"host"`
	ServerCommand      []string     `json:"server_command"`
	Limits             ExportLimits `json:"limits"`
	Steps              []ExportStep `json:"steps"`
	Timeline           []ExportLine `json:"timeline"`
}

type ExportHost struct {
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	CPUCount int    `json:"cpu_count"`
}

type ExportLimits struct {
	RTTP99Us  uint32  `json:"rtt_p99_us"`
	ErrorRate float64 `json:"error_rate"`
}

type ExportStep struct {
	Step                    int64   `json:"step"`
	Clients                 int64   `json:"clients"`
	Seconds                 float64 `json:"seconds"`
	RTTP50Us                int64   `json:"rtt_p50_us"`
	RTTP95Us                int64   `json:"rtt_p95_us"`
	RTTP99Us                int64   `json:"rtt_p99_us"`
	RTTMaxUs                int64   `json:"rtt_max_us"`
	PacketsOut              int64   `json:"packets_out"`
	PacketsIn               int64   `json:"packets_in"`
	LossRate                float64 `json:"loss_rate"`
	Errors                  int64   `json:"errors"`
	Disconnects             int64   `json:"disconnects"`
	LoadgenCPUPercent       float64 `json:"loadgen_cpu_percent"`
	ServerCPUPercent        float64 `json:"server_cpu_percent"`
	ServerMemPeakBytes      int64   `json:"server_mem_peak_bytes"`
	ServerMemPerClientBytes int64   `json:"server_mem_per_client_bytes"`
	// MemSource is "cgroup" (a container number), "process" (not a container number) or "" (unknown).
	MemSource string `json:"mem_source"`
	// Server traffic for each client each second, header included. 0 = unknown.
	ServerBytesOutPerClientPerSec   float64 `json:"server_bytes_out_per_client_per_sec"`
	ServerBytesInPerClientPerSec    float64 `json:"server_bytes_in_per_client_per_sec"`
	ServerPacketsOutPerClientPerSec float64 `json:"server_packets_out_per_client_per_sec"`
	ServerGCPauseMaxUs              int64   `json:"server_gc_pause_max_us"`
	Passed                          bool    `json:"passed"`
	FailReasons                     string  `json:"fail_reasons"`
	// The fighting fields are 0 for other scenarios. c2c is the client-to-client delay, proc the server relay time.
	Desyncs   int64 `json:"desyncs"`
	C2CP50Us  int64 `json:"c2c_p50_us"`
	C2CP99Us  int64 `json:"c2c_p99_us"`
	ProcP50Us int64 `json:"proc_p50_us"`
	ProcP99Us int64 `json:"proc_p99_us"`
}

type ExportLine struct {
	TsMs       int64  `json:"ts_ms"`
	Source     string `json:"source"`
	Step       int64  `json:"step"`
	Clients    int64  `json:"clients"`
	IntervalMs int64  `json:"interval_ms"`
	PacketsIn  uint64 `json:"packets_in"`
	PacketsOut uint64 `json:"packets_out"`
	Errors     uint64 `json:"errors"`
	CPUUsec    uint64 `json:"cpu_usec"`
	MemBytes   uint64 `json:"mem_bytes"`
	RTTP99Us   uint32 `json:"rtt_p99_us"`
}

// ExportDatabase reads every run of the report database.
func ExportDatabase(dbPath string) (ExportFile, error) {
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return ExportFile{}, err
	}
	defer database.Close()
	if err := migrate(database); err != nil {
		return ExportFile{}, err
	}
	rows, err := database.Query(`SELECT id, run_name, started_at, lang, scenario, transport, commit_hash,
		is_dirty, is_valid, has_limit, capacity_clients, COALESCE(server_mem_idle_bytes, 0), config_json, env_json,
		COALESCE(cpu_model, ''), COALESCE(host_label, '') FROM runs ORDER BY started_at, id`)
	if err != nil {
		return ExportFile{}, err
	}
	defer rows.Close()
	file := ExportFile{GeneratedAt: time.Now().UTC().Format(time.RFC3339), Runs: []ExportRun{}}
	for rows.Next() {
		run, runID, err := scanRun(rows)
		if err != nil {
			return ExportFile{}, err
		}
		if run.Steps, err = exportSteps(database, runID); err != nil {
			return ExportFile{}, err
		}
		if run.Timeline, err = exportTimeline(database, runID); err != nil {
			return ExportFile{}, err
		}
		file.Runs = append(file.Runs, run)
	}
	if err := rows.Err(); err != nil {
		return ExportFile{}, err
	}
	file.Builds, err = exportBuilds(database)
	return file, err
}

func exportBuilds(database *sql.DB) ([]ExportBuild, error) {
	rows, err := database.Query(`SELECT lang, built_at, commit_hash, is_dirty, build_seconds, image_bytes, engine,
		os, arch, cpu_count FROM builds ORDER BY lang, built_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	builds := []ExportBuild{}
	for rows.Next() {
		var build ExportBuild
		err := rows.Scan(&build.Lang, &build.BuiltAt, &build.Commit, &build.Dirty, &build.BuildSeconds,
			&build.ImageBytes, &build.Engine, &build.Host.OS, &build.Host.Arch, &build.Host.CPUCount)
		if err != nil {
			return nil, err
		}
		builds = append(builds, build)
	}
	return builds, rows.Err()
}

func scanRun(rows *sql.Rows) (ExportRun, int64, error) {
	var run ExportRun
	var runID int64
	var configJSON, envJSON string
	err := rows.Scan(&runID, &run.RunName, &run.StartedAt, &run.Lang, &run.Scenario, &run.Transport, &run.Commit,
		&run.Dirty, &run.Valid, &run.LimitFound, &run.CapacityClients, &run.ServerMemIdleBytes, &configJSON, &envJSON, &run.CPUModel, &run.HostLabel)
	if err != nil {
		return run, 0, err
	}
	var config scenario.Config
	var env Env
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return run, 0, fmt.Errorf("run %s config: %w", run.RunName, err)
	}
	if err := json.Unmarshal([]byte(envJSON), &env); err != nil {
		return run, 0, fmt.Errorf("run %s env: %w", run.RunName, err)
	}
	run.Host = ExportHost{OS: env.OS, Arch: env.Arch, CPUCount: env.CPUCount}
	run.ServerCommand = append([]string{}, env.ServerCommand...)
	run.Limits = ExportLimits{RTTP99Us: config.Limits.RTTP99Us, ErrorRate: config.Limits.ErrorRate}
	run.VCPU = VCPUOf(env.ServerCommand)
	return run, runID, nil
}

// VCPUOf reads the CPU size from a container command. It returns 0 when the command does not set one.
func VCPUOf(command []string) int {
	for index, argument := range command {
		if index+1 >= len(command) {
			break
		}
		switch argument {
		case cpusFlag:
			if cpus, err := strconv.ParseFloat(command[index+1], 64); err == nil {
				return int(cpus)
			}
		case cpusetFlag:
			return countCPUSet(command[index+1])
		}
	}
	return 0
}

// countCPUSet counts the CPUs in a list such as "0-3" or "0,2".
func countCPUSet(cpuset string) int {
	total := 0
	for _, part := range strings.Split(cpuset, ",") {
		low, high, isRange := strings.Cut(part, "-")
		if !isRange {
			total++
			continue
		}
		first, errFirst := strconv.Atoi(low)
		last, errLast := strconv.Atoi(high)
		if errFirst != nil || errLast != nil || last < first {
			return 0
		}
		total += last - first + 1
	}
	return total
}

func exportSteps(database *sql.DB, runID int64) ([]ExportStep, error) {
	rows, err := database.Query(`SELECT step, clients, seconds, rtt_p50_us, rtt_p95_us, rtt_p99_us, rtt_max_us,
		packets_out, packets_in, loss_rate, errors, disconnects, loadgen_cpu_percent, server_cpu_percent,
		COALESCE(server_mem_peak_bytes, 0), COALESCE(server_mem_per_client_bytes, 0), server_gc_pause_max_us, is_passed, fail_reasons,
		desyncs, c2c_p50_us, c2c_p99_us, proc_p50_us, proc_p99_us, COALESCE(server_mem_source, ''),
		COALESCE(server_bytes_out_per_client_per_sec, 0), COALESCE(server_bytes_in_per_client_per_sec, 0), COALESCE(server_packets_out_per_client_per_sec, 0)
		FROM steps WHERE run_id = ? ORDER BY step`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := []ExportStep{}
	for rows.Next() {
		var step ExportStep
		err := rows.Scan(&step.Step, &step.Clients, &step.Seconds, &step.RTTP50Us, &step.RTTP95Us, &step.RTTP99Us,
			&step.RTTMaxUs, &step.PacketsOut, &step.PacketsIn, &step.LossRate, &step.Errors, &step.Disconnects,
			&step.LoadgenCPUPercent, &step.ServerCPUPercent, &step.ServerMemPeakBytes, &step.ServerMemPerClientBytes, &step.ServerGCPauseMaxUs,
			&step.Passed, &step.FailReasons, &step.Desyncs, &step.C2CP50Us, &step.C2CP99Us, &step.ProcP50Us, &step.ProcP99Us, &step.MemSource,
			&step.ServerBytesOutPerClientPerSec, &step.ServerBytesInPerClientPerSec, &step.ServerPacketsOutPerClientPerSec)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func exportTimeline(database *sql.DB, runID int64) ([]ExportLine, error) {
	rows, err := database.Query("SELECT line_json FROM metric_lines WHERE run_id = ? ORDER BY ts_ms, id", runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	timeline := []ExportLine{}
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return nil, err
		}
		var line metrics.Line
		if err := json.Unmarshal([]byte(encoded), &line); err != nil {
			return nil, err
		}
		timeline = append(timeline, toExportLine(line))
	}
	return timeline, rows.Err()
}

func toExportLine(line metrics.Line) ExportLine {
	point := ExportLine{
		TsMs: line.TsMs, Source: line.Source, Step: line.Step, Clients: line.Clients, IntervalMs: line.IntervalMs,
		PacketsIn: line.PacketsIn, PacketsOut: line.PacketsOut, Errors: line.Errors,
		CPUUsec: line.CPUUsec, MemBytes: line.MemBytes,
	}
	if line.RTTUs != nil {
		point.RTTP99Us = line.RTTUs.Quantile(quantileP99Raw)
	}
	return point
}

// WriteExport writes the dashboard data file and creates its folder.
func WriteExport(path string, file ExportFile) error {
	if err := os.MkdirAll(filepath.Dir(path), exportDirMode); err != nil {
		return err
	}
	return WriteJSON(path, file)
}
