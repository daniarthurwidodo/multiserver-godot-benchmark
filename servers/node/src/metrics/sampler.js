import { readFileSync } from 'node:fs';
import { PerformanceObserver } from 'node:perf_hooks';
import path from 'node:path';

const CGROUP_DIR = '/sys/fs/cgroup';
const CGROUP_CPU_FILE = 'cpu.stat';
const CGROUP_MEMORY_FILE = 'memory.current';
const CGROUP_CPU_KEY = 'usage_usec';
export const MEM_SOURCE_CGROUP = 'cgroup';
export const MEM_SOURCE_PROCESS = 'process';
const MICROS_PER_MS = 1000;
const GC_ENTRY_TYPE = 'gc';

/** Collects the GC pauses of one interval. */
class GcTracker {
  #observer;
  #count = 0;
  #maxUs = 0;
  #totalUs = 0;

  constructor() {
    this.#observer = new PerformanceObserver((list) => this.#add(list.getEntries()));
    this.#observer.observe({ entryTypes: [GC_ENTRY_TYPE] });
  }

  #add(entries) {
    for (const entry of entries) {
      const pauseUs = Math.round(entry.duration * MICROS_PER_MS);
      this.#count += 1;
      this.#totalUs += pauseUs;
      this.#maxUs = Math.max(this.#maxUs, pauseUs);
    }
  }

  drain() {
    this.#add(this.#observer.takeRecords());
    const interval = { count: this.#count, maxUs: this.#maxUs, totalUs: this.#totalUs };
    this.#count = 0;
    this.#maxUs = 0;
    this.#totalUs = 0;
    return interval;
  }

  stop() {
    this.#observer.disconnect();
  }
}

function readCgroupNumber(filePath) {
  try {
    const value = Number(readFileSync(filePath, 'utf8').trim());
    return Number.isFinite(value) ? value : undefined;
  } catch {
    return undefined;
  }
}

function readCgroupCpuUsec(directory) {
  try {
    const lines = readFileSync(path.join(directory, CGROUP_CPU_FILE), 'utf8').split('\n');
    const line = lines.find((text) => text.startsWith(`${CGROUP_CPU_KEY} `));
    return line === undefined ? undefined : Number(line.slice(CGROUP_CPU_KEY.length + 1));
  } catch {
    return undefined;
  }
}

function deltaOrZero(current, previous) {
  return current < previous ? 0 : current - previous;
}

/**
 * Reads CPU, memory and GC values. CPU and GC are values of the interval since the previous call.
 * Inside a container the cgroup files give CPU and memory. Outside, the process gives them.
 */
export class ProcessSampler {
  #cgroupDir;
  #gc = new GcTracker();
  #lastCpuUsec = 0;

  constructor(cgroupDir = CGROUP_DIR) {
    this.#cgroupDir = cgroupDir;
    this.#lastCpuUsec = this.#readCpuUsec();
  }

  #readCpuUsec() {
    const cgroupUsec = readCgroupCpuUsec(this.#cgroupDir);
    if (cgroupUsec !== undefined) return cgroupUsec;
    const usage = process.cpuUsage();
    return usage.user + usage.system;
  }

  #readMemory(processMemory) {
    const cgroupBytes = readCgroupNumber(path.join(this.#cgroupDir, CGROUP_MEMORY_FILE));
    if (cgroupBytes !== undefined) return { memBytes: cgroupBytes, memSource: MEM_SOURCE_CGROUP };
    return { memBytes: processMemory.rss, memSource: MEM_SOURCE_PROCESS };
  }

  sample() {
    const totalCpuUsec = this.#readCpuUsec();
    const cpuUsec = deltaOrZero(totalCpuUsec, this.#lastCpuUsec);
    this.#lastCpuUsec = totalCpuUsec;
    const processMemory = process.memoryUsage();
    const gc = this.#gc.drain();
    return {
      cpuUsec,
      ...this.#readMemory(processMemory),
      heapBytes: processMemory.heapUsed,
      gcCount: gc.count,
      gcPauseMaxUs: gc.maxUs,
      gcPauseTotalUs: gc.totalUs,
    };
  }

  stop() {
    this.#gc.stop();
  }
}
