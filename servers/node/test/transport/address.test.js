import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parseAddress } from '../../src/transport/address.js';

test('parseAddress reads a port with and without a host', () => {
  assert.deepEqual(parseAddress(':9000'), { host: '', port: 9000 });
  assert.deepEqual(parseAddress('127.0.0.1:9001'), { host: '127.0.0.1', port: 9001 });
  assert.deepEqual(parseAddress('[::1]:0'), { host: '::1', port: 0 });
});

test('parseAddress rejects a bad address', () => {
  for (const bad of ['9000', ':', ':abc', ':70000', ':-1', '127.0.0.1:12x']) {
    assert.throws(() => parseAddress(bad), /address/, bad);
  }
});
