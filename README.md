# Multiplayer server benchmark

This repository measures seven multiplayer servers: Java, Node.js, Go, Rust, C#, Lua and Python.
All servers use the same protocol and the same game rules. The server language is the only variable.
One Go load generator adds bots until a server passes its limits. The result is the capacity of the server.
A Godot 4.8 client (GDScript only) plays each game on native and web.

## Status

Milestone M1 is done for Go: protocol, Go echo server, load generator, reports and a Godot check.
The other six languages start after M1. See "Tasks and status" in the PRD.

Results from a Mac are for development only. A valid benchmark needs Linux, release builds and a clean git tree.

## Requirements

- Go 1.27 or newer
- Docker (or Podman)
- Node.js, tested with version 26 (dashboard only)
- Godot 4.8, non-mono build (client only)

## Quick start

1. Run `make check`. It checks format, runs `go vet`, unit tests and the module boundary check.
2. Run `make e2e`. It builds the Go server image and tests it in a fresh container.
3. Run `make bench SCENARIO=scenarios/echo-udp-smoke.json`. It runs a short ramp and writes a report.
4. Open `reports/<run>/report.md`. The run is also stored in `reports/benchmark.db`.

To run every check (Go checks, dashboard checks, all seven server images and their E2E tests), run `make verify`.

If Docker gives a permission error, add `ENGINE=podman` to `make e2e` and `make image`.
In a scenario file, change `docker` to `podman` in `server.command`.

## Dashboard

1. Run `make dashboard-data`. It writes `dashboard/public/data/runs.json` from `reports/benchmark.db`.
2. Run `make dashboard`. Open the URL that Vite prints.
3. While `make baselines` or `bench run` runs, the dashboard shows the progress of the current run. This needs `make dashboard` (the dev server), not `npm run preview`.

The dashboard leaves out runs that are invalid, dirty or not from Linux. A checkbox shows them.
See `dashboard/README.md` for fake sample data.

## Godot client

See `godot-client/README.md`. Use the non-mono editor. The mono editor needs .NET 10 and cannot export for the web.

## Layout

| Folder | Content |
| --- | --- |
| `protocol/` | Spec, constants, test vectors, Go codec, shared metrics code |
| `servers/<language>/` | One server for each language (only Go exists now) |
| `loadgen/` | Bots, ramp loop, reports and the `bench` command |
| `scenarios/` | Scenario files (JSON) |
| `e2e/` | Server tests against a fresh container |
| `godot-client/` | Godot project |
| `dashboard/` | React and Vite report dashboard |
| `reports/` | Run output (not in git) |

## Documents

- `Multiplayer server benchmark PRD.md`: scope, acceptance criteria, phases, task status and findings.
- `protocol/SPEC.md`: packet format, fixed-point rules, metrics format, scenario files.
- `AGENTS.md`: rules for AI agents and the orchestration of subagents.

## Logs

Every Go program writes JSON log lines. Use `jq` to filter them.

- `reports/<run>/bench.log`: run start, server start, each step result, capacity.
- `reports/<run>/server.log`: server output, with the reason for each rejected packet.
- `reports/<run>/server.jsonl` and `loadgen.jsonl`: one metrics line each second.

Start with `jq 'select(.level=="ERROR")' reports/<run>/bench.log`. See `AGENTS.md` for more steps.

## Rules

Do not commit benchmark results from a Mac. Use release builds only. Change `protocol/` first, then every server.
