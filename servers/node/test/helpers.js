import { createLogger } from '../src/applog/applog.js';
import { Collector } from '../src/metrics/collector.js';
import { encode } from '../src/protocol/codec.js';
import { MessageType, VERSION } from '../src/protocol/constants.js';

export const TEST_CLIENT_TIME = 777n;

const FAKE_SAMPLE = {
  cpuUsec: 0, memBytes: 0, memSource: 'process', heapBytes: 0, gcCount: 0, gcPauseMaxUs: 0, gcPauseTotalUs: 0,
};

/** A transport peer that keeps what the server sends. */
export class FakeConn {
  constructor(remote) {
    this.remote = remote;
    this.key = remote;
    this.sent = [];
    this.isClosed = false;
  }

  send(data) {
    this.sent.push(data);
  }

  close() {
    this.isClosed = true;
  }
}

export function makeSilentLogger() {
  return createLogger({ service: 'test-server', level: 'error', output: { write() {} } });
}

export function makeCollector() {
  return new Collector({ lang: 'node', scenario: 'test', sampler: { sample: () => FAKE_SAMPLE, stop() {} } });
}

/** Wire bytes of a packet. `fields` replace the defaults. */
export function wirePacket(fields) {
  return encode({
    version: VERSION,
    type: MessageType.PING,
    flags: 0,
    session: 0,
    seq: 1,
    ack: 0,
    ackBits: 0,
    clientTime: TEST_CLIENT_TIME,
    serverProcUs: 0,
    payload: Buffer.alloc(0),
    ...fields,
  });
}

export function joinWire(scenario) {
  return wirePacket({ type: MessageType.JOIN, payload: Buffer.from([scenario]) });
}
