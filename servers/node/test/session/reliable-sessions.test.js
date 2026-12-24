import assert from 'node:assert/strict';
import { test } from 'node:test';
import { decode } from '../../src/protocol/codec.js';
import {
  ACK_DELAY_MS,
  EventKind,
  FLAG_RELIABLE,
  MessageType,
  RETRANSMIT_ATTEMPTS,
  RETRANSMIT_MS,
  SCENARIO_IDS,
} from '../../src/protocol/constants.js';
import { SessionManager } from '../../src/session/manager.js';
import { FakeConn, joinWire, makeCollector, makeSilentLogger, wirePacket } from '../helpers.js';

const FIGHTING = SCENARIO_IDS.fighting;
const NO_RECEIVE_TIME = undefined;
const LATE_SEQ_GAP = 40;

function makeFixture(scenario = FIGHTING) {
  const events = [];
  const collector = makeCollector();
  const clock = { now: 1000 };
  const sessions = new SessionManager({ scenario, collector, logger: makeSilentLogger(), now: () => clock.now });
  sessions.setListener({
    onJoin: (player) => events.push(['join', player]),
    onPacket: (player, packet) => events.push(['packet', player, packet.type, packet.seq]),
    onLeave: (player) => events.push(['leave', player]),
  });
  return { sessions, collector, clock, events };
}

function joinUdp(fixture, port = 1) {
  const conn = new FakeConn(`1.1.1.1:${port}`, true);
  fixture.sessions.onPacket(conn, joinWire(FIGHTING), NO_RECEIVE_TIME);
  const welcome = decode(conn.sent.at(-1));
  conn.sent.length = 0;
  return { conn, session: welcome.session, welcome };
}

const reliableEvent = (payload) => ({ type: MessageType.EVENT, flags: FLAG_RELIABLE, payload: Buffer.from(payload) });
const matchStart = reliableEvent([EventKind.MATCH_START, 0, 0, 0, 0, 0]);
const decodeAll = (conn) => conn.sent.map((wire) => decode(wire));

function clientPacket({ session, seq, ...fields }) {
  return wirePacket({ session, seq, type: MessageType.INPUT, payload: Buffer.from([0, 0, 0, 0, 1, 0, 0]), ...fields });
}

test('the welcome of a UDP session in a reliable scenario has seq 1 and ack 0', () => {
  const { welcome } = joinUdp(makeFixture());
  assert.equal(welcome.seq, 1);
  assert.equal(welcome.ack, 0);
});

test('a reliable send is resent with the same seq and counted', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.collector.flush();
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  fixture.clock.now += RETRANSMIT_MS;
  fixture.sessions.pollReliable();
  const [first, resent] = decodeAll(conn);
  assert.equal(conn.sent.length, 2);
  assert.equal(resent.seq, first.seq);
  assert.equal(resent.flags, FLAG_RELIABLE);
  const line = fixture.collector.flush();
  assert.equal(line.packets_out, 2);
  assert.equal(line.bytes_out, conn.sent[0].length + conn.sent[1].length);
});

test('an ack from the client stops the resend', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  const sentSeq = decode(conn.sent[0]).seq;
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: 1, ack: sentSeq }), NO_RECEIVE_TIME);
  fixture.clock.now += RETRANSMIT_MS;
  fixture.sessions.pollReliable();
  assert.equal(conn.sent.length, 1);
});

test('the session ends after the resends without an ack and counts one disconnect', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  for (let attempt = 0; attempt <= RETRANSMIT_ATTEMPTS; attempt += 1) {
    fixture.clock.now += RETRANSMIT_MS;
    fixture.sessions.pollReliable();
  }
  assert.equal(conn.sent.length, 1 + RETRANSMIT_ATTEMPTS);
  assert.equal(conn.isClosed, true);
  assert.deepEqual(fixture.events.at(-1), ['leave', session]);
  assert.equal(fixture.collector.flush().disconnects, 1);
});

test('a duplicate reaches the listener once and counts as nothing', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.collector.flush();
  const wire = clientPacket({ session, seq: 1, flags: FLAG_RELIABLE });
  fixture.sessions.onPacket(conn, wire, NO_RECEIVE_TIME);
  fixture.sessions.onPacket(conn, wire, NO_RECEIVE_TIME);
  assert.equal(fixture.events.filter(([name]) => name === 'packet').length, 1);
  const line = fixture.collector.flush();
  assert.equal(line.packets_in, 1);
  assert.equal(line.bytes_in, wire.length);
  assert.equal(line.errors, 0);
});

test('an ack event is sent after the delay and carries the ack fields', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: 7, flags: FLAG_RELIABLE }), NO_RECEIVE_TIME);
  fixture.clock.now += ACK_DELAY_MS - 1;
  fixture.sessions.pollReliable();
  assert.equal(conn.sent.length, 0);
  fixture.clock.now += 1;
  fixture.sessions.pollReliable();
  const [ackEvent] = decodeAll(conn);
  assert.equal(ackEvent.type, MessageType.EVENT);
  assert.equal(ackEvent.flags, 0);
  assert.deepEqual(ackEvent.payload, Buffer.from([EventKind.ACK]));
  assert.equal(ackEvent.ack, 7);
});

