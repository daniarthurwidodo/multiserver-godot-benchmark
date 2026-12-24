// Writes public/data/progress.json for about 60 s so that you can see the progress panel.
// Then it writes a finished state. Do not run it during a real bench: bench writes the same file.
import { existsSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const DEMO_SECONDS = 60;
const STEP_SECONDS = 10;
const STEPS_PLANNED = 25;
const CLIENTS_PER_STEP = 100;
const MAX_CLIENTS = CLIENTS_PER_STEP * STEPS_PLANNED;
const TICK_MS = 1000;
const LIVE_WRITER_MAX_AGE_MS = 15_000;
const FINAL_CAPACITY = 500;

const defaultPath = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "data", "progress.json");
const progressPath = process.env.PROGRESS_FILE ?? defaultPath;
const startedAt = new Date().toISOString();

function refuseWhenAnotherWriterIsLive() {
  if (!existsSync(progressPath)) return;
  try {
    const current = JSON.parse(readFileSync(progressPath, "utf8"));
    const isLive = current.state === "running" && Date.now() - Date.parse(current.updated_at) < LIVE_WRITER_MAX_AGE_MS;
    if (!isLive) return;
  } catch {
    // An unreadable file has no live writer.
    return;
  }
  process.stderr.write(`${progressPath} is written by a live run. Stop that run first.\n`);
  process.exit(1);
}

function buildProgress(elapsedSeconds, state) {
  const step = Math.min(STEPS_PLANNED, 1 + Math.floor(elapsedSeconds / STEP_SECONDS));
  return {
    updated_at: new Date().toISOString(),
    state,
    run_name: "go-echo-udp-4vcpu-demo",
    lang: "go", scenario: "echo", transport: "udp", vcpu: 4,
    started_at: startedAt,
    step, steps_planned: STEPS_PLANNED,
    clients: step * CLIENTS_PER_STEP, max_clients: MAX_CLIENTS,
    step_elapsed_seconds: elapsedSeconds % STEP_SECONDS, step_seconds: STEP_SECONDS,
    elapsed_seconds: elapsedSeconds,
    last_p99_us: 2000 + step * 900, errors: 0,
    server_mem_bytes: (40 + step * 3) * 1024 * 1024,
    capacity_clients: state === "finished" ? FINAL_CAPACITY : 0,
    message: "",
    queue: { index: 1, total: 1 },
  };
}

// Write to a temporary file and rename, so that the browser never reads half a file.
function writeProgress(progress) {
  const temporaryPath = `${progressPath}.tmp`;
  writeFileSync(temporaryPath, JSON.stringify(progress));
  renameSync(temporaryPath, progressPath);
}

refuseWhenAnotherWriterIsLive();
for (let elapsed = 0; elapsed < DEMO_SECONDS; elapsed += 1) {
  writeProgress(buildProgress(elapsed, "running"));
  await new Promise((resolve) => setTimeout(resolve, TICK_MS));
}
writeProgress(buildProgress(DEMO_SECONDS, "finished"));
process.stdout.write(`Demo finished. The panel shows "finished" for 10 minutes. Remove ${progressPath} to clear it.\n`);
