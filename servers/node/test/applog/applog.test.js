import assert from 'node:assert/strict';
import { test } from 'node:test';
import { WarnLimiter, createLogger } from '../../src/applog/applog.js';

const LOG_WINDOW_MS = 1000;
const LOGS_PER_WINDOW = 5;

function captureLogger(level = 'debug') {
  const lines = [];
  const logger = createLogger({ service: 'test-server', level, output: { write: (text) => lines.push(JSON.parse(text)) } });
  return { logger, lines };
}

test('a log line has time, level, msg, service and the fields', () => {
  const { logger, lines } = captureLogger();
  logger.warn('packet rejected', { reason: 'bad version', remote: '1.2.3.4:5' });
  assert.deepEqual(Object.keys(lines[0]), ['time', 'level', 'msg', 'service', 'reason', 'remote']);
  assert.equal(lines[0].level, 'WARN');
  assert.equal(lines[0].service, 'test-server');
  assert.ok(!Number.isNaN(Date.parse(lines[0].time)));
});

test('the level hides lines below it', () => {
  const { logger, lines } = captureLogger('warn');
  logger.debug('a');
  logger.info('b');
  logger.error('c');
  assert.deepEqual(lines.map((line) => line.msg), ['c']);
});

test('an unknown level is an error', () => {
  assert.throws(() => createLogger({ service: 'x', level: 'loud' }), /loud/);
});

test('the limiter passes 5 lines each second and reports the dropped lines', () => {
  const { logger, lines } = captureLogger();
  let now = 0;
  const limiter = new WarnLimiter(logger, () => now);
  for (let count = 0; count < LOGS_PER_WINDOW + 3; count += 1) limiter.warn('rejected', { reason: 'bad' });
  assert.equal(lines.length, LOGS_PER_WINDOW);
  assert.equal('suppressed_since_last_log' in lines[0], false);
  now = LOG_WINDOW_MS;
  limiter.warn('rejected', { reason: 'bad' });
  assert.equal(lines.length, LOGS_PER_WINDOW + 1);
  assert.equal(lines.at(-1).suppressed_since_last_log, 3);
  limiter.warn('rejected', { reason: 'bad' });
  assert.equal('suppressed_since_last_log' in lines.at(-1), false);
});
