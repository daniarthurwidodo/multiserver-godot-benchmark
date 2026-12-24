import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { Collector } from '../../src/metrics/collector.js';
import { MEM_SOURCE_CGROUP, MEM_SOURCE_PROCESS, ProcessSampler } from '../../src/metrics/sampler.js';

const FAKE_SAMPLE = {
  cpuUsec: 11, memBytes: 22, memSource: 'cgroup', heapBytes: 33, gcCount: 4, gcPauseMaxUs: 55, gcPauseTotalUs: 66,
};
const EXPECTED_FIELDS = [
  'ts_ms', 'interval_ms', 'source', 'lang', 'scenario', 'clients', 'packets_in', 'packets_out', 'bytes_in',
  'bytes_out', 'fanout_in', 'desyncs', 'errors', 'disconnects', 'cpu_usec', 'mem_bytes', 'mem_source', 'heap_bytes',
  'gc_count', 'gc_pause_max_us', 'gc_pause_total_us',
];

function makeCollector() {
  const sampler = { sample: () => FAKE_SAMPLE, stop() {} };
  return new Collector({ lang: 'node', scenario: 'room', sampler });
}

test('flush makes a line with the fields of SPEC section 4', () => {
  const collector = makeCollector();
  collector.addClients(2);
  collector.addPacketIn(100);
  collector.addPacketIn(50);
  collector.addPacketOut(70);
  collector.addError();
  collector.addDesync();
  collector.addDisconnect();
  const line = collector.flush();
  assert.deepEqual(Object.keys(line), EXPECTED_FIELDS);
  assert.equal(line.source, 'server');
  assert.equal(line.lang, 'node');
  assert.equal(line.scenario, 'room');
  assert.equal(line.clients, 2);
  assert.equal(line.packets_in, 2);
  assert.equal(line.bytes_in, 150);
  assert.equal(line.packets_out, 1);
  assert.equal(line.bytes_out, 70);
  assert.equal(line.errors, 1);
  assert.equal(line.desyncs, 1);
  assert.equal(line.disconnects, 1);
  assert.equal(line.cpu_usec, 11);
  assert.equal(line.mem_bytes, 22);
  assert.equal(line.heap_bytes, 33);
  assert.equal(line.gc_pause_total_us, 66);
});

test('flush resets the counters and keeps the clients gauge', () => {
  const collector = makeCollector();
  collector.addClients(3);
  collector.addPacketIn(10);
  collector.addError();
  collector.addDesync();
  collector.flush();
  const line = collector.flush();
  assert.equal(line.clients, 3);
  assert.equal(line.packets_in, 0);
  assert.equal(line.errors, 0);
  assert.equal(line.desyncs, 0);
});

test('proc_us appears only when the interval has values', () => {
  const collector = makeCollector();
  collector.recordProc(7);
  collector.recordProc(7);
  assert.deepEqual(collector.flush().proc_us, { max: 7, b: [[7, 2]] });
  assert.equal('proc_us' in collector.flush(), false);
});

test('start writes a line each second and stop writes the last line', async () => {
  const lines = [];
  const collector = makeCollector();
  collector.start({ write: (line) => lines.push(line) });
  await new Promise((resolve) => setTimeout(resolve, 1100));
  assert.equal(lines.length, 1);
  collector.stop();
  assert.equal(lines.length, 2);
});

test('sampler reads cgroup memory and CPU when the files exist', () => {
  const directory = mkdtempSync(path.join(tmpdir(), 'cgroup-'));
  writeFileSync(path.join(directory, 'memory.current'), '123456\n');
  writeFileSync(path.join(directory, 'cpu.stat'), 'usage_usec 1000\nuser_usec 600\nsystem_usec 400\n');
  const sampler = new ProcessSampler(directory);
  writeFileSync(path.join(directory, 'cpu.stat'), 'usage_usec 1750\nuser_usec 1\nsystem_usec 1\n');
  const sample = sampler.sample();
  sampler.stop();
  assert.equal(sample.memSource, MEM_SOURCE_CGROUP);
  assert.equal(sample.memBytes, 123456);
  assert.equal(sample.cpuUsec, 750);
});

test('sampler uses the process values when the cgroup files are missing', () => {
  const sampler = new ProcessSampler(path.join(tmpdir(), 'no-such-cgroup-directory'));
  const sample = sampler.sample();
  sampler.stop();
  assert.equal(sample.memSource, MEM_SOURCE_PROCESS);
  assert.ok(sample.memBytes > 0);
  assert.ok(sample.heapBytes > 0);
  assert.ok(sample.cpuUsec >= 0);
});
