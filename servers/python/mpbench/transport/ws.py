"""WebSocket transport: path /ws, one binary frame is one packet, GET /healthz answers 200."""

import asyncio
from collections import deque
from http import HTTPStatus

from websockets.asyncio.server import serve
from websockets.exceptions import ConnectionClosed

from mpbench.protocol import applog
from mpbench.protocol.constants import MAX_PACKET_BYTES
from mpbench.transport.address import parse_address
from mpbench.transport.interfaces import SendError, now

PATH_WEBSOCKET = "/ws"
PATH_HEALTH = "/healthz"
# One byte more than a packet lets the decoder see an oversize packet and count it.
MAX_FRAME_BYTES = MAX_PACKET_BYTES + 1
MAX_QUEUED_MESSAGES = 16
CLOSE_TIMEOUT_S = 2
MAX_OUTBOX_MESSAGES = 1024
IDLE_TIMEOUT_NS = 30_000_000_000
IDLE_SWEEP_INTERVAL_S = 1


class WsPeer:
    """One WebSocket connection. A writer task sends the queued packets, so `send` never waits."""

    is_lossy = False

    def __init__(self, connection, handler):
        self._connection = connection
        self._handler = handler
        self._outbox = deque()
        self._wake = asyncio.Event()
        self._is_shut_down = False
        self._close_task = None
        self._writer = asyncio.get_running_loop().create_task(self._write_loop())
        self.last_seen = now()

    @property
    def key(self):
        return self

    @property
    def connection(self):
        return self._connection

    def send(self, data):
        if self._is_shut_down:
            raise SendError("connection closed")
        if len(self._outbox) >= MAX_OUTBOX_MESSAGES:
            raise SendError("outbox full")
        self._outbox.append(data)
        self._wake.set()

    def close(self):
        """Start the close handshake. It does not wait for the peer."""
        if self._is_shut_down or self._close_task is not None:
            return
        self._close_task = asyncio.get_running_loop().create_task(self._connection.close())

    def shut_down(self):
        self._is_shut_down = True
        self._writer.cancel()

    async def _write_loop(self):
        while True:
            await self._wake.wait()
            self._wake.clear()
            while self._outbox:
                if not await self._write(self._outbox.popleft()):
                    return

    async def _write(self, data):
        try:
            await self._connection.send(data)
        except ConnectionClosed:
            return False
        except Exception as exc:
            self._handler.on_send_error(self, exc)
            return False
        return True

    def __str__(self):
        host, port = self._connection.remote_address[:2]
        return f"{host}:{port}"


def _process_request(connection, request):
    path = request.path.partition("?")[0]
    if path == PATH_HEALTH:
        return connection.respond(HTTPStatus.OK, "ok\n")
    if path != PATH_WEBSOCKET:
        return connection.respond(HTTPStatus.NOT_FOUND, "not found\n")
    return None


class WsServer:
    def __init__(self, handler):
        self._handler = handler
        self._peers = set()
        self._server = None
        self._sweeper = None

    @property
    def address(self):
        return self._server.sockets[0].getsockname()

    async def start(self, address):
        host, port = parse_address(address)
        self._server = await serve(
            self._handle,
            host or None,
            port,
            process_request=_process_request,
            max_size=MAX_FRAME_BYTES,
            max_queue=MAX_QUEUED_MESSAGES,
            compression=None,
            ping_interval=None,
            close_timeout=CLOSE_TIMEOUT_S,
            server_header=None,
        )
        self._sweeper = asyncio.get_running_loop().create_task(self._sweep_idle())

    async def close(self):
        self._sweeper.cancel()
        self._server.close()
        await self._server.wait_closed()

    async def _handle(self, connection):
        peer = WsPeer(connection, self._handler)
        self._peers.add(peer)
        try:
            await self._read_loop(connection, peer)
        except ConnectionClosed:
            pass
        finally:
            self._peers.discard(peer)
            peer.shut_down()
            self._handler.on_close(peer)

    async def _read_loop(self, connection, peer):
        async for message in connection:
            recv_at = now()
            peer.last_seen = recv_at
            if isinstance(message, str):
                self._handler.on_invalid(peer)
                continue
            self._handler.on_packet(peer, message, recv_at)

    async def _sweep_idle(self):
        while True:
            await asyncio.sleep(IDLE_SWEEP_INTERVAL_S)
            cutoff = now() - IDLE_TIMEOUT_NS
            for peer in [candidate for candidate in self._peers if candidate.last_seen < cutoff]:
                applog.debug("WebSocket idle timeout", remote=str(peer))
                peer.close()
