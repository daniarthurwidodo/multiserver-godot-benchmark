import { WarnLimiter } from '../applog/applog.js';
import { PacketError, ZERO_CLIENT_TIME, decode, encode } from '../protocol/codec.js';
import {
  ACK_DELAY_MS,
  EventKind,
  FLAG_RELIABLE,
  MESSAGE_TYPE_NAMES,
  MessageType,
  SCENARIO_IDS,
  VERSION,
} from '../protocol/constants.js';
import { nowMs } from '../transport/clock.js';
import { Reliability } from './reliability.js';

export const IDLE_TIMEOUT_MS = 30_000;
export const MAX_SESSIONS = 200_000;
const IDLE_SWEEP_INTERVAL_MS = 1000;
const MICROS_PER_MS = 1000;
const MAX_U32 = 0xffffffff;
const EMPTY_PAYLOAD = Buffer.alloc(0);
const RELIABILITY_TICK_MS = ACK_DELAY_MS / 2;
const ACK_EVENT_SEQ_BYTES = 4;
const ACK_EVENT_KIND_BYTES = 1;
// The scenarios that use the UDP reliability layer. See SPEC "Reliability".
const RELIABLE_SCENARIOS = new Set([SCENARIO_IDS.fighting]);
const ACK_EVENT_PAYLOAD = Buffer.from([EventKind.ACK]);

const REASON_INVALID_PACKET = 'invalid packet: ';
const REASON_NON_BINARY = 'non-binary WebSocket frame';
const REASON_OTHER_SCENARIO = 'join for another scenario';
const REASON_SESSION_LIMIT = 'session limit reached';
const REASON_UNKNOWN_SESSION = 'unknown session';
const REASON_OTHER_REMOTE = 'session used from another remote';
const REASON_ACK_PAYLOAD = 'ack event payload is not valid';

/** The ack event payload for one seq: the kind byte and the seq (u32, little-endian). */
function explicitAckPayload(seq) {
  const payload = Buffer.alloc(ACK_EVENT_KIND_BYTES + ACK_EVENT_SEQ_BYTES);
  payload[0] = EventKind.ACK;
  payload.writeUInt32LE(seq, ACK_EVENT_KIND_BYTES);
  return payload;
}

/**
 * Receives the events of valid sessions. Matchmaking implements it.
 * @typedef {object} SessionListener
 * @property {(player: number) => void} onJoin
 * @property {(player: number, packet: object, recvAt: number) => void} onPacket
 * @property {(player: number) => void} onLeave
 */

/**
 * Owns the player sessions. It checks every packet before a game sees it.
 * It handles the transport events `onPacket`, `onInvalid`, `onClose` and `onSendError`.
 * It is the PlayerOutput of the games.
 */
export class SessionManager {
  #scenario;
  #collector;
  #logger;
  #now;
  #maxSessions;
  #warnings;
  #listener = null;
  #byId = new Map();
  #byKey = new Map();
  #nextId = 0;
  #sweeper = null;
  #reliabilityTimer = null;
  #useReliable;
  #reliableActive = new Set();

  /**
   * @param {{ scenario: number, collector: object, logger: object, now?: () => number, maxSessions?: number }} options
   */
  constructor({ scenario, collector, logger, now = nowMs, maxSessions = MAX_SESSIONS }) {
    this.#scenario = scenario;
    this.#collector = collector;
    this.#logger = logger;
    this.#now = now;
    this.#maxSessions = maxSessions;
    this.#warnings = new WarnLimiter(logger);
    this.#useReliable = RELIABLE_SCENARIOS.has(scenario);
  }

  /** @param {SessionListener} listener */
  setListener(listener) {
    this.#listener = listener;
  }

  startSweeper() {
    this.#sweeper = setInterval(() => this.removeIdle(), IDLE_SWEEP_INTERVAL_MS);
  }

