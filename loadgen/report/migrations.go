package report

import (
	"database/sql"
	"fmt"
)

// migrations holds the up steps of the report database. schema.sql is version 0.
// Step N moves the database from version N-1 to version N. PRAGMA user_version holds the version.
// The matching down steps are in migrations_down.sql.
var migrations = [][]string{
	{ // version 1: memory metrics (AC15). 0 means "not measured" for rows made before this version.
		"ALTER TABLE runs ADD COLUMN server_mem_idle_bytes INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN server_mem_per_client_bytes INTEGER NOT NULL DEFAULT 0",
	},
	{ // version 2: build time and image size of each server (AC23)
		`CREATE TABLE IF NOT EXISTS builds (
		  id            INTEGER PRIMARY KEY AUTOINCREMENT,
		  lang          TEXT    NOT NULL,
		  built_at      TEXT    NOT NULL,
		  commit_hash   TEXT    NOT NULL,
		  is_dirty      INTEGER NOT NULL,
		  build_seconds REAL    NOT NULL,
		  image_bytes   INTEGER NOT NULL,
		  engine        TEXT    NOT NULL,
		  os            TEXT    NOT NULL,
		  arch          TEXT    NOT NULL,
		  cpu_count     INTEGER NOT NULL,
		  created_at    TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP,
		  updated_at    TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		"CREATE INDEX IF NOT EXISTS idx_builds_lang ON builds (lang)",
	},
	{ // version 3: fighting metrics. 0 means "not measured" (other scenarios and older rows).
		"ALTER TABLE steps ADD COLUMN desyncs INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN c2c_p50_us INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN c2c_p99_us INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN proc_p50_us INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN proc_p99_us INTEGER NOT NULL DEFAULT 0",
	},
	{ // version 4: where the server memory number comes from (cgroup or process). "" means unknown.
		"ALTER TABLE steps ADD COLUMN server_mem_source TEXT NOT NULL DEFAULT ''",
	},
	{ // version 5: server traffic for each client, to estimate the bandwidth cost. 0 means unknown.
		"ALTER TABLE steps ADD COLUMN server_bytes_out_per_client_per_sec REAL NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN server_bytes_in_per_client_per_sec REAL NOT NULL DEFAULT 0",
	},
	{ // version 6: the hardware of a run ("" means unknown) and the server packets for each client (0 means unknown).
		"ALTER TABLE steps ADD COLUMN server_packets_out_per_client_per_sec REAL NOT NULL DEFAULT 0",
		"ALTER TABLE runs ADD COLUMN cpu_model TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE runs ADD COLUMN host_label TEXT NOT NULL DEFAULT ''",
	},
}

// migrate runs every step above the version of the database, in one transaction.
func migrate(database *sql.DB) error {
	transaction, err := database.Begin()
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	var version int
	if err := transaction.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for index := version; index < len(migrations); index++ {
		for _, statement := range migrations[index] {
			if _, err := transaction.Exec(statement); err != nil {
				return fmt.Errorf("migrate to version %d: %w", index+1, err)
			}
		}
	}
	if version < len(migrations) {
		if _, err := transaction.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
			return fmt.Errorf("write schema version: %w", err)
		}
	}
	return transaction.Commit()
}

// prepareDatabase creates the tables when they are missing and brings an older database up to date.
func prepareDatabase(database *sql.DB) error {
	if _, err := database.Exec(schemaSQL); err != nil {
		return err
	}
	return migrate(database)
}

// openPrepared opens the report database and makes it ready for writes.
func openPrepared(dbPath string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	if err := prepareDatabase(database); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}
