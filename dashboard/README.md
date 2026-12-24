# Benchmark dashboard

A static web report for the multiplayer server benchmark. It shows capacity, latency, CPU, memory, GC pauses and memory over time for each language.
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
| `npm run sample-data` | Write deterministic fake data (`"sample": true`). It overwrites `public/data/runs.json`. |
| `npm run progress-demo` | Write a fake `progress.json` for about 60 s, then a finished state |

## Views

- `#/` Overview: median capacity for each language, with flags.
- `#/compare` Compare: one line for each language for p99 RTT, CPU, memory, GC pause and loss.
- `#/cost` Cost: provider prices, cost to host 1,000 players, cost of the benchmark. It shows only when `prices.json` exists.
- `#/run/<run_name>` Run detail: memory (RAM) block, step table and timeline charts.

By default, the capacity views exclude runs that are invalid, dirty or not from Linux. A checkbox includes them. The views always show how many runs they exclude.

## Data contract

The JSON schema is the TypeScript types in `src/data/types.ts`. Names match the SQL columns of `reports/benchmark.db`.
The app checks the file when it loads. A wrong field gives an error that names the field, for example `runs[3].steps[2].rtt_p99_us must be a finite number`.
Rates (`loss_rate`, `error_rate`) are fractions: `0.01` means 1 %.

The top-level `builds` array is optional (AC23). An old file without it still loads. Each item has these fields:
`lang`, `built_at` (RFC 3339), `commit`, `dirty`, `build_seconds`, `image_bytes`, `engine` (`docker` or `podman`) and `host` (`os`, `arch`, `cpu_count`).
Put the newest build first within each language. A language can have many builds. The Overview shows the latest build of each language and the number of builds. It does not filter builds by scenario, transport or CPU size.

## Memory (RAM)

These fields are optional. An old file without them still loads and the dashboard shows "n/a". A value of 0 also means unknown. The dashboard never shows unknown memory as 0.

- Run: `server_mem_idle_bytes`.
- Step: `server_mem_peak_bytes`, `server_mem_per_client_bytes` and `mem_source` (`cgroup`, `process` or an empty string).
- `progress.json`: `server_mem_bytes`.

The run page shows idle memory, peak memory and memory per client at the capacity step. A `process` source shows the note "Process memory, not a container value." The Overview and Compare views have two bar charts at capacity: RAM per client (KiB) and server RAM (MiB). Each has a log-scale checkbox. A language with no data shows "(n/a)" and has no bar.

## Cost

The Cost page reads `public/data/prices.json`. The owner edits this file by hand. Prices are estimates from third-party lists, not quotes. Each provider has `status`: `third-party`, `estimate` or `unknown`. Use `null` for a price that you do not know. The page then shows "price not set" or "n/a", never 0.

To set the Tencent price:

1. Open the Tencent price calculator for the instance in the file (`C6.LARGE8`).
2. Set `hourly_usd` and `monthly_usd` for the provider with `"id": "tencent"`.
3. Change `status` to `third-party` or `estimate`, and update `source_url` and `note`.
4. Change `updated_at`. Reload the page.

Without `prices.json`, the Cost page and the Cost link are hidden and no error shows. A file with a wrong field shows an error that names the field.

How the numbers are built:

- Cost for 1,000 players = `monthly_usd` / (capacity / 1000). Capacity is the best valid 4 vCPU, UDP, echo run of the language. Echo is the one scenario that every language runs. Invalid, dirty and non-Linux runs are not used.
- Benchmark cost = `machines` x `hourly_usd` x (hours + `setup_hours`), for the low, mid and high hours in `benchmark_plan`.
- The run page shows the cost for 1,000 players when the run is 4 vCPU.

## Live run progress

While `bench run` works, it writes `public/data/progress.json` each second. The dashboard polls this file every 2 s and shows a "Run in progress" panel above every view.
The panel has four states:

- **running**: the file is less than 15 s old.
- **stale**: the state is `running`, but the file is older than 15 s. The run may have stopped.
- **finished** and **failed**: the panel shows for 10 minutes after the last update.
- No file, or a file that does not validate: no panel and no error banner. The app keeps polling.

When the run name changes, or a run finishes, the app fetches `runs.json` again. The new run shows without a page reload, after `make dashboard-data` has written the new file.

Live updates need the dev server (`npm run dev`). `npm run preview` serves a copy that `npm run build` made, so it does not show new files.

To try the panel, run `npm run progress-demo`. Do not run it during a real bench: the script refuses to start when a running file is less than 15 s old. `public/data/progress.sample.json` shows the format. `progress.json` is git-ignored.

The contract is `RunProgress` in `src/data/types.ts`. The fields `capacity_clients`, `message` and `queue` may be left out.

## Real data

`make dashboard-data` will run a Go export of `reports/benchmark.db`. It writes `dashboard/public/data/runs.json` and replaces the sample file. The orchestrator adds this target to the Makefile.
Set `"sample": false` in the real file. The app shows a `SAMPLE DATA` banner only when `sample` is `true`.

## Layers

- `src/data`: fetch, types, validation.
- `src/logic`: pure functions (median, flags, units, series). No React.
- `src/hooks`: state and memoised view models.
- `src/components`, `src/views`: presentation only.
