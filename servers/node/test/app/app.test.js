import assert from 'node:assert/strict';
import dgram from 'node:dgram';
import { once } from 'node:events';
import { mkdtempSync, readFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import WebSocket from 'ws';
import { startApp } from '../../src/app/app.js';
import { decode } from '../../src/protocol/codec.js';
import { MAX_PACKET_BYTES, MessageType, SCENARIO_IDS } from '../../src/protocol/constants.js';
import { TEST_CLIENT_TIME, joinWire, makeSilentLogger, wirePacket } from '../helpers.js';

const LOOPBACK_ANY_PORT = '127.0.0.1:0';
const HTTP_OK = 200;
const HTTP_NOT_FOUND = 404;
const SILENCE_MS = 200;
const runningApps = [];

after(async () => {
  for (const app of runningApps) await app.stop();
});

async function startTestApp(scenario, overrides = {}) {
  const metricsPath = path.join(mkdtempSync(path.join(tmpdir(), 'node-server-')), 'server.jsonl');
  const config = {
    lang: 'node', scenario, udpAddress: LOOPBACK_ANY_PORT, wsAddress: LOOPBACK_ANY_PORT, metricsPath, ...overrides,
  };
  const app = await startApp({ config, logger: makeSilentLogger() });
  runningApps.push(app);
  return { app, metricsPath };
}

async function openWs(app) {
  const socket = new WebSocket(`ws://127.0.0.1:${app.wsAddress().port}/ws`);
  await once(socket, 'open');
  return socket;
}

async function receiveWs(socket) {
  const [data] = await once(socket, 'message');
  return decode(data);
}

async function joinWs(app, scenario) {
  const socket = await openWs(app);
  socket.send(joinWire(scenario));
  const welcome = await receiveWs(socket);
  assert.equal(welcome.type, MessageType.WELCOME);
  return { socket, session: welcome.session };
}

test('echo over UDP: join, welcome, ping and the same ping back', async () => {
  const { app } = await startTestApp('echo');
  const client = dgram.createSocket('udp4');
  const port = app.udpAddress().port;
  const nextPacket = async () => decode((await once(client, 'message'))[0]);
  client.send(joinWire(SCENARIO_IDS.echo), port, '127.0.0.1');
  const welcome = await nextPacket();
  assert.equal(welcome.type, MessageType.WELCOME);
  const payload = Buffer.from('payload');
  client.send(wirePacket({ session: welcome.session, payload }), port, '127.0.0.1');
  const reply = await nextPacket();
  client.close();
  assert.equal(reply.type, MessageType.PING);
  assert.equal(reply.session, welcome.session);
  assert.equal(reply.clientTime.readBigUInt64LE(0), TEST_CLIENT_TIME);
  assert.deepEqual(reply.payload, payload);
});

test('room over WebSocket: a ping reaches both players, sender included', async () => {
  const { app } = await startTestApp('room');
  const first = await joinWs(app, SCENARIO_IDS.room);
  const second = await joinWs(app, SCENARIO_IDS.room);
  const payload = Buffer.alloc(8);
  payload.writeUInt32LE(first.session, 0);
  first.socket.send(wirePacket({ session: first.session, payload }));
  const firstCopy = await receiveWs(first.socket);
  const secondCopy = await receiveWs(second.socket);
  assert.equal(firstCopy.session, first.session);
  assert.equal(secondCopy.session, second.session);
  assert.deepEqual(secondCopy.payload, payload);
  first.socket.close();
  second.socket.close();
});

test('a text frame counts one error and keeps the connection', async () => {
  const { app, metricsPath } = await startTestApp('echo');
  const { socket, session } = await joinWs(app, SCENARIO_IDS.echo);
  socket.send('hello');
  socket.send(wirePacket({ session }));
  assert.equal((await receiveWs(socket)).type, MessageType.PING);
  await app.stop();
  const lines = readFileSync(metricsPath, 'utf8').trim().split('\n').map((text) => JSON.parse(text));
  assert.equal(lines.reduce((total, line) => total + line.errors, 0), 1);
});

test('a frame above 1,201 bytes closes the connection, a frame of 1,201 bytes does not', async () => {
  const { app } = await startTestApp('echo');
  const { socket, session } = await joinWs(app, SCENARIO_IDS.echo);
  socket.send(Buffer.alloc(MAX_PACKET_BYTES + 1));
  socket.send(wirePacket({ session }));
  assert.equal((await receiveWs(socket)).type, MessageType.PING);
  socket.send(Buffer.alloc(MAX_PACKET_BYTES + 2));
  await once(socket, 'close');
});

test('GET /healthz answers 200 and another path answers 404', async () => {
  const { app } = await startTestApp('echo');
  const base = `http://127.0.0.1:${app.wsAddress().port}`;
  assert.equal((await fetch(`${base}/healthz`)).status, HTTP_OK);
  assert.equal((await fetch(`${base}/other`)).status, HTTP_NOT_FOUND);
});

test('a closed WebSocket ends the session in the metrics', async () => {
  const { app, metricsPath } = await startTestApp('echo');
  const { socket } = await joinWs(app, SCENARIO_IDS.echo);
  socket.close();
  await once(socket, 'close');
  await new Promise((resolve) => setTimeout(resolve, SILENCE_MS));
  await app.stop();
  const lines = readFileSync(metricsPath, 'utf8').trim().split('\n').map((text) => JSON.parse(text));
  const last = lines.at(-1);
  assert.equal(last.source, 'server');
  assert.equal(last.scenario, 'echo');
  assert.equal(last.clients, 0);
  assert.equal(lines.reduce((total, line) => total + line.disconnects, 0), 1);
  assert.equal(lines.reduce((total, line) => total + line.packets_in, 0), 1);
});

test('an unknown scenario stops the start with an error', async () => {
  await assert.rejects(() => startTestApp('nope'), /unknown scenario "nope": use echo, room or fighting/);
  await assert.rejects(() => startTestApp('racing'), /unknown scenario "racing": use echo, room or fighting/);
});

test('a busy port stops the start with the reason', async () => {
  const { app } = await startTestApp('echo');
  const busy = `127.0.0.1:${app.udpAddress().port}`;
  await assert.rejects(() => startTestApp('echo', { udpAddress: busy }), /listen UDP/);
});
