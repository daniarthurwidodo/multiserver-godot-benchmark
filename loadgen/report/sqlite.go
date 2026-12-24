package report

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"strings"

	"mpbench/protocol/metrics"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// SaveSQLite stores a run in the report database. It replaces an earlier copy of the same run.
func SaveSQLite(dbPath string, run *Run) error {
	database, err := openPrepared(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()
	transaction, err := database.Begin()
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if err := deleteRun(transaction, run.Env.RunID); err != nil {
		return err
	}
	runID, err := insertRun(transaction, run)
	if err != nil {
		return err
	}
	if err := insertSteps(transaction, runID, run.Steps); err != nil {
		return err
	}
	if err := insertLines(transaction, runID, run); err != nil {
		return err
	}
	return transaction.Commit()
}

func deleteRun(transaction *sql.Tx, runName string) error {
	if _, err := transaction.Exec(
		"DELETE FROM steps WHERE run_id IN (SELECT id FROM runs WHERE run_name = ?)", runName); err != nil {
		return err
	}
	if _, err := transaction.Exec(
		"DELETE FROM metric_lines WHERE run_id IN (SELECT id FROM runs WHERE run_name = ?)", runName); err != nil {
		return err
	}
	_, err := transaction.Exec("DELETE FROM runs WHERE run_name = ?", runName)
	return err
}

func insertRun(transaction *sql.Tx, run *Run) (int64, error) {
	configJSON, err := json.Marshal(run.Config)
	if err != nil {
		return 0, err
	}
	envJSON, err := json.Marshal(run.Env)
	if err != nil {
		return 0, err
	}
	result, err := transaction.Exec(
		`INSERT INTO runs (run_name, started_at, lang, scenario, transport, commit_hash, is_dirty, is_valid,
		  has_limit, capacity_clients, server_mem_idle_bytes, config_json, env_json, cpu_model, host_label)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.Env.RunID, run.Env.StartedAt, run.Config.Lang, run.Config.Scenario, run.Config.Transport,
		run.Env.Commit, run.Env.Dirty, run.Valid, run.LimitFound, run.CapacityClients, run.IdleMemBytes, string(configJSON), string(envJSON), run.Env.CPUModel, run.Env.HostLabel)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func insertSteps(transaction *sql.Tx, runID int64, steps []StepSummary) error {
	for _, step := range steps {
		_, err := transaction.Exec(
			`INSERT INTO steps (run_id, step, clients, seconds, rtt_p50_us, rtt_p95_us, rtt_p99_us, rtt_max_us,
			  packets_out, packets_in, loss_rate, errors, disconnects, loadgen_cpu_percent, server_cpu_percent,
			  server_mem_peak_bytes, server_mem_per_client_bytes, server_gc_pause_max_us, is_passed, fail_reasons,
			  desyncs, c2c_p50_us, c2c_p99_us, proc_p50_us, proc_p99_us, server_mem_source,
			  server_bytes_out_per_client_per_sec, server_bytes_in_per_client_per_sec, server_packets_out_per_client_per_sec)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			runID, step.Step, step.Clients, step.Seconds, step.RTTP50Us, step.RTTP95Us, step.RTTP99Us, step.RTTMaxUs,
			step.PacketsOut, step.PacketsIn, step.LossRate, step.Errors, step.Disconnect, step.LoadgenCPU,
			step.Server.CPUPercent, step.Server.MemPeakBytes, step.MemPerClientBytes, step.Server.GCPauseMaxUs, step.Passed,
			strings.Join(step.Reasons, "; "),
			step.Desyncs, step.C2CP50Us(), step.C2CP99Us(), step.RelayProcP50Us, step.RelayProcP99Us, step.Server.MemSource,
			step.ServerBytesOutPerClientPerSec, step.ServerBytesInPerClientPerSec, step.ServerPacketsOutPerClientPerSec)
		if err != nil {
			return err
		}
	}
	return nil
}

func insertLines(transaction *sql.Tx, runID int64, run *Run) error {
	statement, err := transaction.Prepare(
		"INSERT INTO metric_lines (run_id, source, ts_ms, step, line_json) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer statement.Close()
	for _, lines := range [][]metrics.Line{run.LoadLines, run.ServerLines} {
		for _, line := range lines {
			encoded, err := json.Marshal(line)
			if err != nil {
				return err
			}
			if _, err := statement.Exec(runID, line.Source, line.TsMs, line.Step, string(encoded)); err != nil {
				return err
			}
		}
	}
	return nil
}
