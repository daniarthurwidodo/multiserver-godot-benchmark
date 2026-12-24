# AGENTS.md

Instructions for AI agents that work in this repository.

## Project

Seven multiplayer servers (Java, Node.js, Go, Rust, C#, Lua, Python) with the same protocol and the same game rules.
One Go load generator measures them. A Godot 4.8 client (GDScript only) plays each game.
The server language is the only variable. If two servers behave in a different way, the benchmark is wrong.

Read these files first:

1. `Multiplayer server benchmark PRD.md` — scope, acceptance criteria (AC), phases, decisions.
2. `protocol/SPEC.md` — packet format, fixed-point rules, metrics format, scenario files.
3. `protocol/constants.json` and `protocol/vectors/packets.json` — constants and test vectors.

## Layout

| Folder | Content |
| --- | --- |
| `protocol/` | Spec, constants, test vectors, Go codec, `metrics/` (shared metrics code) |
| `servers/go/` | Go reference server. `internal/` has the modules. `boundary/` checks the module rules. |
| `servers/<language>/` | One server for each other language (not built yet) |
| `loadgen/` | Bots, ramp loop, `report/` (summary, Markdown, SQLite), `cmd/bench` (the one command) |
| `scenarios/` | Scenario files (JSON) |
| `e2e/` | Server tests against a fresh Docker container |
| `godot-client/` | Godot project |
| `dashboard/` | React + Vite web report and analysis dashboard |
| `reports/` | Run output (not in git) |

## Commands

| Command | What it does |
| --- | --- |
| `make check` | Format check, `go vet`, unit tests, module boundary check |
| `make build` | Build `bin/bench` and `bin/go-server` |
| `make image` | Build the Go server Docker image |
| `make verify` | Every check in one command: `make check`, the dashboard typecheck, tests and build, a build of all server images, and the E2E suite for every language. Run it on a quiet machine. |
| `make e2e` | Build the image, then run the E2E tests in a fresh container for each test group |
| `make bench SCENARIO=scenarios/echo-udp.json` | Run a scenario and make a report in `reports/` and `reports/benchmark.db` |
| `make baselines PROFILE=dev FILTER=go-` | Write the 42 baseline scenario files (`scenarios/make_baselines.py`: 7 languages, echo UDP, echo WebSocket and room WebSocket, 1 and 4 vCPU) and run each one, one at a time. `FILTER` is a file name prefix. `PROFILE=full` uses 120 s steps. Only the orchestrator runs this. |
| `make build-stats SERVER=go` | Clean image build (`--no-cache`) of one server. Saves the build time and the image size in `reports/benchmark.db` (AC23). Run it on an idle machine. |

Set `E2E_SERVER_BIN=bin/go-server` to run the E2E tests against a local binary without Docker.

If Docker gives a permission error, use Podman: run `make e2e ENGINE=podman` and `make image ENGINE=podman`. In a scenario file, change `docker` to `podman` in `server.command` (`bench` handles both). Do not change the other arguments.

## Logs

Every Go program writes JSON log lines (one JSON object per line). Use `jq` to filter them.

| Where | File | Content |
| --- | --- | --- |
| Server | `reports/<run>/server.log` (container output); stderr when you run `bin/go-server` | Start, config, every rejected packet with the reason (rate limited to 5 lines each second; the field `suppressed_since_last_log` shows how many were dropped) |
| Bench | `reports/<run>/bench.log` and stderr | Run start, server start, each step result with the failed limits, report path, capacity |
| Metrics | `reports/<run>/server.jsonl`, `loadgen.jsonl` | One line each second (see `protocol/SPEC.md` section 4) |
| E2E tests | The test output | When a test fails, the last 40 lines of the server log |

Every line has `time`, `level`, `msg` and `service` (`go-server` or `bench`). Reject lines also have `reason`, `remote` and, when known, `session`, `type` and `bytes`.
Set the server level with `-log-level debug` to see session create and remove events.

How to find the cause of a failed run:

1. Read `reports/<run>/bench.log`. Look for `"level":"ERROR"` and for `step done` lines with `passed:false` and `reasons`.
2. If the server did not start, the error text has the last 25 lines of `server.log`.
3. `jq 'select(.level=="WARN")' reports/<run>/server.log` shows why the server rejected packets.
4. `jq 'select(.errors>0)' reports/<run>/server.jsonl` shows when the errors happened.

For a new language: write logs in the same JSON format with the same field names, so that the same commands work.

## Rules for every change

- Follow the owner's global rules: simple code, no magic numbers or strings, functions of 40 lines or less with 3 parameters or less, nesting of 2 levels or less, every error handled, no console output (use `slog`), comments only for a non-obvious reason.
- All servers use the same protocol, constants and simulation rules. Change `protocol/` first, then every server.
- Keep the module boundaries: `session` uses `transport`; `matchmaking` uses `session` and `match`; `games` uses `match`; only `app` uses all modules. Other languages use the same module names.
- A new game changes only `games/` and `app/` (AC22).
- Dashboard code uses function components and custom hooks only. State and side effects live in `hooks/`. Pure functions live in `logic/`. Components and views hold markup only. No class components.
- Use release builds. Never use a debug build for a benchmark.
- Write documentation in Simplified Technical English: short sentences, active voice, one term for one thing.
- Never commit, push or write a commit message. The user does this.
- Do not install software and do not use `sudo` without approval from the user.

## Orchestration with subagents

The PRD section "Orchestration with subagents" is the source. If this text and the PRD differ, the PRD wins.

### Roles

| Role | Agent type | Writes |
| --- | --- | --- |
| Orchestrator (main agent) | — | Shared files, merges, benchmark runs |
| Scout | `context-gatherer` | Nothing |
| Language developer | `senior-backend-dev` (Node.js), `general-purpose` (others) | `servers/<language>/` only |
| Godot developer | `general-purpose` | `godot-client/` only |
| Test writer | `sdet` | Test files only |
| Reviewer | `reviewer` | Nothing |
| QA | `qa-engineer` | Nothing |

### Rules

1. One subagent owns one folder. Two subagents never edit the same file.
2. Only the orchestrator edits `protocol/`, `scenarios/`, `Makefile`, `go.mod`, the PRD and this file.
3. Go is the reference. Start the other languages after the Go server passes the phase exit check.
4. Run builds, unit tests, E2E tests, reviews and Godot checks in parallel. Never run benchmarks in parallel.
5. Only the orchestrator runs `make bench`. Stop all other heavy jobs during a run.
6. Subagents do not commit, push, install software or use `sudo`. They stop only containers that they started.
7. The orchestrator runs `make check` and `make e2e` after each merge and does not accept a report without that output.
8. A reviewer checks each language folder before the milestone exit check.

### Container names and ports

Each subagent names its containers `mpbench-<language>-<purpose>` and uses its own port block for manual runs. The E2E harness picks free ports by itself.

| Owner | Ports |
| --- | --- |
| Java | 20000–20099 |
| Node.js | 20100–20199 |
| Go | 20200–20299 |
| Rust | 20300–20399 |
| C# | 20400–20499 |
| Lua | 20500–20599 |
| Python | 20600–20699 |
| Godot and QA | 21000–21099 |
| Benchmark runs (orchestrator) | 9000 (UDP) and 9001 (TCP) |

### Prompt template for a language developer

```
Repo: <absolute path>. You own servers/<language>/ only. Do not edit any other path.
Goal: build the <scenario> server in <language> so that it behaves like servers/go.
Read first: protocol/SPEC.md, protocol/constants.json, protocol/vectors/packets.json,
  servers/go/internal (the reference), "Multiplayer server benchmark PRD.md" sections
  "Server stacks", "Modular monolith architecture" and "Gotchas".
Stack: <libraries and concurrency model from the PRD table>.
Modules: app, transport, session, matchmaking, match, games (same names as Go).
Done when: the codec passes all vectors; the E2E tests pass against your Docker image
  (E2E_IMAGE=<image>); the module boundary check passes; the Dockerfile builds a release image.
Do not: commit, install software, use sudo, edit shared files, run benchmarks.
Report (max 30 lines): files added, commands run with their output, differences from the
  Go server, problems that need a decision.
```
