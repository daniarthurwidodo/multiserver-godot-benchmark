import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseFlags } from '../../src/app/flags.js';

test('the defaults follow SPEC section 6', () => {
  assert.deepEqual(parseFlags([]), {
    lang: 'node',
    scenario: 'echo',
    udpAddress: ':9000',
    wsAddress: ':9001',
    metricsPath: 'server-metrics.jsonl',
    logLevel: 'info',
    processes: 1,
  });
});

test('flags with one dash, two dashes, a space or an equals sign', () => {
  const config = parseFlags([
    '-scenario', 'room', '--udp=127.0.0.1:1', '-ws', ':2', '-metrics=/m/x.jsonl', '-log-level', 'debug', '-lang', 'x', '-processes', '4',
  ]);
  assert.deepEqual(config, {
    lang: 'x', scenario: 'room', udpAddress: '127.0.0.1:1', wsAddress: ':2', metricsPath: '/m/x.jsonl', logLevel: 'debug', processes: 4,
  });
});

test('an unknown flag, a missing value or a stray argument is an error', () => {
  assert.throws(() => parseFlags(['-nope', '1']), /unknown flag/);
  assert.throws(() => parseFlags(['-udp']), /needs a value/);
  assert.throws(() => parseFlags(['room']), /unexpected argument/);
});

test('the process count is an integer from 1 to 64', () => {
  assert.equal(parseFlags(['-processes', '64']).processes, 64);
  for (const bad of ['0', '65', '-1', '2.5', 'x', '', '1e1']) {
    assert.throws(() => parseFlags([`-processes=${bad}`]), /-processes must be an integer from 1 to 64/, bad);
  }
});
