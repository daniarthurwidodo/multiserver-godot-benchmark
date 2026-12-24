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
