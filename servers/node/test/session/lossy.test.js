import assert from 'node:assert/strict';
import { test } from 'node:test';
import { decode, encode } from '../../src/protocol/codec.js';
import {
  EventKind,
  FLAG_RELIABLE,
  MessageType,
  SCENARIO_IDS,
  VERSION,
} from '../../src/protocol/constants.js';
import { Reliability } from '../../src/session/reliability.js';
import { SessionManager } from '../../src/session/manager.js';
import { FakeConn, joinWire, makeCollector, makeRandom, makeSilentLogger } from '../helpers.js';

// AC4: with 5% loss in both directions every reliable message arrives exactly once.
// One message each step is 100 packets each second in each direction. The ack_bits field covers
// 32 packets, so a much higher rate would stop an ack for a packet that was lost twice.
const LOSS_RATE = 0.05;
const LOSS_SEED = 20260101;
const MESSAGES_PER_DIRECTION = 2000;
const STEP_MS = 10;
const MAX_STEPS = 4000;
const CLIENT_COUNT = 2;
const MESSAGE_PAYLOAD_BYTES = 5;
const NO_RECEIVE_TIME = undefined;

class LossyLink {
  dropped = 0;
  #random = makeRandom(LOSS_SEED);

  drops() {
    const isDropped = this.#random() < LOSS_RATE;
    if (isDropped) this.dropped += 1;
    return isDropped;
  }
}

/** The server's view of one client. A packet to the client can get lost. */
class LossyConn extends FakeConn {
  constructor(remote, link) {
    super(remote, true);
    this.link = link;
    this.inbox = [];
  }

  send(data) {
    if (!this.link.drops()) this.inbox.push(Buffer.from(data));
  }
}

const messagePayload = (index) => {
  const payload = Buffer.alloc(MESSAGE_PAYLOAD_BYTES);
  payload[0] = EventKind.MATCH_START;
  payload.writeUInt32LE(index, 1);
  return payload;
};

const isMessage = (packet) =>
  (packet.flags & FLAG_RELIABLE) !== 0 && packet.payload.length === MESSAGE_PAYLOAD_BYTES && packet.payload[0] === EventKind.MATCH_START;

class LossyClient {
  received = new Map();
  #manager;
  #conn;
  #state;
  #sessionId;

  constructor({ manager, conn, clock, sessionId }) {
    this.#manager = manager;
    this.#conn = conn;
    this.#state = new Reliability(() => clock.now);
    this.#sessionId = sessionId;
  }

  #transmit(wire) {
    if (!this.#conn.link.drops()) this.#manager.onPacket(this.#conn, wire, NO_RECEIVE_TIME);
  }

  #stampAndTransmit({ type, flags, payload }) {
    const seq = this.#state.takeSeq();
    const packet = {
      version: VERSION, type, flags, session: this.#sessionId, seq, ack: this.#state.ack, ackBits: this.#state.ackBits,
      clientTime: 0n, serverProcUs: 0, payload,
    };
    const wire = encode(packet);
    this.#state.markSent();
    if (flags === FLAG_RELIABLE) this.#state.keep(seq, wire);
    this.#transmit(wire);
  }

  sendMessage(index) {
    this.#stampAndTransmit({ type: MessageType.EVENT, flags: FLAG_RELIABLE, payload: messagePayload(index) });
  }

  receiveAll() {
    for (const wire of this.#conn.inbox) {
      const packet = decode(wire);
      const isNew = this.#state.onReceive(packet);
      this.#releaseExplicitAck(packet);
      if (!isNew || !isMessage(packet)) continue;
      const index = packet.payload.readUInt32LE(1);
      this.received.set(index, (this.received.get(index) ?? 0) + 1);
    }
    this.#conn.inbox = [];
  }

  #releaseExplicitAck(packet) {
    const isExplicit = packet.type === MessageType.EVENT && packet.payload.length === MESSAGE_PAYLOAD_BYTES;
    if (isExplicit && packet.payload[0] === EventKind.ACK) this.#state.release(packet.payload.readUInt32LE(1));
  }

  service() {
    const result = this.#state.poll();
    assert.equal(result.expired, false, 'client session expired');
    for (const wire of result.resends) this.#transmit(wire);
    for (const seq of result.explicitAcks) {
      const payload = Buffer.alloc(MESSAGE_PAYLOAD_BYTES);
      payload[0] = EventKind.ACK;
      payload.writeUInt32LE(seq, 1);
      this.#stampAndTransmit({ type: MessageType.EVENT, flags: 0, payload });
    }
    if (result.sendAck) this.#stampAndTransmit({ type: MessageType.EVENT, flags: 0, payload: Buffer.from([EventKind.ACK]) });
  }
}

function makeScene() {
  const clock = { now: 1000 };
  const link = new LossyLink();
  const serverReceived = new Map();
  const disconnects = [];
  const manager = new SessionManager({
    scenario: SCENARIO_IDS.fighting, collector: makeCollector(), logger: makeSilentLogger(), now: () => clock.now,
  });
  manager.setListener({
    onJoin: (player) => serverReceived.set(player, new Map()),
    onLeave: (player) => disconnects.push(player),
    onPacket: (player, packet) => {
      if (!isMessage(packet)) return;
      const counts = serverReceived.get(player);
      const index = packet.payload.readUInt32LE(1);
      counts.set(index, (counts.get(index) ?? 0) + 1);
    },
  });
  const clients = [];
  for (let number = 0; number < CLIENT_COUNT; number += 1) {
    const conn = new LossyConn(`10.0.0.1:${5000 + number}`, link);
    manager.onPacket(conn, joinWire(SCENARIO_IDS.fighting), NO_RECEIVE_TIME);
    const sessionId = [...serverReceived.keys()].at(-1);
    conn.inbox = [];
    clients.push(new LossyClient({ manager, conn, clock, sessionId }));
  }
  return { clock, link, manager, clients, serverReceived, disconnects };
}

test('every reliable message arrives once with 5% loss in both directions', () => {
  const scene = makeScene();
  const sessionIds = [...scene.serverReceived.keys()];
  assert.equal(sessionIds.length, CLIENT_COUNT);
  const isDone = () =>
    scene.clients.every((client) => client.received.size >= MESSAGES_PER_DIRECTION) &&
    sessionIds.every((id) => scene.serverReceived.get(id).size >= MESSAGES_PER_DIRECTION);
  for (let step = 0; step < MAX_STEPS && !isDone(); step += 1) {
    scene.clock.now += STEP_MS;
    if (step < MESSAGES_PER_DIRECTION) {
      scene.clients.forEach((client, number) => {
        client.sendMessage(step);
        scene.manager.send(sessionIds[number], { type: MessageType.EVENT, flags: FLAG_RELIABLE, payload: messagePayload(step) }, NO_RECEIVE_TIME);
      });
    }
    for (const client of scene.clients) {
      client.receiveAll();
      client.service();
    }
    scene.manager.pollReliable();
  }
  assert.ok(scene.link.dropped > 0, 'the link dropped no packet, the test proves nothing');
  assert.deepEqual(scene.disconnects, []);
  const countsToCheck = [...scene.clients.map((client) => client.received), ...sessionIds.map((id) => scene.serverReceived.get(id))];
  for (const counts of countsToCheck) {
    assert.equal(counts.size, MESSAGES_PER_DIRECTION);
    for (const [index, count] of counts) assert.equal(count, 1, `message ${index} arrived ${count} times`);
  }
});
