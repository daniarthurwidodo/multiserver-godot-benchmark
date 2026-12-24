-- Down steps for the migrations in migrations.go. Run the block of version N to go back to N-1.
-- Run them by hand: the program only migrates up. SQLite 3.35 or newer is needed for DROP COLUMN.

-- version 6 -> 5
ALTER TABLE steps DROP COLUMN server_packets_out_per_client_per_sec;
ALTER TABLE runs DROP COLUMN host_label;
ALTER TABLE runs DROP COLUMN cpu_model;
PRAGMA user_version = 5;

-- version 5 -> 4
ALTER TABLE steps DROP COLUMN server_bytes_in_per_client_per_sec;
ALTER TABLE steps DROP COLUMN server_bytes_out_per_client_per_sec;
PRAGMA user_version = 4;

-- version 4 -> 3
ALTER TABLE steps DROP COLUMN server_mem_source;
PRAGMA user_version = 3;

-- version 3 -> 2
ALTER TABLE steps DROP COLUMN proc_p99_us;
ALTER TABLE steps DROP COLUMN proc_p50_us;
ALTER TABLE steps DROP COLUMN c2c_p99_us;
ALTER TABLE steps DROP COLUMN c2c_p50_us;
ALTER TABLE steps DROP COLUMN desyncs;
PRAGMA user_version = 2;

-- version 2 -> 1
DROP TABLE builds;
PRAGMA user_version = 1;

-- version 1 -> 0
ALTER TABLE steps DROP COLUMN server_mem_per_client_bytes;
ALTER TABLE runs DROP COLUMN server_mem_idle_bytes;
PRAGMA user_version = 0;
