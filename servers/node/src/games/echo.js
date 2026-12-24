import { MessageType } from '../protocol/constants.js';

/** Sends every ping back unchanged. */
export class Echo {
  #output;

  /** @param {import('../match/match.js').PlayerOutput} output */
  constructor(output) {
    this.#output = output;
  }

  onJoin() {}

  onLeave() {}

  onPacket(player, packet, recvAt) {
    if (packet.type !== MessageType.PING) return;
    this.#output.send(player, { type: MessageType.PING, clientTime: packet.clientTime, payload: packet.payload }, recvAt);
  }
}
