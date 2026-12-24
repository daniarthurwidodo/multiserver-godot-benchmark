export const DEFAULT_LANG = 'node';
const DEFAULT_SCENARIO = 'echo';
const DEFAULT_UDP_ADDRESS = ':9000';
const DEFAULT_WS_ADDRESS = ':9001';
const DEFAULT_METRICS_PATH = 'server-metrics.jsonl';
const DEFAULT_LOG_LEVEL = 'info';
const DEFAULT_PROCESSES = '1';
export const MAX_PROCESSES = 64;
const DIGITS_PATTERN = /^\d+$/;
const FLAG_PREFIX_PATTERN = /^--?/;
const VALUE_SEPARATOR = '=';

const FLAG_FIELDS = Object.freeze({
  lang: 'lang',
  scenario: 'scenario',
  udp: 'udpAddress',
  ws: 'wsAddress',
  metrics: 'metricsPath',
  'log-level': 'logLevel',
  processes: 'processes',
});

/**
 * Reads one flag at `index`: "-name value", "-name=value", "--name value" or "--name=value".
 * @returns {{ name: string, value: string, used: number }} `used` is the number of arguments read
 */
function readFlag(args, index) {
  const text = args[index];
  if (!FLAG_PREFIX_PATTERN.test(text)) throw new Error(`unexpected argument "${text}"`);
  const body = text.replace(FLAG_PREFIX_PATTERN, '');
  const separator = body.indexOf(VALUE_SEPARATOR);
  if (separator >= 0) return { name: body.slice(0, separator), value: body.slice(separator + 1), used: 1 };
  if (index + 1 >= args.length) throw new Error(`flag -${body} needs a value`);
  return { name: body, value: args[index + 1], used: 2 };
}

function parseProcessCount(text) {
  const count = Number(text);
  if (!DIGITS_PATTERN.test(text) || count < 1 || count > MAX_PROCESSES) {
    throw new Error(`-processes must be an integer from 1 to ${MAX_PROCESSES}, got "${text}"`);
  }
  return count;
}

/**
 * Reads the command line flags of SPEC section 6.
 * @param {string[]} args
 */
export function parseFlags(args) {
  const config = {
    lang: DEFAULT_LANG,
    scenario: DEFAULT_SCENARIO,
    udpAddress: DEFAULT_UDP_ADDRESS,
    wsAddress: DEFAULT_WS_ADDRESS,
    metricsPath: DEFAULT_METRICS_PATH,
    logLevel: DEFAULT_LOG_LEVEL,
    processes: DEFAULT_PROCESSES,
  };
  let index = 0;
  while (index < args.length) {
    const { name, value, used } = readFlag(args, index);
    if (!Object.hasOwn(FLAG_FIELDS, name)) throw new Error(`unknown flag -${name}`);
    config[FLAG_FIELDS[name]] = value;
    index += used;
  }
  return { ...config, processes: parseProcessCount(config.processes) };
}
