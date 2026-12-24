"""The two interfaces between a game and the rest of the server."""

from typing import Protocol

from mpbench.protocol import Packet


class Game(Protocol):
    """The rule set of one match. Only the match calls it."""

    def on_join(self, player: int) -> None: ...

    def on_leave(self, player: int) -> None: ...

    def on_packet(self, player: int, packet: Packet, recv_at: int) -> None: ...


class PlayerOutput(Protocol):
    """Sends a packet to one player.

    `recv_at` is the arrival time of the packet that caused the reply, or 0 if there is none.
    The receiver of `send` reads the packet and never keeps it.
    """

    def send(self, player: int, packet: Packet, recv_at: int) -> None: ...

    def reject(self, player: int, reason: str) -> None:
        """Drop a packet of the player for the reason and count one error."""
