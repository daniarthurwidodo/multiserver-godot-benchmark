import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ACK_DELAY_MS, FLAG_RELIABLE, RETRANSMIT_ATTEMPTS, RETRANSMIT_MS } from '../../src/protocol/constants.js';
import { Reliability } from '../../src/session/reliability.js';
import { makeRandom } from '../helpers.js';

const HEADER_BYTES = 31;
const RANDOM_PACKET_COUNT = 5000;
const WINDOW = 64;

function makeState() {
  const clock = { now: 0 };
  return { clock, state: new Reliability(() => clock.now) };
}

const incoming = (seq, extra = {}) => ({ seq, ack: 0, ackBits: 0, flags: 0, ...extra });
const reliableIncoming = (seq, extra = {}) => incoming(seq, { flags: FLAG_RELIABLE, ...extra });
const makeWire = () => Buffer.alloc(HEADER_BYTES);

test('takeSeq numbers packets from 1', () => {
  const { state } = makeState();
  assert.deepEqual([state.takeSeq(), state.takeSeq(), state.takeSeq()], [1, 2, 3]);
});

test('ack and ack_bits come from the received packets', () => {
  const { state } = makeState();
  for (const seq of [1, 2, 4]) state.onReceive(incoming(seq));
  assert.equal(state.ack, 4);
  assert.equal(state.ackBits, 0b110);
});

test('ack is 0 before any packet arrives', () => {
  const { state } = makeState();
  assert.equal(state.ack, 0);
  assert.equal(state.ackBits, 0);
});

test('a duplicate is dropped', () => {
  const { state } = makeState();
  assert.equal(state.onReceive(incoming(5)), true);
  assert.equal(state.onReceive(incoming(5)), false);
});

test('an out-of-order packet inside the window is new once', () => {
  const { state } = makeState();
  state.onReceive(incoming(10));
  assert.equal(state.onReceive(incoming(7)), true);
  assert.equal(state.onReceive(incoming(7)), false);
});

test('the window edges: age 63 is still new, age 64 is a duplicate', () => {
  const { state } = makeState();
  state.onReceive(incoming(100));
  assert.equal(state.onReceive(incoming(100 - (WINDOW - 1))), true);
  assert.equal(state.onReceive(incoming(100 - WINDOW)), false);
});

test('the window words meet correctly at age 31 and 32', () => {
  const { state } = makeState();
  state.onReceive(incoming(100));
  assert.equal(state.onReceive(incoming(69)), true);
  assert.equal(state.onReceive(incoming(68)), true);
  assert.equal(state.onReceive(incoming(69)), false);
  assert.equal(state.onReceive(incoming(68)), false);
});

test('a big jump forgets the old window', () => {
  const { state } = makeState();
  state.onReceive(incoming(1));
  state.onReceive(incoming(1000));
  assert.equal(state.ackBits, 0);
  assert.equal(state.onReceive(incoming(1)), false);
  assert.equal(state.onReceive(incoming(999)), true);
});

test('the window follows a naive model for random seq values, including a u32 wrap', () => {
  for (const base of [0, 0xffffff00]) {
    const random = makeRandom(base + 7);
    const { state } = makeState();
    const seen = new Set();
    let highest = 0;
    for (let count = 0; count < RANDOM_PACKET_COUNT; count += 1) {
      const seq = highest === 0 ? base + 1 : (highest + Math.floor(random() * 90) - 40) >>> 0;
      if (seq === 0) continue;
      const age = (highest - seq) | 0;
      const expectedNew = highest === 0 || age < 0 || (age < WINDOW && !seen.has(seq));
      assert.equal(state.onReceive(incoming(seq)), expectedNew, `seq ${seq} highest ${highest}`);
      seen.add(seq);
      if (highest === 0 || ((seq - highest) | 0) > 0) highest = seq;
      assert.equal(state.ack, highest);
      for (let bit = 0; bit < 32; bit += 1) {
        const expectedBit = seen.has((highest - 1 - bit) >>> 0) ? 1 : 0;
        assert.equal((state.ackBits >>> bit) & 1, expectedBit, `ack_bits bit ${bit} at seq ${seq}`);
      }
    }
  }
});

test('a reliable packet is resent every interval with the same seq', () => {
  const { state, clock } = makeState();
  const wire = makeWire();
  state.keep(state.takeSeq(), wire);
  clock.now = RETRANSMIT_MS - 1;
  assert.equal(state.poll().resends.length, 0);
  clock.now = RETRANSMIT_MS;
  assert.deepEqual(state.poll().resends, [wire]);
  clock.now = RETRANSMIT_MS + RETRANSMIT_MS - 1;
  assert.equal(state.poll().resends.length, 0);
  clock.now = 2 * RETRANSMIT_MS;
  assert.equal(state.poll().resends.length, 1);
});

