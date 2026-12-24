from mpbench.match import PlayerOutput
from mpbench.protocol import Packet, constants


class Echo:
    """Sends every ping back unchanged."""

    def __init__(self, output: PlayerOutput):
        self._output = output

    def on_join(self, player):
        """Echo keeps no state for a player."""

    def on_leave(self, player):
        """Echo keeps no state for a player."""

    def on_packet(self, player, packet, recv_at):
        if packet.message_type != constants.TYPE_PING:
            return
        reply = Packet(message_type=constants.TYPE_PING, client_time=packet.client_time, payload=packet.payload)
        self._output.send(player, reply, recv_at)
