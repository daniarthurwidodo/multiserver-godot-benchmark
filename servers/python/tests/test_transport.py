import unittest

from mpbench.transport import WsServer


class FakeWsConnection:
    """Yields the given messages, like an open WebSocket connection."""

    def __init__(self, messages):
        self._messages = messages

    def __aiter__(self):
        return self._iterate()

    async def _iterate(self):
        for message in self._messages:
            yield message


class FakePeer:
    last_seen = 0


class RecordingHandler:
    def __init__(self):
        self.events = []

    def on_packet(self, source, data, recv_at):
        self.events.append(("packet", data))

    def on_invalid(self, source):
        self.events.append(("invalid", None))


class WsReadLoopTest(unittest.IsolatedAsyncioTestCase):
    async def test_text_frame_is_one_invalid_packet_and_the_connection_stays(self):
        handler = RecordingHandler()
        connection = FakeWsConnection([b"first", "text", b"second"])
        await WsServer(handler)._read_loop(connection, FakePeer())
        self.assertEqual(handler.events, [("packet", b"first"), ("invalid", None), ("packet", b"second")])


if __name__ == "__main__":
    unittest.main()
