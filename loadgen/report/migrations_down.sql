-- Down steps for the migrations in migrations.go. Run the block of version N to go back to N-1.
-- Run them by hand: the program only migrates up. SQLite 3.35 or newer is needed for DROP COLUMN.

-- version 2 -> 1
DROP TABLE builds;
PRAGMA user_version = 1;

-- version 1 -> 0
ALTER TABLE steps DROP COLUMN server_mem_per_client_bytes;
ALTER TABLE runs DROP COLUMN server_mem_idle_bytes;
PRAGMA user_version = 0;
