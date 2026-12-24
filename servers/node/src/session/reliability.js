import { ACK_DELAY_MS, FLAG_RELIABLE, RETRANSMIT_ATTEMPTS, RETRANSMIT_MS } from '../protocol/constants.js';

const RECEIVE_WINDOW_SIZE = 64;
const WORD_BITS = 32;
const ACK_BITS_COUNT = 32;
const OFFSET_ACK = 11;
const OFFSET_ACK_BITS = 15;
const OFFSET_SERVER_PROC_US = 27;

const NOTHING_DUE = Object.freeze({ resends: [], explicitAcks: [], sendAck: false, expired: false });
const EXPIRED = Object.freeze({ resends: [], explicitAcks: [], sendAck: false, expired: true });

/** True when `seq` is the ack itself or one of the 32 packets before it that `ackBits` marks. */
function covers({ ack, ackBits, seq }) {
  const behind = (ack - seq) >>> 0;
  if (behind === 0) return true;
  return behind <= ACK_BITS_COUNT && ((ackBits >>> (behind - 1)) & 1) === 1;
}

/**
 * The reliability state of one UDP session: sequence numbers, acks and resends. See SPEC "Reliability".
 * `clock()` returns milliseconds. A test can replace it.
 * The receive window holds 64 bits in two words: bit i is set when packet `highest - i` arrived.
 */
export class Reliability {
  #clock;
  #nextSeq = 0;
  #highest = 0;
  #windowLow = 0;
  #windowHigh = 0;
  #isAckPending = false;
  #lastSentAt;
  #pending = [];
  #explicitAcks = [];

  constructor(clock) {
    this.#clock = clock;
    this.#lastSentAt = clock();
  }

  /** The next sequence number of this sender. It starts at 1. */
  takeSeq() {
    this.#nextSeq = (this.#nextSeq + 1) >>> 0;
    return this.#nextSeq;
  }

  get ack() {
    return this.#highest;
  }

  get ackBits() {
    return ((this.#windowLow >>> 1) | (this.#windowHigh << (WORD_BITS - 1))) >>> 0;
  }

  /** Tells that a packet went out: it carries the ack, so no ack event is due. */
  markSent() {
    this.#lastSentAt = this.#clock();
    this.#isAckPending = false;
  }

  /** Keeps the wire form of a reliable packet for resend. */
  keep(seq, wire) {
    this.#pending.push({ seq, wire, lastSentAt: this.#clock(), resends: 0 });
  }

  /**
   * Reads the ack fields of a received packet and records its seq.
   * @returns {boolean} false for a duplicate
   */
  onReceive(packet) {
    this.#acknowledge(packet.ack, packet.ackBits);
    const isReliable = (packet.flags & FLAG_RELIABLE) !== 0;
    if (isReliable) this.#isAckPending = true;
    const isNew = this.#record(packet.seq);
    if (isReliable && ((this.#highest - packet.seq) | 0) > ACK_BITS_COUNT) this.#explicitAcks.push(packet.seq);
    return isNew;
  }

  /** Removes one packet from the resend queue. An explicit ack event calls it. */
  release(seq) {
    this.#pending = this.#pending.filter((entry) => entry.seq !== seq);
  }

  /** True while a resend, an ack event or an explicit ack can become due. */
  hasWork() {
    return this.#pending.length > 0 || this.#isAckPending || this.#explicitAcks.length > 0;
  }

  /**
   * Returns the wire packets to resend. It tells if an ack event is due or the session is dead.
   * @returns {{ resends: Buffer[], explicitAcks: number[], sendAck: boolean, expired: boolean }}
   */
  poll() {
    const now = this.#clock();
    const resends = this.#collectResends(now);
    if (resends === null) return EXPIRED;
    if (resends.length > 0) this.markSent();
    const explicitAcks = this.#explicitAcks;
    if (explicitAcks.length > 0) this.#explicitAcks = [];
    const sendAck = this.#isAckPending && now - this.#lastSentAt >= ACK_DELAY_MS;
    if (resends.length === 0 && explicitAcks.length === 0 && !sendAck) return NOTHING_DUE;
    return { resends, explicitAcks, sendAck, expired: false };
  }

  /** @returns {Buffer[] | null} null when a packet used all its resends */
  #collectResends(now) {
    const resends = [];
    for (const entry of this.#pending) {
      if (now - entry.lastSentAt < RETRANSMIT_MS) continue;
      if (entry.resends >= RETRANSMIT_ATTEMPTS) return null;
      entry.resends += 1;
      entry.lastSentAt = now;
      entry.wire.writeUInt32LE(this.#highest, OFFSET_ACK);
      entry.wire.writeUInt32LE(this.ackBits, OFFSET_ACK_BITS);
      entry.wire.writeUInt32LE(0, OFFSET_SERVER_PROC_US);
      resends.push(entry.wire);
    }
    return resends;
  }

  #acknowledge(ack, ackBits) {
    if (this.#pending.length === 0) return;
    this.#pending = this.#pending.filter((entry) => !covers({ ack, ackBits, seq: entry.seq }));
  }

  /** @returns {boolean} false when `seq` was seen before or is older than the receive window */
  #record(seq) {
    if (seq === 0) return true;
    if (this.#highest === 0) {
      this.#highest = seq;
      this.#windowLow = 1;
      this.#windowHigh = 0;
      return true;
    }
    const ahead = (seq - this.#highest) | 0;
    if (ahead > 0) {
      this.#advance(seq, ahead);
      return true;
    }
    const age = (this.#highest - seq) >>> 0;
    if (age >= RECEIVE_WINDOW_SIZE || this.#isSeen(age)) return false;
    this.#markSeen(age);
    return true;
  }

  #isSeen(age) {
    const word = age < WORD_BITS ? this.#windowLow : this.#windowHigh;
    return ((word >>> age % WORD_BITS) & 1) === 1;
  }

  #markSeen(age) {
    const bit = (1 << age % WORD_BITS) >>> 0;
    if (age < WORD_BITS) this.#windowLow = (this.#windowLow | bit) >>> 0;
    else this.#windowHigh = (this.#windowHigh | bit) >>> 0;
  }

  #advance(seq, shift) {
    this.#highest = seq;
    if (shift >= RECEIVE_WINDOW_SIZE) {
      this.#windowLow = 1;
      this.#windowHigh = 0;
    } else if (shift >= WORD_BITS) {
      this.#windowHigh = (this.#windowLow << (shift - WORD_BITS)) >>> 0;
      this.#windowLow = 1;
    } else {
      this.#windowHigh = ((this.#windowHigh << shift) | (this.#windowLow >>> (WORD_BITS - shift))) >>> 0;
      this.#windowLow = ((this.#windowLow << shift) | 1) >>> 0;
    }
  }
}
