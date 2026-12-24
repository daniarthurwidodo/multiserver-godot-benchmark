"""Fakes that the unit tests of several modules share."""

from mpbench.protocol import Packet, constants, encode
from mpbench.protocol.metrics import Collector, Sampler


class FakeOutput:
    """Records what a game sends. It copies the fields because a sender may reuse a packet."""

    def __init__(self):
        self.sent = []
        self.reasons = []

    def send(self, player, packet, recv_at):
        self.sent.append((player, packet.message_type, packet.client_time, packet.payload, recv_at))

    def reject(self, player, reason):
        self.reasons.append(reason)

    def receivers(self):
        return [item[0] for item in self.sent]


class FakeConn:
    def __init__(self, key):
        self.key = key
        self.sent = []
        self.closes = 0

    def send(self, data):
        self.sent.append(data)

    def close(self):
        self.closes += 1

    def __str__(self):
        return f"fake:{self.key}"


class FakeListener:
    def __init__(self):
        self.joins = []
        self.packets = []
        self.leaves = []

    def on_join(self, player):
        self.joins.append(player)

    def on_packet(self, player, packet, recv_at):
        self.packets.append(player)

    def on_leave(self, player):
        self.leaves.append(player)


def make_collector():
    return Collector("python", "test", Sampler(use_cgroup=False))


def wire(message_type, session=0, payload=b"", client_time=123):
    packet = Packet(message_type=message_type, session=session, client_time=client_time, payload=payload)
    return encode(packet)


def join_wire(scenario):
    return wire(constants.TYPE_JOIN, payload=bytes([scenario]))
