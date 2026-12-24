import http from 'node:http';
import { WebSocketServer } from 'ws';
import { MAX_PACKET_BYTES } from '../protocol/constants.js';
import { parseAddress } from './address.js';
import { nowMs } from './clock.js';

const PATH_WEBSOCKET = '/ws';
const PATH_HEALTH = '/healthz';
const HTTP_OK = 200;
const HTTP_NOT_FOUND = 404;
const IDLE_READ_TIMEOUT_MS = 30_000;
const IDLE_SWEEP_INTERVAL_MS = 1000;
// One byte more than a packet: the decoder rejects a 1,201-byte packet and keeps the connection.
const MAX_FRAME_BYTES = MAX_PACKET_BYTES + 1;

/** One WebSocket connection. */
class WsPeer {
  constructor({ socket, remote, handler }) {
    this.remote = remote;
    this.key = `ws:${remote}`;
    this.lastReadAt = nowMs();
    this.socket = socket;
    this.sendDone = (error) => {
      if (error) handler.onSendError(this, error);
    };
  }

  send(data) {
    this.socket.send(data, this.sendDone);
  }

  close() {
    this.socket.terminate();
  }

  get isLossy() {
    return false;
  }
}

function answerHttp(request, response) {
  const isHealthCheck = request.method === 'GET' && request.url === PATH_HEALTH;
  response.writeHead(isHealthCheck ? HTTP_OK : HTTP_NOT_FOUND);
  response.end();
}

export class WsServer {
  #httpServer;
  #wsServer;
  #handler;
  #logger;
  #peers = new Set();
  #sweeper;

  constructor({ handler, logger }) {
    this.#handler = handler;
    this.#logger = logger;
    this.#httpServer = http.createServer(answerHttp);
    this.#wsServer = new WebSocketServer({
      server: this.#httpServer,
      path: PATH_WEBSOCKET,
      maxPayload: MAX_FRAME_BYTES,
      perMessageDeflate: false,
      clientTracking: false,
    });
    this.#wsServer.on('connection', (socket, request) => this.#accept(socket, request));
    this.#sweeper = setInterval(() => this.#closeIdlePeers(), IDLE_SWEEP_INTERVAL_MS);
  }

  listen({ host, port }) {
    return new Promise((resolve, reject) => {
      this.#httpServer.once('error', reject);
      this.#httpServer.listen(port, host === '' ? undefined : host, () => {
        this.#httpServer.off('error', reject);
        resolve();
      });
    });
  }

  address() {
    return this.#httpServer.address();
  }

  #accept(socket, request) {
    const { remoteAddress, remotePort } = request.socket;
    if (remoteAddress === undefined) {
      socket.terminate();
      return;
    }
    const peer = new WsPeer({ socket, remote: `${remoteAddress}:${remotePort}`, handler: this.#handler });
    this.#peers.add(peer);
    socket.on('message', (data, isBinary) => this.#onMessage(peer, data, isBinary));
    socket.on('error', (error) => this.#logger.debug('WebSocket error', { remote: peer.remote, error: error.message }));
    socket.on('close', () => this.#onClose(peer));
  }

  #onMessage(peer, data, isBinary) {
    const receivedAt = nowMs();
    peer.lastReadAt = receivedAt;
    try {
      if (isBinary) {
        this.#handler.onPacket(peer, data, receivedAt);
        return;
      }
      this.#handler.onInvalid(peer);
    } catch (error) {
      this.#logger.error('WebSocket message handler failed', { error: error.stack });
    }
  }

  #onClose(peer) {
    this.#peers.delete(peer);
    try {
      this.#handler.onClose(peer);
    } catch (error) {
      this.#logger.error('WebSocket close handler failed', { error: error.stack });
    }
  }

  #closeIdlePeers() {
    const cutoff = nowMs() - IDLE_READ_TIMEOUT_MS;
    for (const peer of this.#peers) {
      if (peer.lastReadAt < cutoff) peer.close();
    }
  }

  close() {
    clearInterval(this.#sweeper);
    for (const peer of this.#peers) peer.close();
    this.#wsServer.close();
    return new Promise((resolve) => {
      this.#httpServer.close(resolve);
      this.#httpServer.closeAllConnections();
    });
  }
}

/**
 * Opens the HTTP and WebSocket port. An empty host binds all interfaces.
 * @param {{ address: string, handler: object, logger: object }} options
 * @returns {Promise<WsServer>}
 */
export async function listenWs({ address, handler, logger }) {
  const server = new WsServer({ handler, logger });
  try {
    await server.listen(parseAddress(address));
  } catch (error) {
    await server.close();
    throw error;
  }
  return server;
}
