import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Match } from '../../src/match/match.js';

function makeGame() {
  const calls = [];
  return {
    calls,
    onJoin: (player) => calls.push(['join', player]),
    onLeave: (player) => calls.push(['leave', player]),
    onPacket: (player) => calls.push(['packet', player]),
  };
}

test('a match passes events to its game in order', () => {
  const game = makeGame();
  const match = new Match(game);
  match.join(1);
  assert.equal(match.deliver(1, { type: 6 }, 0), true);
  match.leave(1);
  assert.deepEqual(game.calls, [['join', 1], ['packet', 1], ['leave', 1]]);
});

test('a stopped match ignores every event', () => {
  const game = makeGame();
  const match = new Match(game);
  match.stop();
  match.join(1);
  match.leave(1);
  assert.equal(match.deliver(1, { type: 6 }, 0), false);
  assert.equal(match.isStopped, true);
  assert.deepEqual(game.calls, []);
});
