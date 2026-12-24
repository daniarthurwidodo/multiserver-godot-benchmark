-- Report database. The JSON lines files are the source of truth: you can delete this
-- file and build it again with `bench report`. Logical keys (no foreign keys, see PRD):
--   steps.run_id -> runs.id, metric_lines.run_id -> runs.id (checked in the code).
CREATE TABLE IF NOT EXISTS runs (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  run_name         TEXT    NOT NULL,
  started_at       TEXT    NOT NULL,
  lang             TEXT    NOT NULL,
  scenario         TEXT    NOT NULL,
  transport        TEXT    NOT NULL,
  commit_hash      TEXT    NOT NULL,
  is_dirty         INTEGER NOT NULL,
  is_valid         INTEGER NOT NULL,
  has_limit        INTEGER NOT NULL,
  capacity_clients INTEGER NOT NULL,
  config_json      TEXT    NOT NULL,
  env_json         TEXT    NOT NULL,
  created_at       TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at       TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_runs_run_name ON runs (run_name);

CREATE TABLE IF NOT EXISTS steps (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id                INTEGER NOT NULL,
  step                  INTEGER NOT NULL,
  clients               INTEGER NOT NULL,
  seconds               REAL    NOT NULL,
  rtt_p50_us            INTEGER NOT NULL,
  rtt_p95_us            INTEGER NOT NULL,
  rtt_p99_us            INTEGER NOT NULL,
  rtt_max_us            INTEGER NOT NULL,
  packets_out           INTEGER NOT NULL,
  packets_in            INTEGER NOT NULL,
  loss_rate             REAL    NOT NULL,
  errors                INTEGER NOT NULL,
  disconnects           INTEGER NOT NULL,
  loadgen_cpu_percent   REAL    NOT NULL,
  server_cpu_percent    REAL    NOT NULL,
  server_mem_peak_bytes INTEGER NOT NULL,
  server_gc_pause_max_us INTEGER NOT NULL,
  is_passed             INTEGER NOT NULL,
  fail_reasons          TEXT    NOT NULL,
  created_at            TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at            TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_steps_run_id ON steps (run_id);

CREATE TABLE IF NOT EXISTS metric_lines (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id     INTEGER NOT NULL,
  source     TEXT    NOT NULL,
  ts_ms      INTEGER NOT NULL,
  step       INTEGER NOT NULL,
  line_json  TEXT    NOT NULL,
  created_at TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_metric_lines_run_id ON metric_lines (run_id);
