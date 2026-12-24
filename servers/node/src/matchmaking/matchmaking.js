import { WarnLimiter } from '../applog/applog.js';
import { Match } from '../match/match.js';

const REASON_NO_MATCH = 'player has no match';
const REASON_MATCH_STOPPED = 'match is stopped';

/** One match and the count of its players. A leaving player does not free a place. */
class Room {
  constructor(match) {
    this.match = match;
    this.joined = 0;
    this.present = 0;
  }
}

/**
 * Puts players in the open match in order of arrival. The open match closes when it holds
 * `playersPerMatch` players. The next player opens a new match.
 */
export class Matchmaker {
  #factory;
  #playersPerMatch;
  #collector;
  #dropped;
  #rooms = new Map();
  #open = null;

  /**
   * @param {{ factory: () => object, playersPerMatch: number, collector: object, logger: object }} options
   * `factory` makes the game of one new match.
   */
  constructor({ factory, playersPerMatch, collector, logger }) {
    this.#factory = factory;
    this.#playersPerMatch = playersPerMatch;
    this.#collector = collector;
    this.#dropped = new WarnLimiter(logger);
  }

  onJoin(player) {
    if (this.#open === null) this.#open = new Room(new Match(this.#factory()));
    const target = this.#open;
    target.joined += 1;
    target.present += 1;
    this.#rooms.set(player, target);
    if (target.joined >= this.#playersPerMatch) this.#open = null;
    target.match.join(player);
  }

  onPacket(player, packet, recvAt) {
    const found = this.#rooms.get(player);
    if (found === undefined) {
      this.#drop(REASON_NO_MATCH, player);
      return;
    }
    if (!found.match.deliver(player, packet, recvAt)) this.#drop(REASON_MATCH_STOPPED, player);
  }

  onLeave(player) {
    const found = this.#rooms.get(player);
    if (found === undefined) return;
    this.#rooms.delete(player);
    found.present -= 1;
    found.match.leave(player);
    if (found.present > 0) return;
    if (this.#open === found) this.#open = null;
    found.match.stop();
  }

  #drop(reason, player) {
    this.#collector.addError();
    this.#dropped.warn('packet dropped', { reason, session: player });
  }
}
