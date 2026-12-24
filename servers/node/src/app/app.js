import { Collector } from '../metrics/collector.js';
import { LineWriter } from '../metrics/line-writer.js';
import { ProcessSampler } from '../metrics/sampler.js';
import { Echo } from '../games/echo.js';
import { Fighting } from '../games/fighting.js';
import { Room } from '../games/room.js';
import { Matchmaker } from '../matchmaking/matchmaking.js';
import { FIGHTING_PLAYERS, ROOM_SIZE, SCENARIO_IDS } from '../protocol/constants.js';
import { SessionManager } from '../session/manager.js';
import { listenUdp } from '../transport/udp.js';
import { listenWs } from '../transport/ws.js';

// A new scenario needs one line here and one file in games.
const SCENARIO_SETUPS = Object.freeze({
  [SCENARIO_IDS.echo]: { build: ({ output }) => new Echo(output), playersPerMatch: 1 },
  [SCENARIO_IDS.room]: { build: ({ output }) => new Room(output), playersPerMatch: ROOM_SIZE },
  [SCENARIO_IDS.fighting]: { build: (parts) => new Fighting(parts), playersPerMatch: FIGHTING_PLAYERS },
});

/**
 * @typedef {object} Config
 * @property {string} lang
 * @property {string} scenario
 * @property {string} udpAddress
 * @property {string} wsAddress
 * @property {string} metricsPath
 */

function findSetup(scenarioName) {
  const scenarioId = Object.hasOwn(SCENARIO_IDS, scenarioName) ? SCENARIO_IDS[scenarioName] : undefined;
  const setup = SCENARIO_SETUPS[scenarioId];
  if (setup === undefined) throw new Error(`unknown scenario "${scenarioName}": use echo, room or fighting`);
  return { scenarioId, setup };
}

function createGameParts({ config, logger }) {
  const { scenarioId, setup } = findSetup(config.scenario);
  const sampler = new ProcessSampler();
  const collector = new Collector({ lang: config.lang, scenario: config.scenario, sampler });
  const sessions = new SessionManager({ scenario: scenarioId, collector, logger });
  let matchCount = 0;
  const factory = () => {
    matchCount += 1;
    return setup.build({ output: sessions, desyncs: collector, matchId: matchCount });
  };
  sessions.setListener(new Matchmaker({ factory, playersPerMatch: setup.playersPerMatch, collector, logger }));
  return { sessions, collector };
}

async function openStep(description, open) {
  try {
    return await open();
  } catch (error) {
    throw new Error(`${description}: ${error.message}`, { cause: error });
  }
}

/** Runs the cleanup steps in reverse order. A failed step is logged and the others still run. */
async function runCleanups({ cleanups, logger }) {
  for (const cleanup of cleanups.reverse()) {
    try {
      await cleanup();
    } catch (error) {
      logger.warn('cleanup failed', { error: error.message });
    }
  }
}

/** A running server. `stop` closes the sockets, writes the last metrics line and closes the metrics file. */
class RunningApp {
  #udp;
  #ws;
  #sessions;
  #collector;
  #writer;
  #isStopped = false;

  constructor({ udp, ws, sessions, collector, writer }) {
    this.#udp = udp;
    this.#ws = ws;
    this.#sessions = sessions;
    this.#collector = collector;
    this.#writer = writer;
  }

  udpAddress() {
    return this.#udp.address();
  }

  wsAddress() {
    return this.#ws.address();
  }

  async stop() {
    if (this.#isStopped) return;
    this.#isStopped = true;
    this.#sessions.stopSweeper();
    this.#sessions.stopReliability();
    await this.#udp.close();
    await this.#ws.close();
    this.#collector.stop();
    this.#writer.close();
  }
}

/**
 * Starts the server: sockets, metrics file, session sweeper and metrics timer.
 * It returns when the server is ready.
 * @param {{ config: Config, logger: object }} options
 * @returns {Promise<RunningApp>}
 */
export async function startApp({ config, logger }) {
  const { sessions, collector } = createGameParts({ config, logger });
  logger.info('server starting', { config });
  const cleanups = [];
  try {
    const handler = sessions;
    const udp = await openStep('listen UDP', () => listenUdp({ address: config.udpAddress, handler, logger }));
    cleanups.push(() => udp.close());
    const ws = await openStep('listen WebSocket', () => listenWs({ address: config.wsAddress, handler, logger }));
    cleanups.push(() => ws.close());
    const writer = await openStep('open metrics file', () => new LineWriter(config.metricsPath));
    sessions.startSweeper();
    sessions.startReliability();
    collector.start(writer);
    logger.info('server ready', { scenario: config.scenario, udp: udp.address(), ws: ws.address() });
    return new RunningApp({ udp, ws, sessions, collector, writer });
  } catch (error) {
    await runCleanups({ cleanups, logger });
    throw error;
  }
}
