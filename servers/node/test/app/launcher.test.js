import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { test } from 'node:test';
import { Launcher, healthUrl, workerArgs } from '../../src/app/launcher.js';

const BASE_CONFIG = {
  lang: 'node', scenario: 'room', udpAddress: ':9000', wsAddress: ':9100', metricsPath: '/metrics/server.jsonl',
  logLevel: 'debug', processes: 4,
};
const FAST_TIMING = { healthPollMs: 1, healthTimeoutMs: 50, stopTimeoutMs: 30 };

test('worker arguments move the ports and the metrics file by the worker index', () => {
  assert.deepEqual(workerArgs({ config: BASE_CONFIG, index: 3 }), [
    '-lang', 'node', '-scenario', 'room', '-udp', ':9003', '-ws', ':9103', '-metrics', '/metrics/server.jsonl.3',
    '-log-level', 'debug', '-processes', '1',
  ]);
});

test('worker arguments keep the host part', () => {
  const config = { ...BASE_CONFIG, udpAddress: '127.0.0.1:9000', wsAddress: '[::1]:9100' };
  const args = workerArgs({ config, index: 2 });
  assert.equal(args[args.indexOf('-udp') + 1], '127.0.0.1:9002');
  assert.equal(args[args.indexOf('-ws') + 1], '[::1]:9102');
});

test('worker arguments reject port 0 and a port above 65535', () => {
  assert.throws(() => workerArgs({ config: { ...BASE_CONFIG, wsAddress: ':0' }, index: 1 }), /port 0/);
  assert.throws(() => workerArgs({ config: { ...BASE_CONFIG, udpAddress: ':65535' }, index: 1 }), /65535/);
});

test('the health address uses the WebSocket port of the worker and a local host', () => {
  assert.equal(healthUrl({ config: BASE_CONFIG, index: 2 }), 'http://127.0.0.1:9102/healthz');
  const config = { ...BASE_CONFIG, wsAddress: '10.0.0.5:9100' };
  assert.equal(healthUrl({ config, index: 1 }), 'http://10.0.0.5:9101/healthz');
});

function makeFixture({ isHealthy = async () => true, processes = 4 } = {}) {
  const events = [];
  const children = [];
  const errors = [];
  const spawnWorker = (args) => {
    const child = new EventEmitter();
    child.index = Number(args[args.indexOf('-udp') + 1].split(':')[1]) - 9000;
    child.kill = (signal) => {
      events.push(`kill ${child.index} ${signal}`);
      if (child.exitsOnTerm !== false) setImmediate(() => child.emit('exit', null, signal));
    };
    events.push(`spawn ${child.index}`);
    children.push(child);
    return child;
  };
  const logger = { info() {}, warn() {}, error: (message, fields) => errors.push({ message, fields }) };
  const checked = async (url) => {
    events.push(`health ${url.split(':')[2].slice(0, 4)}`);
    return isHealthy(url);
  };
  const launcher = new Launcher({
    config: { ...BASE_CONFIG, processes }, logger, spawnWorker, isHealthy: checked, timing: FAST_TIMING,
  });
  return { launcher, events, children, errors };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 10));

test('workers n-1 to 1 start first, each after its health check, and worker 0 starts last', async () => {
  const { launcher, events } = makeFixture();
  const running = launcher.run();
  await settle();
  assert.deepEqual(events, ['spawn 3', 'health 9103', 'spawn 2', 'health 9102', 'spawn 1', 'health 9101', 'spawn 0']);
  await launcher.shutdown();
  assert.equal(await running, 0);
});

test('the launcher waits until a worker is healthy', async () => {
  let answers = 0;
  const { launcher, events } = makeFixture({ isHealthy: async () => ++answers > 3, processes: 2 });
  const running = launcher.run();
  await settle();
  assert.deepEqual(events.slice(0, 5), ['spawn 1', 'health 9101', 'health 9101', 'health 9101', 'health 9101']);
  assert.equal(events.at(-1), 'spawn 0');
  await launcher.shutdown();
  await running;
});

test('shutdown sends SIGTERM to every worker and the launcher exits 0', async () => {
  const { launcher, events } = makeFixture();
  const running = launcher.run();
  await settle();
  await launcher.shutdown();
  assert.equal(await running, 0);
  assert.equal(events.filter((event) => event.endsWith('SIGTERM')).length, 4);
});

test('a worker that ignores SIGTERM gets SIGKILL after the stop timeout', async () => {
  const { launcher, events, children } = makeFixture({ processes: 2 });
  const running = launcher.run();
  await settle();
  children[0].exitsOnTerm = false;
  children[0].kill = (signal) => {
    events.push(`kill 1 ${signal}`);
    if (signal === 'SIGKILL') setImmediate(() => children[0].emit('exit', null, signal));
  };
  await launcher.shutdown();
  assert.equal(await running, 0);
  assert.ok(events.includes('kill 1 SIGKILL'));
});

test('a worker that exits by itself stops the others and the launcher exits 1 with one ERROR line', async () => {
  const { launcher, children, errors, events } = makeFixture();
  const running = launcher.run();
  await settle();
  children[1].emit('exit', 7, null);
  assert.equal(await running, 1);
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /worker 2 exited with code 7/);
  assert.deepEqual(errors[0].fields, { worker: 2, code: 7, signal: null });
  assert.equal(events.filter((event) => event.endsWith('SIGTERM')).length, 3);
});

test('a worker that never answers /healthz ends the start with one ERROR line and exit 1', async () => {
  const { launcher, errors, events } = makeFixture({ isHealthy: async () => false });
  assert.equal(await launcher.run(), 1);
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /worker 3 did not answer/);
  assert.equal(events.includes('spawn 0'), false);
  assert.ok(events.includes('kill 3 SIGTERM'));
});

test('a worker that exits while the launcher waits ends the start with exit 1', async () => {
  const { launcher, children, errors } = makeFixture({ isHealthy: async () => false });
  const running = launcher.run();
  await settle();
  children[0].emit('exit', 1, null);
  assert.equal(await running, 1);
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /worker 3 exited with code 1/);
});

test('a bad address ends the start with one ERROR line and exit 1 before any worker starts', async () => {
  const errors = [];
  const broken = new Launcher({
    config: { ...BASE_CONFIG, wsAddress: ':0' }, logger: { info() {}, error: (message) => errors.push(message) },
    spawnWorker: () => assert.fail('no worker must start'), timing: FAST_TIMING,
  });
  assert.equal(await broken.run(), 1);
  assert.equal(errors.length, 1);
});
