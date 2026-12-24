import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Matchmaker } from '../../src/matchmaking/matchmaking.js';
import { makeCollector, makeSilentLogger } from '../helpers.js';

const PLAYERS_PER_MATCH = 3;

function makeFixture() {
  const games = [];
  const collector = makeCollector();
  const factory = () => {
    const game = { joined: [], left: [], packets: [] };
    game.onJoin = (player) => game.joined.push(player);
    game.onLeave = (player) => game.left.push(player);
    game.onPacket = (player) => game.packets.push(player);
    games.push(game);
    return game;
  };
  const matchmaker = new Matchmaker({
    factory, playersPerMatch: PLAYERS_PER_MATCH, collector, logger: makeSilentLogger(),
  });
  return { matchmaker, games, collector };
}

test('players fill a match in order of arrival, then the next player opens a new match', () => {
  const { matchmaker, games } = makeFixture();
  for (const player of [1, 2, 3, 4, 5]) matchmaker.onJoin(player);
  assert.equal(games.length, 2);
  assert.deepEqual(games[0].joined, [1, 2, 3]);
  assert.deepEqual(games[1].joined, [4, 5]);
});

test('a player that leaves does not free its place', () => {
  const { matchmaker, games } = makeFixture();
  matchmaker.onJoin(1);
  matchmaker.onJoin(2);
  matchmaker.onLeave(1);
  matchmaker.onJoin(3);
  matchmaker.onJoin(4);
  assert.deepEqual(games[0].joined, [1, 2, 3]);
  assert.deepEqual(games[1].joined, [4]);
});

test('a packet goes to the game of the player', () => {
  const { matchmaker, games } = makeFixture();
  for (const player of [1, 2, 3, 4]) matchmaker.onJoin(player);
  matchmaker.onPacket(4, { type: 6 }, 0);
  matchmaker.onPacket(2, { type: 6 }, 0);
  assert.deepEqual(games[0].packets, [2]);
  assert.deepEqual(games[1].packets, [4]);
});

test('a packet of a player without a match counts one error', () => {
  const { matchmaker, collector } = makeFixture();
  matchmaker.onPacket(9, { type: 6 }, 0);
  assert.equal(collector.flush().errors, 1);
});

test('a match with no players ends and the open match is not reused', () => {
  const { matchmaker, games, collector } = makeFixture();
  matchmaker.onJoin(1);
  matchmaker.onLeave(1);
  assert.deepEqual(games[0].left, [1]);
  matchmaker.onJoin(2);
  assert.equal(games.length, 2);
  assert.deepEqual(games[1].joined, [2]);
  matchmaker.onPacket(1, { type: 6 }, 0);
  assert.equal(collector.flush().errors, 1);
});

test('a leave of an unknown player does nothing', () => {
  const { matchmaker, games } = makeFixture();
  matchmaker.onLeave(1);
  assert.equal(games.length, 0);
});