  stopSweeper() {
    clearInterval(this.#sweeper);
  }

  /** Starts the resend and ack timer of the UDP sessions. Scenarios without reliability do nothing. */
  startReliability() {
    if (!this.#useReliable) return;
    this.#reliabilityTimer = setInterval(() => this.pollReliable(), RELIABILITY_TICK_MS);
  }

  stopReliability() {
    clearInterval(this.#reliabilityTimer);
  }

  onPacket(conn, data, recvAt) {
    let packet;
    try {
      packet = decode(data);
    } catch (error) {
      if (!(error instanceof PacketError)) throw error;
      this.#collector.addPacketIn(data.length);
      this.#reject(REASON_INVALID_PACKET + error.message, conn, { bytes: data.length });
      return;
    }
    if (this.#isDuplicate(conn, packet)) return;
    this.#collector.addPacketIn(data.length);
    if (packet.type === MessageType.JOIN) {
      this.#handleJoin(conn, packet, recvAt);
      return;
    }
    this.#handleSessionPacket(conn, packet, recvAt);
  }

  onInvalid(conn) {
    this.#reject(REASON_NON_BINARY, conn, {});
  }

  onClose(conn) {
    const found = this.#byKey.get(conn.key);
    if (found !== undefined && found.conn === conn) this.#remove(found);
  }

  onSendError(conn, error) {
    this.#collector.addError();
    this.#warnings.warn('send failed', { remote: conn.remote, error: error.message });
  }

  /** Sends a message to a player. `recvAt` is the arrival time of the packet that caused it. */
  send(player, message, recvAt) {
    const found = this.#byId.get(player);
    if (found !== undefined) this.#send(found, message, recvAt);
  }

  /** Counts one error for a packet that a game dropped. */
  reject(player, reason) {
    this.#collector.addError();
    this.#warnings.warn('packet rejected', { reason, session: player });
  }

  removeIdle() {
    const cutoff = this.#now() - IDLE_TIMEOUT_MS;
    for (const candidate of this.#byId.values()) {
      if (candidate.lastSeen < cutoff) this.#remove(candidate);
    }
  }

  #reject(reason, conn, fields) {
    this.#collector.addError();
    this.#warnings.warn('packet rejected', { reason, remote: conn.remote, ...fields });
  }

  #handleJoin(conn, packet, recvAt) {
    if (packet.payload[0] !== this.#scenario) {
      this.#reject(REASON_OTHER_SCENARIO, conn, { got: packet.payload[0], want: this.#scenario });
      return;
    }
    const joined = this.#findOrCreate(conn);
    if (joined === null) {
      this.#reject(REASON_SESSION_LIMIT, conn, {});
      return;
    }
    this.#send(joined, { type: MessageType.WELCOME, clientTime: packet.clientTime, payload: EMPTY_PAYLOAD }, recvAt);
  }

  #findOrCreate(conn) {
    const existing = this.#byKey.get(conn.key);
    if (existing !== undefined) {
      existing.lastSeen = this.#now();
      return existing;
    }
    if (this.#byId.size >= this.#maxSessions) return null;
    const created = this.#createSession(conn);
    this.#listener.onJoin(created.id);
    return created;
  }

  #createSession(conn) {
    const reliability = this.#useReliable && conn.isLossy ? new Reliability(this.#now) : null;
    const created = { id: this.#allocateId(), conn, outSeq: 0, lastSeen: this.#now(), reliability };
    this.#byId.set(created.id, created);
    this.#byKey.set(conn.key, created);
    this.#collector.addClients(1);
    this.#logger.debug('session created', { session: created.id, remote: conn.remote });
    return created;
  }

  // Skips 0, which means "no session" on the wire, and IDs in use after a wrap.
  // The caller checked the session limit, so a free ID exists.
  #allocateId() {
    do {
      this.#nextId = (this.#nextId + 1) >>> 0;
    } while (this.#nextId === 0 || this.#byId.has(this.#nextId));
    return this.#nextId;
  }

  #handleSessionPacket(conn, packet, recvAt) {
    const found = this.#byId.get(packet.session);
    if (found === undefined) {
      this.#reject(REASON_UNKNOWN_SESSION, conn, { session: packet.session, type: MESSAGE_TYPE_NAMES[packet.type] });
      return;
    }
    if (found.conn.key !== conn.key) {
      this.#reject(REASON_OTHER_REMOTE, conn, { session: packet.session });
      return;
    }
    found.lastSeen = this.#now();
    if (this.#handleAckEvent(found, packet)) return;
    this.#listener.onPacket(found.id, packet, recvAt);
  }

  /** Reads the ack fields of a packet and tells if the session saw its seq before. A duplicate counts as nothing. */
  #isDuplicate(conn, packet) {
    if (!this.#useReliable || packet.type === MessageType.JOIN) return false;
    const found = this.#byId.get(packet.session);
    if (found === undefined || found.reliability === null || found.conn.key !== conn.key) return false;
    const isNew = found.reliability.onReceive(packet);
    this.#trackActive(found);
    return !isNew;
  }

  /**
   * Reads an ack event of a UDP session. The game never sees it.
   * The payload is the kind byte alone, or the kind byte and the seq that the sender can release.
   */
  #handleAckEvent(found, packet) {
    const isAck = packet.type === MessageType.EVENT && packet.payload.length > 0 && packet.payload[0] === EventKind.ACK;
    if (found.reliability === null || !isAck) return false;
    const extraBytes = packet.payload.length - ACK_EVENT_KIND_BYTES;
    if (extraBytes === ACK_EVENT_SEQ_BYTES) {
      found.reliability.release(packet.payload.readUInt32LE(ACK_EVENT_KIND_BYTES));
    } else if (extraBytes !== 0) {
      this.#reject(REASON_ACK_PAYLOAD, found.conn, { session: found.id, bytes: packet.payload.length });
    }
    return true;
  }

  #trackActive(target) {
    if (target.reliability !== null && target.reliability.hasWork()) this.#reliableActive.add(target);
  }