test('no ack event is sent when another packet carried the ack', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: 7, flags: FLAG_RELIABLE }), NO_RECEIVE_TIME);
  fixture.sessions.send(session, { type: MessageType.INPUT, payload: Buffer.alloc(7) }, NO_RECEIVE_TIME);
  fixture.clock.now += ACK_DELAY_MS;
  fixture.sessions.pollReliable();
  assert.equal(conn.sent.length, 1);
  assert.equal(decode(conn.sent[0]).ack, 7);
});

test('a WebSocket session has no reliability layer', () => {
  const fixture = makeFixture();
  const conn = new FakeConn('1.1.1.1:9', false);
  fixture.sessions.onPacket(conn, joinWire(FIGHTING), NO_RECEIVE_TIME);
  const { session } = decode(conn.sent[0]);
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: 5, flags: FLAG_RELIABLE }), NO_RECEIVE_TIME);
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  fixture.clock.now += 10 * RETRANSMIT_MS;
  fixture.sessions.pollReliable();
  const sent = decodeAll(conn);
  assert.equal(sent.length, 2);
  assert.deepEqual(sent.map((packet) => [packet.seq, packet.ack, packet.ackBits]), [[1, 0, 0], [2, 0, 0]]);
});

test('a UDP session of the echo scenario keeps the ack fields at zero', () => {
  const fixture = makeFixture(SCENARIO_IDS.echo);
  const conn = new FakeConn('1.1.1.1:1', true);
  fixture.sessions.onPacket(conn, joinWire(SCENARIO_IDS.echo), NO_RECEIVE_TIME);
  const { session } = decode(conn.sent[0]);
  fixture.sessions.onPacket(conn, wirePacket({ session, seq: 9, flags: FLAG_RELIABLE }), NO_RECEIVE_TIME);
  fixture.sessions.send(session, { type: MessageType.PING, payload: Buffer.alloc(0) }, NO_RECEIVE_TIME);
  const reply = decode(conn.sent.at(-1));
  assert.equal(reply.ack, 0);
  assert.equal(reply.ackBits, 0);
  assert.equal(reply.seq, 2);
});

test('a late resend beyond 32 seqs gets an explicit ack with the seq', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  const lateSeq = 1;
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: lateSeq + LATE_SEQ_GAP }), NO_RECEIVE_TIME);
  fixture.sessions.onPacket(conn, clientPacket({ session, seq: lateSeq, flags: FLAG_RELIABLE }), NO_RECEIVE_TIME);
  fixture.sessions.pollReliable();
  const [explicit] = decodeAll(conn);
  assert.equal(explicit.type, MessageType.EVENT);
  assert.equal(explicit.payload.length, 5);
  assert.equal(explicit.payload[0], EventKind.ACK);
  assert.equal(explicit.payload.readUInt32LE(1), lateSeq);
});

test('an ack event with a seq clears that packet from the resend queue and never reaches the game', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  const sentSeq = decode(conn.sent[0]).seq;
  const payload = Buffer.alloc(5);
  payload[0] = EventKind.ACK;
  payload.writeUInt32LE(sentSeq, 1);
  fixture.sessions.onPacket(conn, wirePacket({ session, seq: 1, type: MessageType.EVENT, payload }), NO_RECEIVE_TIME);
  fixture.clock.now += RETRANSMIT_MS;
  fixture.sessions.pollReliable();
  assert.equal(conn.sent.length, 1);
  assert.equal(fixture.events.filter(([name]) => name === 'packet').length, 0);
});

test('an ack event with a payload of another length counts one error', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.collector.flush();
  const payload = Buffer.from([EventKind.ACK, 1, 2]);
  fixture.sessions.onPacket(conn, wirePacket({ session, seq: 1, type: MessageType.EVENT, payload }), NO_RECEIVE_TIME);
  assert.equal(fixture.collector.flush().errors, 1);
  assert.equal(fixture.events.filter(([name]) => name === 'packet').length, 0);
});

test('an ack event of one byte is valid and only carries the header fields', () => {
  const fixture = makeFixture();
  const { conn, session } = joinUdp(fixture);
  fixture.sessions.send(session, matchStart, NO_RECEIVE_TIME);
  const sentSeq = decode(conn.sent[0]).seq;
  const payload = Buffer.from([EventKind.ACK]);
  const wire = wirePacket({ session, seq: 1, ack: sentSeq, type: MessageType.EVENT, payload });
  fixture.collector.flush();
  fixture.sessions.onPacket(conn, wire, NO_RECEIVE_TIME);
  fixture.clock.now += RETRANSMIT_MS;
  fixture.sessions.pollReliable();
  assert.equal(conn.sent.length, 1);
  assert.equal(fixture.collector.flush().errors, 0);
  assert.equal(fixture.events.filter(([name]) => name === 'packet').length, 0);
});
