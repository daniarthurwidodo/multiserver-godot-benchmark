"""UDP transport: one datagram is one packet."""

import asyncio
import socket

from mpbench.protocol import applog
from mpbench.transport.address import parse_address
from mpbench.transport.interfaces import SendError, now

SOCKET_BUFFER_BYTES = 4 << 20
ANY_IPV4_HOST = "0.0.0.0"


class UdpPeer:
    """A remote address. The server makes one for each datagram, so it holds as little as possible."""

    __slots__ = ("_transport", "key")
    # A UDP peer can lose or repeat packets.
    is_lossy = True

    def __init__(self, transport, address):
        self._transport = transport
        self.key = address

    def send(self, data):
        try:
            self._transport.sendto(data, self.key)
        except (OSError, RuntimeError) as exc:
            raise SendError(str(exc)) from exc

    def close(self):
        """A UDP peer has no connection to close."""

    def __str__(self):
        return f"{self.key[0]}:{self.key[1]}"


class _DatagramHandler(asyncio.DatagramProtocol):
    def __init__(self, handler):
        self._handler = handler
        self._transport = None

    def connection_made(self, transport):
        self._transport = transport
        _grow_socket_buffers(transport.get_extra_info("socket"))

    def datagram_received(self, data, addr):
        recv_at = now()
        self._handler.on_packet(UdpPeer(self._transport, addr), data, recv_at)

    def error_received(self, exc):
        applog.debug("UDP error received", error=str(exc))


def _grow_socket_buffers(sock):
    for option in (socket.SO_RCVBUF, socket.SO_SNDBUF):
        try:
            sock.setsockopt(socket.SOL_SOCKET, option, SOCKET_BUFFER_BYTES)
        except OSError as exc:
            applog.warn("set UDP buffer failed", option=option, error=str(exc))
    applog.info("UDP buffers", receive_bytes=sock.getsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF))


class UdpServer:
    def __init__(self, transport):
        self._transport = transport

    @property
    def address(self):
        return self._transport.get_extra_info("sockname")

    def close(self):
        self._transport.close()


async def listen_udp(address, handler):
    host, port = parse_address(address)
    loop = asyncio.get_running_loop()
    transport, _ = await loop.create_datagram_endpoint(
        lambda: _DatagramHandler(handler), local_addr=(host or ANY_IPV4_HOST, port)
    )
    return UdpServer(transport)