  /** Resends reliable packets and sends ack events when they are due. The timer calls it. */
  pollReliable() {
    for (const target of this.#reliableActive) this.#service(target);
  }

  #service(target) {
    const result = target.reliability.poll();
    if (result.expired) {
      this.#logger.warn('session ended: reliable packet not acknowledged', { session: target.id, remote: target.conn.remote });
      this.#remove(target);
      return;
    }
    for (const wire of result.resends) this.#writeWire(target, wire);
    for (const seq of result.explicitAcks) this.#send(target, { type: MessageType.EVENT, payload: explicitAckPayload(seq) });
    if (result.sendAck) this.#send(target, { type: MessageType.EVENT, payload: ACK_EVENT_PAYLOAD });
    if (!target.reliability.hasWork()) this.#reliableActive.delete(target);
  }

  #send(target, message, recvAt) {
    const packet = {
      version: VERSION,
      type: message.type,
      flags: message.flags ?? 0,
      session: target.id,
      seq: 0,
      ack: 0,
      ackBits: 0,
      clientTime: message.clientTime ?? ZERO_CLIENT_TIME,
      serverProcUs: 0,
      payload: message.payload,
    };
    this.#stamp(target, packet);
    if (recvAt !== undefined) {
      packet.serverProcUs = Math.min(Math.max(0, Math.floor((this.#now() - recvAt) * MICROS_PER_MS)), MAX_U32);
      this.#collector.recordProc(packet.serverProcUs);
    }
    this.#write(target, packet);
  }

  /** Gives the packet its seq and, on a UDP session with reliability, its ack fields. */
  #stamp(target, packet) {
    const reliability = target.reliability;
    if (reliability === null) {
      target.outSeq = (target.outSeq + 1) >>> 0;
      packet.seq = target.outSeq;
      return;
    }
    packet.seq = reliability.takeSeq();
    packet.ack = reliability.ack;
    packet.ackBits = reliability.ackBits;
  }

  #write(target, packet) {
    try {
      const wire = encode(packet);
      this.#keepForResend(target, packet, wire);
      target.conn.send(wire);
      this.#collector.addPacketOut(wire.length);
    } catch (error) {
      this.onSendError(target.conn, error);
    }
  }

  #keepForResend(target, packet, wire) {
    const reliability = target.reliability;
    if (reliability === null) return;
    reliability.markSent();
    if ((packet.flags & FLAG_RELIABLE) === 0) return;
    reliability.keep(packet.seq, wire);
    this.#reliableActive.add(target);
  }

  /** Sends a resend. It keeps the seq and counts as a sent packet. */
  #writeWire(target, wire) {
    try {
      target.conn.send(wire);
      this.#collector.addPacketOut(wire.length);
    } catch (error) {
      this.onSendError(target.conn, error);
    }
  }

  #remove(target) {
    if (this.#byId.get(target.id) !== target) return;
    this.#byId.delete(target.id);
    this.#byKey.delete(target.conn.key);
    this.#reliableActive.delete(target);
    this.#collector.addClients(-1);
    this.#collector.addDisconnect();
    this.#logger.debug('session removed', { session: target.id, remote: target.conn.remote });
    this.#listener.onLeave(target.id);
    target.conn.close();
  }
}
