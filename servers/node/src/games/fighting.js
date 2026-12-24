import { EventKind, FIGHTING_PLAYERS, FLAG_RELIABLE, MessageType, XORSHIFT32_SEED } from '../protocol/constants.js';
import {
  CHECKSUM_BYTES,
  RESULT_BYTES,
  RESULT_DIFFERENT,
  RESULT_SAME,
  checksumFields,
  desyncPayload,
  isValidInput,
  matchStartPayload,
  reliableEvent,
  resultReplyPayload,
} from './fighting-wire.js';

const MAX_WAITING_FRAMES = 8;
const REASON_INVALID_INPUT = 'fighting input payload is not valid';
const REASON_INVALID_CHECKSUM = 'fighting checksum payload is not valid';
const REASON_INVALID_RESULT = 'fighting result payload is not valid';
const REASON_EMPTY_EVENT = 'fighting event has no kind byte';
const REASON_UNKNOWN_EVENT = 'fighting event kind is not accepted from a client';

/**
 * Relays inputs between two players and compares their checksums and results. It does not simulate the game.
 * The handlers read (packet, slot, recvAt): the slot is the place of the sender in the match.
 */
export class Fighting {
  #output;
  #desyncs;
  #seed;
  #players = [];
  #waiting = [];
  #results = [null, null];
  #isResultSent = false;
  #typeHandlers;
  #eventHandlers;

  /**
   * @param {{ output: import('../match/match.js').PlayerOutput, desyncs: { addDesync(): void }, matchId: number }} options
   * The seed is the match ID XOR the xorshift32 seed.
   */
  constructor({ output, desyncs, matchId }) {
    this.#output = output;
    this.#desyncs = desyncs;
    this.#seed = (matchId ^ XORSHIFT32_SEED) >>> 0;
    this.#typeHandlers = new Map([
      [MessageType.INPUT, (packet, slot, recvAt) => this.#onInput(packet, slot, recvAt)],
      [MessageType.EVENT, (packet, slot, recvAt) => this.#onEvent(packet, slot, recvAt)],
      [MessageType.RESULT, (packet, slot, recvAt) => this.#onResult(packet, slot, recvAt)],
    ]);
    this.#eventHandlers = new Map([
      [EventKind.CHECKSUM, (packet, slot, recvAt) => this.#onChecksum(packet, slot, recvAt)],
      [EventKind.ACK, () => {}],
    ]);
  }

  onJoin(player) {
    if (this.#players.length >= FIGHTING_PLAYERS) return;
    this.#players.push({ id: player, isPresent: true });
    if (this.#players.length === FIGHTING_PLAYERS) this.#startMatch();
  }

  onLeave(player) {
    const slot = this.#slotOf(player);
    if (slot >= 0) this.#players[slot].isPresent = false;
  }

  onPacket(player, packet, recvAt) {
    const slot = this.#slotOf(player);
    const handler = this.#typeHandlers.get(packet.type);
    if (slot < 0 || handler === undefined) return;
    handler(packet, slot, recvAt);
  }

  #startMatch() {
    for (let slot = 0; slot < this.#players.length; slot += 1) {
      this.#sendToSlot(slot, reliableEvent(matchStartPayload({ slot, seed: this.#seed })), undefined);
    }
  }

  #reject(slot, reason) {
    this.#output.reject(this.#players[slot].id, reason);
  }

  #slotOf(player) {
    return this.#players.findIndex((candidate) => candidate.id === player);
  }

  #sendToSlot(slot, message, recvAt) {
    const target = this.#players[slot];
    if (target === undefined || !target.isPresent) return;
    this.#output.send(target.id, message, recvAt);
  }

  /** Sends the message to both players with the client time of the packet that caused it. */
  #broadcast(message, trigger) {
    const copy = { ...message, clientTime: trigger.packet.clientTime };
    for (let slot = 0; slot < this.#players.length; slot += 1) this.#sendToSlot(slot, copy, trigger.recvAt);
  }

  #onInput(packet, slot, recvAt) {
    if (!isValidInput(packet.payload)) {
      this.#reject(slot, REASON_INVALID_INPUT);
      return;
    }
    const relayed = { type: MessageType.INPUT, clientTime: packet.clientTime, payload: packet.payload };
    this.#sendToSlot(FIGHTING_PLAYERS - 1 - slot, relayed, recvAt);
  }

  #onEvent(packet, slot, recvAt) {
    const { payload } = packet;
    if (payload.length === 0) {
      this.#reject(slot, REASON_EMPTY_EVENT);
      return;
    }
    const handler = this.#eventHandlers.get(payload[0]);
    if (handler === undefined) {
      this.#reject(slot, REASON_UNKNOWN_EVENT);
      return;
    }
    handler(packet, slot, recvAt);
  }

  #onChecksum(packet, slot, recvAt) {
    if (packet.payload.length !== CHECKSUM_BYTES) {
      this.#reject(slot, REASON_INVALID_CHECKSUM);
      return;
    }
    const { frame, hash } = checksumFields(packet.payload);
    const index = this.#waiting.findIndex((entry) => entry.frame === frame);
    if (index < 0) {
      this.#holdChecksum({ frame, hash, slot });
      return;
    }
    const first = this.#waiting[index];
    if (first.slot === slot) return;
    this.#waiting.splice(index, 1);
    if (first.hash === hash) return;
    this.#desyncs.addDesync();
    this.#broadcast(reliableEvent(desyncPayload(frame)), { packet, recvAt });
  }

  #holdChecksum(entry) {
    this.#waiting.push(entry);
    if (this.#waiting.length > MAX_WAITING_FRAMES) this.#waiting.shift();
  }

  #onResult(packet, slot, recvAt) {
    if (packet.payload.length !== RESULT_BYTES) {
      this.#reject(slot, REASON_INVALID_RESULT);
      return;
    }
    if (this.#results[slot] === null) this.#results[slot] = Buffer.from(packet.payload);
    this.#finishIfComplete({ packet, recvAt });
  }

  #finishIfComplete(trigger) {
    const [first, second] = this.#results;
    if (first === null || second === null || this.#isResultSent) return;
    this.#isResultSent = true;
    let status = RESULT_SAME;
    if (!first.equals(second)) {
      status = RESULT_DIFFERENT;
      this.#desyncs.addDesync();
    }
    const reply = { type: MessageType.RESULT, flags: FLAG_RELIABLE, payload: resultReplyPayload({ status, first }) };
    this.#broadcast(reply, trigger);
  }
}
