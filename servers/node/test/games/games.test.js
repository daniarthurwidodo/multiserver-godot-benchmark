import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Echo } from '../../src/games/echo.js';
import { Room } from '../../src/games/room.js';
import { MessageType, ROOM_SENDER_BYTES } from '../../src/protocol/constants.js';

const CLIENT_TIME = Buffer.from('0102030405060708', 'hex');
const RECEIVE_TIME = 5000;
const FIRST = 1;
const SECOND = 2;
const THIRD = 3;

function makeOutput() {
  const sent = [];
  const reasons = [];
  return {
    sent,
    reasons,
    send: (player, message, recvAt) => sent.push({ player, message, recvAt }),
    reject: (player, reason) => reasons.push([player, reason]),
  };
}

function ping(payload) {
  return { type: MessageType.PING, clientTime: CLIENT_TIME, payload };
}

function makeRoom(...players) {
  const output = makeOutput();
  const room = new Room(output);
  for (const player of players) room.onJoin(player);
  return { room, output };
}

const receivers = (output) => output.sent.map((item) => item.player);

test('echo sends the ping back with the same client time, payload and receive time', () => {
  const output = makeOutput();
  const echo = new Echo(output);
  const payload = Buffer.from('hello');
  echo.onPacket(SECOND, ping(payload), RECEIVE_TIME);
  assert.equal(output.sent.length, 1);
  assert.equal(output.sent[0].player, SECOND);
  assert.equal(output.sent[0].message.type, MessageType.PING);
  assert.equal(output.sent[0].message.clientTime, CLIENT_TIME);
  assert.equal(output.sent[0].message.payload, payload);
  assert.equal(output.sent[0].recvAt, RECEIVE_TIME);
});

test('echo ignores a packet that is not a ping', () => {
  const output = makeOutput();
  new Echo(output).onPacket(FIRST, { type: MessageType.WELCOME, payload: Buffer.alloc(0) }, RECEIVE_TIME);
  assert.equal(output.sent.length, 0);
});

test('room sends to every member in join order, including the sender', () => {
  const { room, output } = makeRoom(FIRST, SECOND, THIRD);
  const payload = Buffer.from([0, 0, 0, SECOND, 9, 9]);
  room.onPacket(SECOND, ping(payload), RECEIVE_TIME);
  assert.deepEqual(receivers(output), [FIRST, SECOND, THIRD]);
  for (const item of output.sent) {
    assert.equal(item.message.type, MessageType.PING);
    assert.equal(item.message.clientTime, CLIENT_TIME);
    assert.equal(item.message.payload, payload);
    assert.equal(item.recvAt, RECEIVE_TIME);
  }
});

test('room drops a payload shorter than the sender session and reports one error', () => {
  const { room, output } = makeRoom(FIRST, SECOND);
  room.onPacket(FIRST, ping(Buffer.alloc(ROOM_SENDER_BYTES - 1)), RECEIVE_TIME);
  assert.equal(output.sent.length, 0);
  assert.equal(output.reasons.length, 1);
});

test('room accepts a payload of exactly the sender session bytes', () => {
  const { room, output } = makeRoom(FIRST);
  room.onPacket(FIRST, ping(Buffer.alloc(ROOM_SENDER_BYTES)), RECEIVE_TIME);
  assert.equal(output.sent.length, 1);
  assert.equal(output.reasons.length, 0);
});

test('room ignores a packet that is not a ping', () => {
  const { room, output } = makeRoom(FIRST);
  room.onPacket(FIRST, { type: MessageType.WELCOME, payload: Buffer.alloc(8) }, RECEIVE_TIME);
  assert.equal(output.sent.length, 0);
  assert.equal(output.reasons.length, 0);
});

test('room stops delivery to a player that left', () => {
  const { room, output } = makeRoom(FIRST, SECOND, THIRD);
  room.onLeave(SECOND);
  room.onLeave(SECOND);
  room.onPacket(FIRST, ping(Buffer.alloc(ROOM_SENDER_BYTES)), RECEIVE_TIME);
  assert.deepEqual(receivers(output), [FIRST, THIRD]);
});
