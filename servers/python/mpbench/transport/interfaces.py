"""What the transports and their users agree on."""

import time
from typing import Protocol

# Stamps the arrival of a packet. It is monotonic, in nanoseconds.
now = time.perf_counter_ns


class SendError(Exception):
    """A packet that a transport could not send."""


class Conn(Protocol):
    """One remote peer. A UDP peer is an address. A WebSocket peer is a connection.

    `key` is the identity of the peer: it is equal for the same peer and different for another.
    """

    key: object
    is_lossy: bool

    def send(self, data: bytes) -> None: ...

    def close(self) -> None: ...


class Handler(Protocol):
    """Receives what the transports read. It must not keep `data` as a view of a buffer."""

    def on_packet(self, source: Conn, data: bytes, recv_at: int) -> None: ...

    def on_invalid(self, source: Conn) -> None: ...

    def on_close(self, source: Conn) -> None: ...

    def on_send_error(self, source: Conn, error: Exception) -> None: ...
