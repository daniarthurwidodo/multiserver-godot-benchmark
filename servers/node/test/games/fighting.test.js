import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Fighting } from '../../src/games/fighting.js';
import {
  EventKind,
  FLAG_RELIABLE,
  MessageType,
  XORSHIFT32_SEED,
} from '../../src/protocol/constants.js';

const FIRST = 11;
const SECOND = 22;
const THIRD = 33;
const MATCH_ID = 5;
const CLIENT_TIME = Buffer.from('0102030405060708', 'hex');
const OTHER_CLIENT_TIME = Buffer.from('1112131415161718', 'hex');
const RECEIVE_TIME = 4000;
const MAX_WAITING = 8;

function makeFixture({ joined = [FIRST, SECOND] } = {}) {
  const sent = [];
  const rejects = [];
  const desyncs = { count: 0, addDesync() { this.count += 1; } };
  const output = {
    send: (player, message, recvAt) => sent.push({ player, message, recvAt }),
    reject: (player, reason) => rejects.push([player, reason]),
  };
  const game = new Fighting({ output, desyncs, matchId: MATCH_ID });
  for (const player of joined) game.onJoin(player);
  return { game, sent, rejects, desyncs };
}

const input = (count = 2, clientTime = CLIENT_TIME) => {
  const payload = Buffer.alloc(5 + 2 * count);
  payload.writeUInt32LE(100, 0);
  payload[4] = count;
  return { type: MessageType.INPUT, clientTime, payload };
};

const checksum = (frame, hash) => {
  const payload = Buffer.alloc(9);
  payload[0] = EventKind.CHECKSUM;
  payload.writeUInt32LE(frame, 1);
  payload.writeUInt32LE(hash, 5);
  return { type: MessageType.EVENT, clientTime: CLIENT_TIME, payload };
};

const result = (winner, frame, hash) => {
  const payload = Buffer.alloc(9);
  payload[0] = winner;
  payload.writeUInt32LE(frame, 1);
  payload.writeUInt32LE(hash, 5);
  return { type: MessageType.RESULT, clientTime: CLIENT_TIME, payload };
};

test('match_start goes to both players only after the second join, with slot and seed', () => {
  const { game, sent } = makeFixture({ joined: [FIRST] });
  assert.equal(sent.length, 0);
  game.onJoin(SECOND);
  assert.deepEqual(sent.map((item) => item.player), [FIRST, SECOND]);
  const expectedSeed = (MATCH_ID ^ XORSHIFT32_SEED) >>> 0;
  sent.forEach((item, slot) => {
    assert.equal(item.message.type, MessageType.EVENT);
    assert.equal(item.message.flags, FLAG_RELIABLE);
    assert.equal(item.recvAt, undefined);
    assert.equal(item.message.payload.length, 6);
    assert.equal(item.message.payload[0], EventKind.MATCH_START);
    assert.equal(item.message.payload[1], slot);
    assert.equal(item.message.payload.readUInt32LE(2), expectedSeed);
  });
});

test('a third player does not start another match', () => {
  const { game, sent } = makeFixture();
  game.onJoin(THIRD);
  assert.equal(sent.length, 2);
});

test('an input goes to the other player only with the payload and the client time unchanged', () => {
  const { game, sent } = makeFixture();
  sent.length = 0;
  const packet = input(3);
  game.onPacket(FIRST, packet, RECEIVE_TIME);
  assert.equal(sent.length, 1);
  assert.equal(sent[0].player, SECOND);
  assert.equal(sent[0].message.type, MessageType.INPUT);
  assert.equal(sent[0].message.clientTime, CLIENT_TIME);
  assert.equal(sent[0].message.payload, packet.payload);
  assert.equal(sent[0].recvAt, RECEIVE_TIME);
  assert.equal(sent[0].message.flags, undefined);
  game.onPacket(SECOND, input(1), RECEIVE_TIME);
  assert.equal(sent[1].player, FIRST);
});

test('an invalid input is dropped with one error', () => {
  const { game, sent, rejects } = makeFixture();
  sent.length = 0;
  const tooShort = { type: MessageType.INPUT, clientTime: CLIENT_TIME, payload: Buffer.alloc(6) };
  const countZero = { ...input(1), payload: Buffer.from([0, 0, 0, 0, 0, 0, 0]) };
  const countFive = { ...input(1), payload: Buffer.from([0, 0, 0, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0]) };
  const wrongLength = { ...input(2), payload: Buffer.alloc(10, 2) };
  for (const bad of [tooShort, countZero, countFive, wrongLength]) game.onPacket(FIRST, bad, RECEIVE_TIME);
  assert.equal(sent.length, 0);
  assert.equal(rejects.length, 4);
});

test('an input to a player that left is not sent and is not an error', () => {
  const { game, sent, rejects } = makeFixture();
  sent.length = 0;
  game.onLeave(SECOND);
  game.onPacket(FIRST, input(), RECEIVE_TIME);
  assert.equal(sent.length, 0);
  assert.equal(rejects.length, 0);
});

test('equal checksums are forgotten without a desync', () => {
  const { game, sent, desyncs } = makeFixture();
  sent.length = 0;
  game.onPacket(FIRST, checksum(59, 0xabcd), RECEIVE_TIME);
  game.onPacket(SECOND, checksum(59, 0xabcd), RECEIVE_TIME);
  assert.equal(desyncs.count, 0);
  assert.equal(sent.length, 0);
  game.onPacket(FIRST, checksum(59, 1), RECEIVE_TIME);
  game.onPacket(SECOND, checksum(59, 2), RECEIVE_TIME);
  assert.equal(desyncs.count, 1);
});

