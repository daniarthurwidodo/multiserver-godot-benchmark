const LEVEL_RANKS = Object.freeze({ debug: 10, info: 20, warn: 30, error: 40 });
const MAX_LOGS_PER_WINDOW = 5;
const LOG_WINDOW_MS = 1000;

/**
 * Makes a logger that writes one JSON object per line. Every line has time, level, msg and service.
 * @param {{ service: string, level: string, output?: { write(text: string): unknown } }} options
 */
export function createLogger({ service, level, output = process.stderr }) {
  const minimumRank = LEVEL_RANKS[level];
  if (minimumRank === undefined) throw new Error(`log level "${level}" is not debug, info, warn or error`);
  const write = (name, message, fields) => {
    if (LEVEL_RANKS[name] < minimumRank) return;
    const time = new Date().toISOString();
    output.write(`${JSON.stringify({ time, level: name.toUpperCase(), msg: message, service, ...fields })}\n`);
  };
  return Object.freeze({
    debug: (message, fields) => write('debug', message, fields),
    info: (message, fields) => write('info', message, fields),
    warn: (message, fields) => write('warn', message, fields),
    error: (message, fields) => write('error', message, fields),
  });
}

/**
 * Lets a hot path log a repeated problem without slowing down or filling the disk.
 * It passes 5 lines each second. The next line that passes tells how many it dropped.
 */
export class WarnLimiter {
  #logger;
  #now;
  #windowStart = -Infinity;
  #used = 0;
  #suppressed = 0;

  constructor(logger, now = () => performance.now()) {
    this.#logger = logger;
    this.#now = now;
  }

  warn(message, fields) {
    const now = this.#now();
    if (now - this.#windowStart >= LOG_WINDOW_MS) {
      this.#windowStart = now;
      this.#used = 0;
    }
    if (this.#used >= MAX_LOGS_PER_WINDOW) {
      this.#suppressed += 1;
      return;
    }
    this.#used += 1;
    const extra = this.#suppressed > 0 ? { suppressed_since_last_log: this.#suppressed } : undefined;
    this.#suppressed = 0;
    this.#logger.warn(message, { ...fields, ...extra });
  }
}
