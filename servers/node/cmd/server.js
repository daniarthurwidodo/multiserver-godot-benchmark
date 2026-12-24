import { startApp } from '../src/app/app.js';
import { DEFAULT_LANG, parseFlags } from '../src/app/flags.js';
import { Launcher, createProcessSpawner } from '../src/app/launcher.js';
import { createLogger } from '../src/applog/applog.js';

const SERVICE_NAME = `${DEFAULT_LANG}-server`;
const FALLBACK_LOG_LEVEL = 'info';
const EXIT_OK = 0;
const EXIT_FAILURE = 1;
const SCRIPT_ARGUMENT_INDEX = 1;
const FIRST_FLAG_INDEX = 2;

function fail(logger, message, error) {
  logger.error(message, { error: error?.message ?? String(error) });
  process.exit(EXIT_FAILURE);
}

function crash(logger, message, error) {
  logger.error(message, { error: error?.message ?? String(error), stack: error?.stack });
  process.exit(EXIT_FAILURE);
}

function readConfig() {
  const fallbackLogger = createLogger({ service: SERVICE_NAME, level: FALLBACK_LOG_LEVEL });
  try {
    const config = parseFlags(process.argv.slice(FIRST_FLAG_INDEX));
    return { config, logger: createLogger({ service: SERVICE_NAME, level: config.logLevel }) };
  } catch (error) {
    return fail(fallbackLogger, 'bad flag', error);
  }
}

async function runLauncher({ config, logger }) {
  const spawnWorker = createProcessSpawner(process.argv[SCRIPT_ARGUMENT_INDEX]);
  const launcher = new Launcher({ config, logger, spawnWorker });
  process.once('SIGTERM', () => launcher.shutdown());
  process.once('SIGINT', () => launcher.shutdown());
  process.exit(await launcher.run());
}

async function runServer({ config, logger }) {
  let app;
  try {
    app = await startApp({ config, logger });
  } catch (error) {
    fail(logger, 'server failed', error);
  }
  const shutdown = async () => {
    try {
      await app.stop();
    } catch (error) {
      fail(logger, 'server stop failed', error);
    }
    process.exit(EXIT_OK);
  };
  process.once('SIGTERM', shutdown);
  process.once('SIGINT', shutdown);
}

async function main() {
  const { config, logger } = readConfig();
  process.on('uncaughtException', (error) => crash(logger, 'uncaught exception', error));
  process.on('unhandledRejection', (reason) => crash(logger, 'unhandled rejection', reason));
  if (config.processes > 1) await runLauncher({ config, logger });
  else await runServer({ config, logger });
}

main();
