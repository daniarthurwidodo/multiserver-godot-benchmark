# Benchmark dashboard

A static web report for the multiplayer server benchmark. It shows capacity, latency, CPU, memory, GC pauses and 1-hour stability charts for each language.
The app has no backend. It reads one file: `public/data/runs.json`.

## Start

1. Run `npm install` in this folder.
2. Run `npm run sample-data` to write fake data to `public/data/runs.json`.
3. Run `npm run dev`. Open the URL that Vite prints.

| Command | What it does |
| --- | --- |
| `npm run dev` | Start the dev server |
| `npm run build` | Check types and build to `dist/` |
| `npm run preview` | Serve `dist/` |
| `npm run typecheck` | Run `tsc --noEmit` |
| `npm test` | Run the logic tests (vitest) |
| `npm run sample-data` | Write deterministic fake data (`"sample": true`) |

## Views

- `#/` Overview: median capacity for each language, with flags.
- `#/compare` Compare: one line for each language for p99 RTT, CPU, memory, GC pause and loss.
- `#/run/<run_name>` Run detail: step table and timeline charts.

By default, the capacity views exclude runs that are invalid, dirty or not from Linux. A checkbox includes them. The views always show how many runs they exclude.
A run with only long steps (1 hour or more) is a stability run. The Overview lists it apart. The run page checks AC13 (memory) for it.

## Data contract

The JSON schema is the TypeScript types in `src/data/types.ts`. Names match the SQL columns of `reports/benchmark.db`.
The app checks the file when it loads. A wrong field gives an error that names the field, for example `runs[3].steps[2].rtt_p99_us must be a finite number`.
Rates (`loss_rate`, `error_rate`) are fractions: `0.01` means 1 %.

The top-level `builds` array is optional (AC23). An old file without it still loads. Each item has these fields:
`lang`, `built_at` (RFC 3339), `commit`, `dirty`, `build_seconds`, `image_bytes`, `engine` (`docker` or `podman`) and `host` (`os`, `arch`, `cpu_count`).
Put the newest build first within each language. A language can have many builds. The Overview shows the latest build of each language and the number of builds. It does not filter builds by scenario, transport or CPU size.

## Real data

`make dashboard-data` will run a Go export of `reports/benchmark.db`. It writes `dashboard/public/data/runs.json` and replaces the sample file. The orchestrator adds this target to the Makefile.
Set `"sample": false` in the real file. The app shows a `SAMPLE DATA` banner only when `sample` is `true`.

## Layers

- `src/data`: fetch, types, validation.
- `src/logic`: pure functions (median, flags, units, series). No React.
- `src/hooks`: state and memoised view models.
- `src/components`, `src/views`: presentation only.
