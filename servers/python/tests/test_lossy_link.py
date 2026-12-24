"""AC4: with 5% loss in both directions every reliable message arrives exactly once."""

import random
import unittest

from mpbench.protocol import Packet, constants, decode, encode
from mpbench.session import Manager, ManagerOptions
from mpbench.session.reliability import Reliability
from tests.fakes import FakeClock, FakeListener, join_wire, make_collector

LOSS_RATE = 0.05
LOSS_SEED = 20260101
MESSAGES_PER_DIRECTION = 2000
STEP_MS = 10
MAX_STEPS = 4000
CLIENT_COUNT = 2
MESSAGE_PAYLOAD_BYTES = 5
NO_RECV_TIME = 0
EXPLICIT_ACK_BYTES = 5


class LossyLink:
    def __init__(self):
        self._random = random.Random(LOSS_SEED)
        self.dropped = 0

    def drops(self):
        is_dropped = self._random.random() < LOSS_RATE
        self.dropped += is_dropped
        return is_dropped


class LossyConn:
    """The server's view of one client. A packet to the client can get lost."""

    is_lossy = True

    def __init__(self, key, link):
        self.key = key
        self._link = link
        self.inbox = []

    def send(self, data):
        if not self._link.drops():
            self.inbox.append(data)

    def close(self):
        """Nothing to close."""

    def __str__(self):
        return f"lossy:{self.key}"


def message_packet(index):
    payload = bytes([constants.EVENT_MATCH_START]) + index.to_bytes(4, "little")
    return Packet(message_type=constants.TYPE_EVENT, flags=constants.FLAG_RELIABLE, payload=payload)


def is_message(packet):
    return (
        packet.flags & constants.FLAG_RELIABLE
        and len(packet.payload) == MESSAGE_PAYLOAD_BYTES
        and packet.payload[0] == constants.EVENT_MATCH_START
    )


def message_index(packet):
    return int.from_bytes(packet.payload[1:], "little")


class MessageCounter(FakeListener):
    def __init__(self):
        super().__init__()
        self.received = {}

    def on_packet(self, player, packet, recv_at):
        if is_message(packet):
            counts = self.received.setdefault(player, {})
            counts[message_index(packet)] = counts.get(message_index(packet), 0) + 1


class LossyClient:
    """A client with the same rules as the SPEC, on a link that loses packets."""

    def __init__(self, manager, conn, clock):
        self.manager = manager
        self.conn = conn
        self.state = Reliability(clock.now)
        self.session_id = 0
        self.received = {}

    def transmit(self, packet):
        packet.session = self.session_id
        if not self.conn._link.drops():
            self.manager.on_packet(self.conn, encode(packet), NO_RECV_TIME)

    def send_message(self, index):
        packet = message_packet(index)
        self.state.stamp(packet)
        self.transmit(packet)

    def receive_all(self):
        for wire in self.conn.inbox:
            packet = decode(wire)
            is_new = self.state.on_receive(packet)
            self.release_explicit_ack(packet)
            if is_new and is_message(packet):
                self.received[message_index(packet)] = self.received.get(message_index(packet), 0) + 1
        self.conn.inbox = []

    def release_explicit_ack(self, packet):
        is_explicit = packet.message_type == constants.TYPE_EVENT and len(packet.payload) == EXPLICIT_ACK_BYTES
        if is_explicit and packet.payload[0] == constants.EVENT_ACK:
            self.state.release(int.from_bytes(packet.payload[1:], "little"))

    def service(self):
        result = self.state.poll()
        assert not result.expired, "client session expired"
        for packet in result.resends:
            self.transmit(packet)
        for seq in result.explicit_acks:
            self.send_ack_event(seq.to_bytes(4, "little"))
        if result.send_ack:
            self.send_ack_event(b"")

    def send_ack_event(self, seq_bytes):
        packet = Packet(message_type=constants.TYPE_EVENT, payload=bytes([constants.EVENT_ACK]) + seq_bytes)
        self.state.stamp(packet)
        self.transmit(packet)


class LossyLinkTest(unittest.TestCase):
    def test_every_reliable_message_arrives_once_with_five_percent_loss(self):
        clock = FakeClock()
        link = LossyLink()
        counter = MessageCounter()
        collector = make_collector()
        manager = Manager(constants.SCENARIO_FIGHTING, collector, ManagerOptions(clock=clock.now))
        manager.set_listener(counter)
        clients = [self.add_client(manager, clock, link, number) for number in range(CLIENT_COUNT)]
        self.assertEqual([client.session_id for client in clients], counter.joins)
        for step in range(MAX_STEPS):
            if self.is_done(clients, counter):
                break
            clock.advance_ms(STEP_MS)
            self.run_step(manager, clients, step)
        self.assertGreater(link.dropped, 0, "the link dropped no packet, the test proves nothing")
        for client in clients:
            self.assert_each_index_once("client", client.received)
            self.assert_each_index_once("server", counter.received.get(client.session_id, {}))
        self.assertEqual(collector.flush()["disconnects"], 0)

    @staticmethod
    def add_client(manager, clock, link, number):
        conn = LossyConn(number, link)
        manager.on_packet(conn, join_wire(constants.SCENARIO_FIGHTING), NO_RECV_TIME)
        client = LossyClient(manager, conn, clock)
        client.session_id = number + 1
        conn.inbox = []
        return client

    @staticmethod
    def run_step(manager, clients, step):
        if step < MESSAGES_PER_DIRECTION:
            for client in clients:
                client.send_message(step)
                manager.send(client.session_id, message_packet(step), NO_RECV_TIME)
        for client in clients:
            client.receive_all()
            client.service()
        manager.poll_reliable()

    @staticmethod
    def is_done(clients, counter):
        return all(
            len(client.received) >= MESSAGES_PER_DIRECTION
            and len(counter.received.get(client.session_id, {})) >= MESSAGES_PER_DIRECTION
            for client in clients
        )

    def assert_each_index_once(self, receiver, counts):
        self.assertEqual(len(counts), MESSAGES_PER_DIRECTION, f"{receiver} got {len(counts)} messages")
        for index, count in counts.items():
            self.assertEqual(count, 1, f"{receiver} got message {index} {count} times")


if __name__ == "__main__":
    unittest.main()
