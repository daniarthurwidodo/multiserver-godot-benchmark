import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { PacketError, decode, encode } from '../../src/protocol/codec.js';
import { MessageType } from '../../src/protocol/constants.js';

const VECTORS = JSON.parse(readFileSync(new URL('../../../../protocol/vectors/packets.json', import.meta.url), 'utf8'));
const VALID_VECTORS = VECTORS.filter((vector) => vector.valid);
const INVALID_VECTORS = VECTORS.filter((vector) => !vector.valid);

function packetFromVector(fields) {
  return {
    version: fields.version,
    type: MessageType[fields.type.toUpperCase()],
    flags: fields.flags,
    session: fields.session,
    seq: fields.seq,
    ack: fields.ack,
    ack_bits: fields.ack_bits,
    ackBits: fields.ack_bits,
    clientTime: BigInt(fields.client_time),
    serverProcUs: fields.server_proc_us,
    payload: Buffer.from(fields.payload_hex, 'hex'),
  };
}

test('the vector file holds valid and invalid packets', () => {
  assert.ok(VALID_VECTORS.length > 0);
  assert.ok(INVALID_VECTORS.length > 0);
});

for (const vector of VALID_VECTORS) {
  test(`decode of valid vector ${vector.name}`, () => {
    const expected = packetFromVector(vector.packet);
    const packet = decode(Buffer.from(vector.hex, 'hex'));
    assert.equal(packet.version, expected.version);
    assert.equal(packet.type, expected.type);
    assert.equal(packet.flags, expected.flags);
    assert.equal(packet.session, expected.session);
    assert.equal(packet.seq, expected.seq);
    assert.equal(packet.ack, expected.ack);
    assert.equal(packet.ackBits, expected.ackBits);
    assert.equal(packet.clientTime.readBigUInt64LE(0), expected.clientTime);
    assert.equal(packet.serverProcUs, expected.serverProcUs);
    assert.deepEqual(packet.payload, expected.payload);
  });

  test(`encode of valid vector ${vector.name}`, () => {
    const wire = encode(packetFromVector(vector.packet));
    assert.equal(wire.toString('hex'), vector.hex);
  });
}

for (const vector of INVALID_VECTORS) {
  test(`decode of invalid vector ${vector.name} fails with ${vector.error}`, () => {
    assert.throws(
      () => decode(Buffer.from(vector.hex, 'hex')),
      (error) => error instanceof PacketError && error.code === vector.error,
    );
  });
}

test('encode accepts the client time as 8 bytes and keeps the value', () => {
  const clientTime = Buffer.from('0102030405060708', 'hex');
  const packet = { ...packetFromVector(VALID_VECTORS[0].packet), clientTime };
  assert.deepEqual(decode(encode(packet)).clientTime, clientTime);
});

test('encode rejects a client time of the wrong size', () => {
  const packet = { ...packetFromVector(VALID_VECTORS[0].packet), clientTime: Buffer.alloc(7) };
  assert.throws(() => encode(packet), RangeError);
});

test('encode rejects a packet that breaks a rule', () => {
  const welcomeWithPayload = { ...packetFromVector(VALID_VECTORS[1].packet), payload: Buffer.from([1]) };
  assert.throws(() => encode(welcomeWithPayload), (error) => error.code === 'payload');
});
