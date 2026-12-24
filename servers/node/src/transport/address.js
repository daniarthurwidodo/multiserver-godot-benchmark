const MAX_PORT = 65535;
const PORT_PATTERN = /^\d+$/;

/**
 * Splits a listen address such as ":9000", "127.0.0.1:9000" or "[::1]:9000".
 * An empty host means all interfaces.
 * @param {string} address
 * @returns {{ host: string, port: number }}
 */
export function parseAddress(address) {
  const separator = address.lastIndexOf(':');
  if (separator < 0) throw new Error(`address "${address}" has no port`);
  const portText = address.slice(separator + 1);
  const port = Number(portText);
  if (!PORT_PATTERN.test(portText) || port > MAX_PORT) throw new Error(`address "${address}" has a bad port`);
  const host = address.slice(0, separator).replace(/^\[(.*)\]$/, '$1');
  return { host, port };
}
