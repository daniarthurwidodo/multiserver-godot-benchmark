import { MessageType, ROOM_SENDER_BYTES } from '../protocol/constants.js';

const REASON_PAYLOAD_TOO_SHORT = 'room ping payload shorter than the sender session';

/** Sends every ping to every member of the room, including the sender, in join order. */
export class Room {
  #output;
  #members = [];

  /** @param {import('../match/match.js').PlayerOutput} output */
  constructor(output) {
    this.#output = output;
  }

  onJoin(player) {
    this.#members.push(player);
  }

  onLeave(player) {
    const index = this.#members.indexOf(player);
    if (index >= 0) this.#members.splice(index, 1);
  }

  onPacket(player, packet, recvAt) {
    if (packet.type !== MessageType.PING) return;
    if (packet.payload.length < ROOM_SENDER_BYTES) {
      this.#output.reject(player, REASON_PAYLOAD_TOO_SHORT);
      return;
    }
    const message = { type: MessageType.PING, clientTime: packet.clientTime, payload: packet.payload };
    for (const member of this.#members) this.#output.send(member, message, recvAt);
  }
}
