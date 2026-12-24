import dgram from 'node:dgram';
import { parseAddress } from './address.js';
import { nowMs } from './clock.js';

const SOCKET_BUFFER_BYTES = 4 * 1024 * 1024;
const TYPE_UDP4 = 'udp4';
const TYPE_UDP6 = 'udp6';

/** One UDP remote address. The server makes one object for each datagram. */
class UdpPeer {
  #socket;
  #handler;

  constructor({ socket, handler, remoteInfo }) {
    this.#socket = socket;
    this.#handler = handler;
    this.address = remoteInfo.address;
    this.port = remoteInfo.port;
    this.remote = `${remoteInfo.address}:${remoteInfo.port}`;
    this.key = this.remote;
  }

  send(data) {
    this.#socket.send(data, this.port, this.address, (error) => {
      if (error) this.#handler.onSendError(this, error);
    });
  }

  close() {}

  /** A UDP peer can lose packets: the reliability layer applies. */
  get isLossy() {
    return true;
  }
}

export class UdpServer {
  #socket;

  constructor({ socket, handler, logger }) {
    this.#socket = socket;
    socket.on('message', (data, remoteInfo) => {
      const receivedAt = nowMs();
      try {
        handler.onPacket(new UdpPeer({ socket, handler, remoteInfo }), data, receivedAt);
      } catch (error) {
        logger.error('UDP packet handler failed', { error: error.stack });
      }
    });
    socket.on('error', (error) => logger.warn('UDP socket error', { error: error.message }));
  }

  address() {
    return this.#socket.address();
  }

  close() {
    return new Promise((resolve) => this.#socket.close(resolve));
  }
}

function bindSocket(socket, { host, port }) {
  return new Promise((resolve, reject) => {
    socket.once('error', reject);
    socket.bind(port, host === '' ? undefined : host, () => {
      socket.off('error', reject);
      resolve();
    });
  });
}

/**
 * Opens one UDP socket. An empty host binds all IPv4 interfaces.
 * @param {{ address: string, handler: object, logger: object }} options
 * @returns {Promise<UdpServer>}
 */
export async function listenUdp({ address, handler, logger }) {
  const target = parseAddress(address);
  const socket = dgram.createSocket({
    type: target.host.includes(':') ? TYPE_UDP6 : TYPE_UDP4,
    recvBufferSize: SOCKET_BUFFER_BYTES,
    sendBufferSize: SOCKET_BUFFER_BYTES,
  });
  try {
    await bindSocket(socket, target);
  } catch (error) {
    socket.close();
    throw error;
  }
  return new UdpServer({ socket, handler, logger });
}
