import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import * as constants from '../../src/protocol/constants.js';

const SHARED = JSON.parse(readFileSync(new URL('../../../../protocol/constants.json', import.meta.url), 'utf8'));

test('constants.js has the values of protocol/constants.json', () => {
  assert.equal(constants.VERSION, SHARED.protocol_version);
  assert.equal(constants.HEADER_BYTES, SHARED.header_bytes);
  assert.equal(constants.MAX_PACKET_BYTES, SHARED.max_packet_bytes);
  assert.equal(constants.JOIN_PAYLOAD_BYTES, SHARED.join_payload_bytes);
  assert.equal(constants.WELCOME_PAYLOAD_BYTES, SHARED.welcome_payload_bytes);
  assert.equal(constants.ROOM_SIZE, SHARED.room_size);
  assert.equal(constants.ROOM_SENDER_BYTES, SHARED.room_sender_bytes);
  assert.equal(constants.HISTOGRAM_SUB_BUCKETS, SHARED.histogram_sub_buckets);
  assert.equal(constants.FLAG_RELIABLE, SHARED.flags.reliable);
  assert.equal(constants.FLAG_FRAGMENT, SHARED.flags.fragment);
});

test('message types and scenario IDs match protocol/constants.json', () => {
  const types = Object.fromEntries(Object.entries(constants.MessageType).map(([name, id]) => [name.toLowerCase(), id]));
  assert.deepEqual(types, SHARED.message_types);
  assert.deepEqual({ ...constants.SCENARIO_IDS }, SHARED.scenarios);
});
