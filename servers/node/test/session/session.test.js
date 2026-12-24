import assert from 'node:assert/strict';
import { test } from 'node:test';
import { decode } from '../../src/protocol/codec.js';
import { MessageType } from '../../src/protocol/constants.js';
import { IDLE_TIMEOUT_MS, SessionManager } from '../../src/session/manager.js';
import { FakeConn, TEST_CLIENT_TIME, joinWire, makeCollector, makeSilentLogger, wirePacket } from '../helpers.js';

const SCENARIO = 2;
const OTHER_SCENARIO = 4;
const RECEIVE_TIME_MS = 100;
const SEND_TIME_MS = 100.25;
const EXPECTED_PROC_US = 250;

function makeFixture(options = {}) {
  const events = [];
  const collector = makeCollector();
  const clock = { now: 0 };
  const sessions = new SessionManager({
    scenario: SCENARIO, collector, logger: makeSilentLogger(), now: () => clock.now, ...options,
  });
  sessions.setListener({
    onJoin: (player) => events.push(['join', player]),
    onPacket: (player, packet) => events.push(['packet', player, packet.type]),
    onLeave: (player) => events.push(['leave', player]),
  });
  return { sessions, collector, clock, events };
}

function join(sessions, conn) {
  sessions.onPacket(conn, joinWire(SCENARIO), 0);
  return decode(conn.sent.at(-1));
}

test('a join gets a welcome with a new session and the same client time', () => {
  const { sessions, events } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  const welcome = join(sessions, conn);
  assert.equal(welcome.type, MessageType.WELCOME);
  assert.ok(welcome.session > 0);
  assert.equal(welcome.seq, 1);
  assert.equal(welcome.clientTime.readBigUInt64LE(0), TEST_CLIENT_TIME);
  assert.deepEqual(events, [['join', welcome.session]]);
});

test('the game sees the join before the welcome leaves', () => {
  const order = [];
  const { sessions } = makeFixture();
  sessions.setListener({ onJoin: () => order.push(`join sent=${conn.sent.length}`), onPacket() {}, onLeave() {} });
  const conn = new FakeConn('1.1.1.1:1');
  join(sessions, conn);
  assert.deepEqual(order, ['join sent=0']);
});

test('a second join from the same remote gets the same session and one more welcome', () => {
  const { sessions, events } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  const first = join(sessions, conn);
  const second = join(sessions, conn);
  assert.equal(second.session, first.session);
  assert.equal(second.seq, first.seq + 1);
  assert.equal(events.length, 1);
});

test('two remotes get two sessions', () => {
  const { sessions } = makeFixture();
  const first = join(sessions, new FakeConn('1.1.1.1:1'));
  const second = join(sessions, new FakeConn('1.1.1.1:2'));
  assert.notEqual(first.session, second.session);
});

test('a join for another scenario gets no reply and counts one error', () => {
  const { sessions, collector, events } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  sessions.onPacket(conn, joinWire(OTHER_SCENARIO), 0);
  assert.equal(conn.sent.length, 0);
  assert.equal(events.length, 0);
  assert.equal(collector.flush().errors, 1);
});

test('an invalid packet gets no reply and counts one error', () => {
  const { sessions, collector } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  sessions.onPacket(conn, Buffer.alloc(5), 0);
  assert.equal(conn.sent.length, 0);
  const line = collector.flush();
  assert.equal(line.errors, 1);
  assert.equal(line.packets_in, 1);
  assert.equal(line.bytes_in, 5);
});

test('a packet with an unknown session is rejected', () => {
  const { sessions, collector, events } = makeFixture();
  sessions.onPacket(new FakeConn('1.1.1.1:1'), wirePacket({ session: 99 }), 0);
  assert.equal(events.length, 0);
  assert.equal(collector.flush().errors, 1);
});