test('a resend carries the current ack fields and a zero server_proc_us', () => {
  const { state, clock } = makeState();
  const wire = makeWire();
  wire.writeUInt32LE(99, 27);
  state.keep(state.takeSeq(), wire);
  state.onReceive(incoming(5));
  state.onReceive(incoming(3));
  clock.now = RETRANSMIT_MS;
  state.poll();
  assert.equal(wire.readUInt32LE(11), 5);
  assert.equal(wire.readUInt32LE(15), 0b10);
  assert.equal(wire.readUInt32LE(27), 0);
});

test('the ack field of a packet stops the resend', () => {
  const { state, clock } = makeState();
  state.keep(state.takeSeq(), makeWire());
  state.onReceive(incoming(1, { ack: 1 }));
  clock.now = RETRANSMIT_MS;
  assert.equal(state.poll().resends.length, 0);
  assert.equal(state.hasWork(), false);
});

test('ack_bits stop the resend of an earlier packet', () => {
  const { state, clock } = makeState();
  for (let count = 0; count < 3; count += 1) state.keep(state.takeSeq(), makeWire());
  state.onReceive(incoming(1, { ack: 3, ackBits: 0b01 }));
  clock.now = RETRANSMIT_MS;
  assert.equal(state.poll().resends.length, 1);
});

test('the session expires when a packet used all its resends without an ack', () => {
  const { state, clock } = makeState();
  state.keep(state.takeSeq(), makeWire());
  for (let attempt = 1; attempt <= RETRANSMIT_ATTEMPTS; attempt += 1) {
    clock.now = attempt * RETRANSMIT_MS;
    const result = state.poll();
    assert.equal(result.expired, false);
    assert.equal(result.resends.length, 1);
  }
  clock.now = (RETRANSMIT_ATTEMPTS + 1) * RETRANSMIT_MS - 1;
  assert.equal(state.poll().expired, false);
  clock.now = (RETRANSMIT_ATTEMPTS + 1) * RETRANSMIT_MS;
  assert.equal(state.poll().expired, true);
});

test('an ack event is due after the delay when nothing was sent', () => {
  const { state, clock } = makeState();
  state.onReceive(reliableIncoming(1));
  clock.now = ACK_DELAY_MS - 1;
  assert.equal(state.poll().sendAck, false);
  clock.now = ACK_DELAY_MS;
  assert.equal(state.poll().sendAck, true);
});

test('an ack event is not due for an unreliable packet or after another packet went out', () => {
  const { state, clock } = makeState();
  state.onReceive(incoming(1));
  clock.now = ACK_DELAY_MS;
  assert.equal(state.poll().sendAck, false);
  state.onReceive(reliableIncoming(2));
  clock.now = 2 * ACK_DELAY_MS;
  state.markSent();
  clock.now = 3 * ACK_DELAY_MS - 1;
  assert.equal(state.poll().sendAck, false);
  assert.equal(state.hasWork(), false);
});

test('a duplicate reliable packet starts the ack again', () => {
  const { state, clock } = makeState();
  state.onReceive(reliableIncoming(1));
  state.markSent();
  assert.equal(state.hasWork(), false);
  assert.equal(state.onReceive(reliableIncoming(1)), false);
  clock.now = ACK_DELAY_MS;
  assert.equal(state.poll().sendAck, true);
});

test('a reliable packet more than 32 below the highest gets an explicit ack, once', () => {
  const { state } = makeState();
  state.onReceive(reliableIncoming(100));
  state.onReceive(reliableIncoming(60));
  assert.equal(state.onReceive(reliableIncoming(60)), false);
  assert.deepEqual(state.poll().explicitAcks, [60, 60]);
  assert.deepEqual(state.poll().explicitAcks, []);
});

test('packets that ack_bits can name get no explicit ack', () => {
  const { state } = makeState();
  state.onReceive(reliableIncoming(100));
  state.onReceive(reliableIncoming(68));
  state.onReceive(incoming(10));
  assert.deepEqual(state.poll().explicitAcks, []);
});

test('release removes one packet from the resend queue', () => {
  const { state, clock } = makeState();
  const first = makeWire();
  const second = makeWire();
  state.keep(state.takeSeq(), first);
  state.keep(state.takeSeq(), second);
  state.release(1);
  clock.now = RETRANSMIT_MS;
  assert.deepEqual(state.poll().resends, [second]);
});
