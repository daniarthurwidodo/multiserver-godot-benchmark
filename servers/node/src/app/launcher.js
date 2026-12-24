import { spawn } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';
import { parseAddress } from '../transport/address.js';

const HEALTH_POLL_MS = 100;
const HEALTH_TIMEOUT_MS = 30_000;
const HEALTH_REQUEST_TIMEOUT_MS = 1000;
const STOP_TIMEOUT_MS = 5000;
const HTTP_OK = 200;
const EXIT_OK = 0;
const EXIT_FAILURE = 1;
const LOCAL_HOST = '127.0.0.1';
const ANY_HOSTS = ['', '0.0.0.0'];
const SIGNAL_TERM = 'SIGTERM';
const SIGNAL_KILL = 'SIGKILL';

function joinAddress({ host, port }) {
  return `${host.includes(':') ? `[${host}]` : host}:${port}`;
}

function shiftAddress(address, offset) {
  const { host, port } = parseAddress(address);
  if (port === 0) throw new Error(`address "${address}" has port 0: use fixed ports with -processes`);
  if (port + offset > 65535) throw new Error(`address "${address}" plus ${offset} is above port 65535`);
  return joinAddress({ host, port: port + offset });
}

/**
 * The arguments of worker `index`: ports and metrics file move by the index. Other flags stay the same.
 * @param {{ config: object, index: number }} options
 * @returns {string[]}
 */
export function workerArgs({ config, index }) {
  return [
    '-lang', config.lang,
    '-scenario', config.scenario,
    '-udp', shiftAddress(config.udpAddress, index),
    '-ws', shiftAddress(config.wsAddress, index),
    '-metrics', `${config.metricsPath}.${index}`,
    '-log-level', config.logLevel,
    '-processes', '1',
  ];
}

/** The /healthz address of worker `index`, as the launcher reaches it on this machine. */
export function healthUrl({ config, index }) {
  const { host, port } = parseAddress(config.wsAddress);
  const target = ANY_HOSTS.includes(host) || host === '::' ? LOCAL_HOST : host;
  return `http://${joinAddress({ host: target, port: port + index })}/healthz`;
}

/** Starts a worker: the same program and script, with `args`. The worker shares stderr. */
export function createProcessSpawner(scriptPath) {
  return (args) => spawn(process.execPath, [scriptPath, ...args], { stdio: ['ignore', 'inherit', 'inherit'] });
}

export async function checkHealth(url) {
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(HEALTH_REQUEST_TIMEOUT_MS) });
    return response.status === HTTP_OK;
  } catch {
    return false;
  }
}

/**
 * Starts `config.processes` workers and keeps them running. It does no network work itself.
 * `spawnWorker(args)` returns a child with `kill(signal)` and the event `exit(code, signal)`.
 * `run` returns the exit code of the launcher.
 */
export class Launcher {
  #config;
  #logger;
  #spawnWorker;
  #isHealthy;
  #timing;
  #workers = [];
  #isStopping = false;
  #finish;
  #finished = new Promise((resolve) => {
    this.#finish = resolve;
  });

  /**
   * @param {{ config: object, logger: object, spawnWorker: Function, isHealthy?: Function, timing?: object }} options
   */
  constructor({ config, logger, spawnWorker, isHealthy = checkHealth, timing = {} }) {
    this.#config = config;
    this.#logger = logger;
    this.#spawnWorker = spawnWorker;
    this.#isHealthy = isHealthy;
    this.#timing = { healthPollMs: HEALTH_POLL_MS, healthTimeoutMs: HEALTH_TIMEOUT_MS, stopTimeoutMs: STOP_TIMEOUT_MS, ...timing };
  }

  /** @returns {Promise<number>} 0 after a requested stop, 1 after a failure */
  async run() {
    try {
      await this.#startWorkers();
    } catch (error) {
      await this.#fail(error.message, {});
    }
    return this.#finished;
  }

  /** Stops all workers. Call it on SIGTERM and SIGINT. */
  async shutdown() {
    if (this.#isStopping) return;
    this.#isStopping = true;
    await this.#stopWorkers();
    this.#finish(EXIT_OK);
  }

  async #startWorkers() {
    const last = this.#config.processes - 1;
    for (let index = last; index >= 1; index -= 1) {
      this.#startWorker(index);
      await this.#waitHealthy(index);
    }
    this.#startWorker(0);
    this.#logger.info('workers started', { processes: this.#config.processes });
  }

  #startWorker(index) {
    const child = this.#spawnWorker(workerArgs({ config: this.#config, index }));
    const exited = new Promise((resolve) => {
      child.once('exit', (code, signal) => {
        worker.hasExited = true;
        resolve();
        this.#onExit({ index, code, signal });
      });
    });
    const worker = { index, child, exited, hasExited: false };
    this.#workers.push(worker);
  }

  #onExit({ index, code, signal }) {
    if (this.#isStopping) return;
    const cause = signal === null ? '' : ` (signal ${signal})`;
    this.#fail(`worker ${index} exited with code ${code}${cause}`, { worker: index, code, signal });
  }

  async #waitHealthy(index) {
    const url = healthUrl({ config: this.#config, index });
    const deadline = Date.now() + this.#timing.healthTimeoutMs;
    while (!this.#isStopping) {
      if (await this.#isHealthy(url)) return;
      if (Date.now() >= deadline) throw new Error(`worker ${index} did not answer ${url} in time`);
      await sleep(this.#timing.healthPollMs);
    }
    throw new Error('stopped before all workers were ready');
  }

  async #fail(message, fields) {
    if (this.#isStopping) return;
    this.#isStopping = true;
    this.#logger.error(message, fields);
    await this.#stopWorkers();
    this.#finish(EXIT_FAILURE);
  }

  async #stopWorkers() {
    const running = this.#workers.filter((worker) => !worker.hasExited);
    for (const worker of running) worker.child.kill(SIGNAL_TERM);
    const killLeft = () => running.filter((worker) => !worker.hasExited).forEach((worker) => worker.child.kill(SIGNAL_KILL));
    const timer = setTimeout(killLeft, this.#timing.stopTimeoutMs);
    await Promise.all(running.map((worker) => worker.exited));
    clearTimeout(timer);
  }
}
