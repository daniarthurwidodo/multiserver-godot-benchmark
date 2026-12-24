"""One match. All matches run on the one event loop, so the state of a match has one writer.

The Go server gives each match a goroutine with an inbox. Here a call to the game is a plain function
call, because nothing runs in parallel.
"""

from mpbench.match.interfaces import Game


class Match:
    def __init__(self, game: Game):
        self._game = game
        self._is_stopped = False

    @property
    def is_stopped(self):
        return self._is_stopped

    def join(self, player):
        if not self._is_stopped:
            self._game.on_join(player)

    def leave(self, player):
        if not self._is_stopped:
            self._game.on_leave(player)

    def deliver(self, player, packet, recv_at):
        """Give a packet to the game. Return False when the match has stopped."""
        if self._is_stopped:
            return False
        self._game.on_packet(player, packet, recv_at)
        return True

    def stop(self):
        self._is_stopped = True
