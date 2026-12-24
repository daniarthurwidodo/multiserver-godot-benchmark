import { startApp } from '../src/app/app.js';
import { DEFAULT_LANG, parseFlags } from '../src/app/flags.js';
import { createLogger } from '../src/applog/applog.js';

const SERVICE_NAME = `${DEFAULT_LANG}-server`;
const FALLBACK_LOG_LEVEL = 'info';
const EXIT_OK = 0;
const EXIT_FAILURE = 1;

function fail(logger, message, error) {
  logger.error(message, { error: error?.message ?? String(error), stack: error?.stack });
  process.exit(EXIT_FAILURE);
}

async function main() {
  const fallbackLogger = createLogger({ service: SERVICE_NAME, level: FALLBACK_LOG_LEVEL });
  let config;
  let logger;
  try {
    config = parseFlags(process.argv.slice(2));
    logger = createLogger({ service: SERVICE_NAME, level: config.logLevel });
  } catch (error) {
    fail(fallbackLogger, 'bad flag', error);
  }
  process.on('uncaughtException', (error) => fail(logger, 'uncaught exception', error));
  process.on('unhandledRejection', (reason) => fail(logger, 'unhandled rejection', reason));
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

main();