test('a session is valid only from the remote of the join', () => {
  const { sessions, collector, events } = makeFixture();
  const owner = new FakeConn('1.1.1.1:1');
  const thief = new FakeConn('9.9.9.9:9');
  const { session } = join(sessions, owner);
  sessions.onPacket(thief, wirePacket({ session }), 0);
  assert.equal(events.length, 1);
  assert.equal(collector.flush().errors, 1);
  sessions.onPacket(owner, wirePacket({ session }), 0);
  assert.deepEqual(events.at(-1), ['packet', session, MessageType.PING]);
});

test('send sets session, seq and server_proc_us, and records proc_us', () => {
  const { sessions, collector, clock } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  const { session } = join(sessions, conn);
  clock.now = SEND_TIME_MS;
  const message = { type: MessageType.PING, clientTime: Buffer.alloc(8), payload: Buffer.from('abc') };
  sessions.send(session, message, RECEIVE_TIME_MS);
  const reply = decode(conn.sent.at(-1));
  assert.equal(reply.session, session);
  assert.equal(reply.seq, 2);
  assert.equal(reply.serverProcUs, EXPECTED_PROC_US);
  assert.deepEqual(reply.payload, Buffer.from('abc'));
  assert.deepEqual(collector.flush().proc_us.b.length, 2);
});

test('send to an unknown player does nothing', () => {
  const { sessions, collector } = makeFixture();
  sessions.send(5, { type: MessageType.PING, clientTime: Buffer.alloc(8), payload: Buffer.alloc(0) }, 0);
  assert.equal(collector.flush().packets_out, 0);
});

test('a failed write counts one error', () => {
  const { sessions, collector } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  conn.send = () => {
    throw new Error('socket closed');
  };
  sessions.onPacket(conn, joinWire(SCENARIO), 0);
  assert.equal(collector.flush().errors, 1);
});

test('the session limit rejects a join and counts one error', () => {
  const { sessions, collector, events } = makeFixture({ maxSessions: 1 });
  join(sessions, new FakeConn('1.1.1.1:1'));
  const late = new FakeConn('1.1.1.1:2');
  sessions.onPacket(late, joinWire(SCENARIO), 0);
  assert.equal(late.sent.length, 0);
  assert.equal(events.length, 1);
  assert.equal(collector.flush().errors, 1);
});

test('a closed connection ends its session once', () => {
  const { sessions, collector, events } = makeFixture();
  const conn = new FakeConn('1.1.1.1:1');
  const { session } = join(sessions, conn);
  sessions.onClose(conn);
  sessions.onClose(conn);
  assert.deepEqual(events.at(-1), ['leave', session]);
  assert.equal(events.filter(([name]) => name === 'leave').length, 1);
  const line = collector.flush();
  assert.equal(line.clients, 0);
  assert.equal(line.disconnects, 1);
});

test('a session without packets for 30 seconds is removed', () => {
  const { sessions, clock, events } = makeFixture();
  const quiet = new FakeConn('1.1.1.1:1');
  const active = new FakeConn('1.1.1.1:2');
  const quietId = join(sessions, quiet).session;
  const activeId = join(sessions, active).session;
  clock.now = IDLE_TIMEOUT_MS;
  sessions.onPacket(active, wirePacket({ session: activeId }), 0);
  clock.now = IDLE_TIMEOUT_MS + 1;
  sessions.removeIdle();
  assert.deepEqual(events.filter(([name]) => name === 'leave'), [['leave', quietId]]);
  assert.equal(quiet.isClosed, true);
  assert.equal(active.isClosed, false);
});

test('a non-binary frame counts one error', () => {
  const { sessions, collector } = makeFixture();
  sessions.onInvalid(new FakeConn('1.1.1.1:1'));
  assert.equal(collector.flush().errors, 1);
});

test('a drop by a game counts one error', () => {
  const { sessions, collector } = makeFixture();
  sessions.reject(3, 'too short');
  assert.equal(collector.flush().errors, 1);
});
