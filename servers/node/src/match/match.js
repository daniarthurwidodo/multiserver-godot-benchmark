/**
 * The rule set of one match. Only its Match calls it.
 * @typedef {object} Game
 * @property {(player: number) => void} onJoin
 * @property {(player: number) => void} onLeave
 * @property {(player: number, packet: object, recvAt?: number) => void} onPacket
 */

/**
 * Sends a message to one player. `recvAt` is the arrival time of the packet that caused the reply.
 * `reject` drops a packet of the player and counts one error.
 * @typedef {object} PlayerOutput
 * @property {(player: number, message: object, recvAt?: number) => void} send
 * @property {(player: number, reason: string) => void} reject
 */

/**
 * One match. The event loop runs one event at a time, so the game never runs in two places at once.
 * A stopped match ignores every event.
 */
export class Match {
  #game;
  #isStopped = false;

  /** @param {Game} game */
  constructor(game) {
    this.#game = game;
  }

  join(player) {
    if (!this.#isStopped) this.#game.onJoin(player);
  }

  leave(player) {
    if (!this.#isStopped) this.#game.onLeave(player);
  }

  /** @returns {boolean} false when the match is stopped */
  deliver(player, packet, recvAt) {
    if (this.#isStopped) return false;
    this.#game.onPacket(player, packet, recvAt);
    return true;
  }

  stop() {
    this.#isStopped = true;
  }

  get isStopped() {
    return this.#isStopped;
  }
}
