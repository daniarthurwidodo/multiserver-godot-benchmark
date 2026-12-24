from mpbench.match import PlayerOutput
from mpbench.protocol import Packet, constants

REASON_PAYLOAD_TOO_SHORT = "room ping payload shorter than the sender session"


class Room:
    """Sends every ping to every member of the room, including the sender, in join order."""

    def __init__(self, output: PlayerOutput):
        self._output = output
        self._members = []

    def on_join(self, player):
        self._members.append(player)

    def on_leave(self, player):
        if player in self._members:
            self._members.remove(player)

    def on_packet(self, player, packet, recv_at):
        if packet.message_type != constants.TYPE_PING:
            return
        if len(packet.payload) < constants.ROOM_SENDER_BYTES:
            self._output.reject(player, REASON_PAYLOAD_TOO_SHORT)
            return
        message = Packet(message_type=constants.TYPE_PING, client_time=packet.client_time, payload=packet.payload)
        for member in self._members:
            self._output.send(member, message, recv_at)
