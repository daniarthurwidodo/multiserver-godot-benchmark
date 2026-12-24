import { Histogram } from './histogram.js';

export const SOURCE_SERVER = 'server';
export const FLUSH_INTERVAL_MS = 1000;

/**
 * Gathers the counters and histograms of one server and makes the metrics lines of SPEC section 4.
 * `sampler.sample()` gives CPU, memory and GC values. `writer.write(line)` stores a line.
 */
export class Collector {
  #lang;
  #scenario;
  #sampler;
  #proc = new Histogram();
  #clients = 0;
  #packetsIn = 0;
  #packetsOut = 0;
  #bytesIn = 0;
  #bytesOut = 0;
  #desyncs = 0;
  #errors = 0;
  #disconnects = 0;
  #lastFlushMs = performance.now();
  #writer = null;
  #timer = null;

  constructor({ lang, scenario, sampler }) {
    this.#lang = lang;
    this.#scenario = scenario;
    this.#sampler = sampler;
  }

  addClients(delta) {
    this.#clients += delta;
  }

  addDesync() {
    this.#desyncs += 1;
  }

  addError() {
    this.#errors += 1;
  }

  addDisconnect() {
    this.#disconnects += 1;
  }

  recordProc(micros) {
    this.#proc.record(micros);
  }

  addPacketIn(byteCount) {
    this.#packetsIn += 1;
    this.#bytesIn += byteCount;
  }

  addPacketOut(byteCount) {
    this.#packetsOut += 1;
    this.#bytesOut += byteCount;
  }

  /** Returns the values since the previous flush and resets them. */
  flush() {
    const nowMs = performance.now();
    const sample = this.#sampler.sample();
    const line = {
      ts_ms: Date.now(),
      interval_ms: Math.round(nowMs - this.#lastFlushMs),
      source: SOURCE_SERVER,
      lang: this.#lang,
      scenario: this.#scenario,
      clients: this.#clients,
      packets_in: this.#packetsIn,
      packets_out: this.#packetsOut,
      bytes_in: this.#bytesIn,
      bytes_out: this.#bytesOut,
      fanout_in: 0,
      desyncs: this.#desyncs,
      errors: this.#errors,
      disconnects: this.#disconnects,
      cpu_usec: sample.cpuUsec,
      mem_bytes: sample.memBytes,
      mem_source: sample.memSource,
      heap_bytes: sample.heapBytes,
      gc_count: sample.gcCount,
      gc_pause_max_us: sample.gcPauseMaxUs,
      gc_pause_total_us: sample.gcPauseTotalUs,
    };
    const proc = this.#proc.drain();
    if (proc !== null) line.proc_us = proc;
    this.#resetCounters();
    this.#lastFlushMs = nowMs;
    return line;
  }

  #resetCounters() {
    this.#packetsIn = 0;
    this.#packetsOut = 0;
    this.#bytesIn = 0;
    this.#bytesOut = 0;
    this.#desyncs = 0;
    this.#errors = 0;
    this.#disconnects = 0;
  }

  /** Writes one line each second until `stop`. */
  start(writer) {
    this.#writer = writer;
    this.#timer = setInterval(() => writer.write(this.flush()), FLUSH_INTERVAL_MS);
  }

  /** Stops the timer, writes the last line and releases the sampler. */
  stop() {
    clearInterval(this.#timer);
    this.#writer.write(this.flush());
    this.#sampler.stop();
  }
}