test('different checksums count one desync and tell both players with a reliable desync event', () => {
  const { game, sent, desyncs } = makeFixture();
  sent.length = 0;
  game.onPacket(FIRST, checksum(119, 1), RECEIVE_TIME);
  game.onPacket(SECOND, { ...checksum(119, 2), clientTime: OTHER_CLIENT_TIME }, RECEIVE_TIME);
  assert.equal(desyncs.count, 1);
  assert.deepEqual(sent.map((item) => item.player), [FIRST, SECOND]);
  for (const item of sent) {
    assert.equal(item.message.type, MessageType.EVENT);
    assert.equal(item.message.flags, FLAG_RELIABLE);
    assert.equal(item.message.clientTime, OTHER_CLIENT_TIME);
    assert.equal(item.recvAt, RECEIVE_TIME);
    assert.equal(item.message.payload[0], EventKind.DESYNC);
    assert.equal(item.message.payload.readUInt32LE(1), 119);
  }
});

test('the waiting checksum list is bounded and drops the oldest frame', () => {
  const { game, sent, desyncs } = makeFixture();
  sent.length = 0;
  for (let frame = 0; frame <= MAX_WAITING; frame += 1) game.onPacket(FIRST, checksum(frame, 1), RECEIVE_TIME);
  game.onPacket(SECOND, checksum(1, 2), RECEIVE_TIME);
  assert.equal(desyncs.count, 1);
  assert.equal(sent.length, 2);
  game.onPacket(SECOND, checksum(0, 2), RECEIVE_TIME);
  assert.equal(desyncs.count, 1);
});

test('a repeated checksum of the same player does not compare with itself', () => {
  const { game, desyncs } = makeFixture();
  game.onPacket(FIRST, checksum(59, 1), RECEIVE_TIME);
  game.onPacket(FIRST, checksum(59, 2), RECEIVE_TIME);
  assert.equal(desyncs.count, 0);
});

test('a malformed checksum, an unknown event and an empty event each count one error', () => {
  const { game, rejects } = makeFixture();
  const shortChecksum = { ...checksum(1, 1), payload: Buffer.from([EventKind.CHECKSUM, 1, 2]) };
  const unknown = { type: MessageType.EVENT, clientTime: CLIENT_TIME, payload: Buffer.from([EventKind.MATCH_START]) };
  const empty = { type: MessageType.EVENT, clientTime: CLIENT_TIME, payload: Buffer.alloc(0) };
  for (const bad of [shortChecksum, unknown, empty]) game.onPacket(FIRST, bad, RECEIVE_TIME);
  assert.equal(rejects.length, 3);
});

test('an ack event is ignored', () => {
  const { game, sent, rejects } = makeFixture();
  sent.length = 0;
  game.onPacket(FIRST, { type: MessageType.EVENT, clientTime: CLIENT_TIME, payload: Buffer.from([EventKind.ACK]) }, RECEIVE_TIME);
  assert.equal(sent.length, 0);
  assert.equal(rejects.length, 0);
});

test('equal results answer both players with status 0 and the first result', () => {
  const { game, sent, desyncs } = makeFixture();
  sent.length = 0;
  game.onPacket(FIRST, result(1, 600, 0xdead), RECEIVE_TIME);
  assert.equal(sent.length, 0);
  game.onPacket(SECOND, result(1, 600, 0xdead), RECEIVE_TIME);
  assert.equal(desyncs.count, 0);
  assert.deepEqual(sent.map((item) => item.player), [FIRST, SECOND]);
  for (const item of sent) {
    assert.equal(item.message.type, MessageType.RESULT);
    assert.equal(item.message.flags, FLAG_RELIABLE);
    assert.deepEqual(item.message.payload, Buffer.concat([Buffer.from([0]), result(1, 600, 0xdead).payload]));
  }
});

test('different results count one desync and send the result of the first slot with status 1', () => {
  const { game, sent, desyncs } = makeFixture();
  sent.length = 0;
  game.onPacket(SECOND, result(0, 700, 5), RECEIVE_TIME);
  game.onPacket(FIRST, result(1, 600, 9), RECEIVE_TIME);
  assert.equal(desyncs.count, 1);
  assert.equal(sent[0].message.payload[0], 1);
  assert.deepEqual(sent[0].message.payload.subarray(1), result(1, 600, 9).payload);
});

test('the result is answered once and a malformed result counts one error', () => {
  const { game, sent, rejects } = makeFixture();
  sent.length = 0;
  game.onPacket(FIRST, result(1, 1, 1), RECEIVE_TIME);
  game.onPacket(SECOND, result(1, 1, 1), RECEIVE_TIME);
  game.onPacket(FIRST, result(1, 1, 1), RECEIVE_TIME);
  assert.equal(sent.length, 2);
  game.onPacket(FIRST, { type: MessageType.RESULT, clientTime: CLIENT_TIME, payload: Buffer.alloc(3) }, RECEIVE_TIME);
  assert.equal(rejects.length, 1);
});

test('a packet from an unknown player is ignored', () => {
  const { game, sent, rejects } = makeFixture();
  sent.length = 0;
  game.onPacket(THIRD, input(), RECEIVE_TIME);
  assert.equal(sent.length, 0);
  assert.equal(rejects.length, 0);
});
