"""Puts players in matches."""

from mpbench.match import Match
from mpbench.protocol import applog

REASON_NO_MATCH = "player has no match"
REASON_MATCH_STOPPED = "match stopped"


class _Room:
    """One match and the count of its players. A leaving player does not free a place."""

    __slots__ = ("match", "joined", "present")

    def __init__(self, match):
        self.match = match
        self.joined = 0
        self.present = 0


class Matchmaker:
    """Puts players in the open match in order of arrival.

    The open match closes when it holds `players_per_match` players. The next player opens a new match.
    """

    def __init__(self, game_factory, players_per_match, collector):
        self._game_factory = game_factory
        self._players_per_match = players_per_match
        self._collector = collector
        self._rooms = {}
        self._open = None
        self._dropped = applog.Limiter()

    def on_join(self, player):
        if self._open is None:
            self._open = _Room(Match(self._game_factory()))
        target = self._open
        target.joined += 1
        target.present += 1
        self._rooms[player] = target
        if target.joined >= self._players_per_match:
            self._open = None
        target.match.join(player)

    def on_packet(self, player, packet, recv_at):
        found = self._rooms.get(player)
        if found is None:
            self._drop(REASON_NO_MATCH, player)
        elif not found.match.deliver(player, packet, recv_at):
            self._drop(REASON_MATCH_STOPPED, player)

    def on_leave(self, player):
        found = self._rooms.pop(player, None)
        if found is None:
            return
        found.present -= 1
        found.match.leave(player)
        if found.present > 0:
            return
        found.match.stop()
        if self._open is found:
            self._open = None

    def _drop(self, reason, player):
        self._collector.add_error()
        self._dropped.warn("packet dropped", reason=reason, session=player)
