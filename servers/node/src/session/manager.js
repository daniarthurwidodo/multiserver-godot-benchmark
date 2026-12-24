import { WarnLimiter } from '../applog/applog.js';
import { PacketError, decode, encode } from '../protocol/codec.js';
import { MESSAGE_TYPE_NAMES, MessageType, VERSION } from '../protocol/constants.js';
import { nowMs } from '../transport/clock.js';

export const IDLE_TIMEOUT_MS = 30_000;
export const MAX_SESSIONS = 200_000;
const IDLE_SWEEP_INTERVAL_MS = 1000;
const MICROS_PER_MS = 1000;
const MAX_U32 = 0xffffffff;
const EMPTY_PAYLOAD = Buffer.alloc(0);

const REASON_INVALID_PACKET = 'invalid packet: ';
const REASON_NON_BINARY = 'non-binary WebSocket frame';
const REASON_OTHER_SCENARIO = 'join for another scenario';
const REASON_SESSION_LIMIT = 'session limit reached';
const REASON_UNKNOWN_SESSION = 'unknown session';
const REASON_OTHER_REMOTE = 'session used from another remote';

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

  onPacket(conn, data, recvAt) {
    this.#collector.addPacketIn(data.length);
    let packet;
    try {
      packet = decode(data);
    } catch (error) {
      if (!(error instanceof PacketError)) throw error;
      this.#reject(REASON_INVALID_PACKET + error.message, conn, { bytes: data.length });
      return;
    }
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
    const created = { id: this.#allocateId(), conn, outSeq: 0, lastSeen: this.#now() };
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
    this.#listener.onPacket(found.id, packet, recvAt);
  }

  #send(target, message, recvAt) {
    target.outSeq = (target.outSeq + 1) >>> 0;
    let serverProcUs = 0;
    if (recvAt !== undefined) {
      serverProcUs = Math.min(Math.max(0, Math.floor((this.#now() - recvAt) * MICROS_PER_MS)), MAX_U32);
      this.#collector.recordProc(serverProcUs);
    }
    const packet = {
      version: VERSION,
      type: message.type,
      flags: 0,
      session: target.id,
      seq: target.outSeq,
      ack: 0,
      ackBits: 0,
      clientTime: message.clientTime,
      serverProcUs,
      payload: message.payload,
    };
    this.#write(target, packet);
  }

  #write(target, packet) {
    try {
      const wire = encode(packet);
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
    this.#collector.addClients(-1);
    this.#collector.addDisconnect();
    this.#logger.debug('session removed', { session: target.id, remote: target.conn.remote });
    this.#listener.onLeave(target.id);
    target.conn.close();
  }
}
