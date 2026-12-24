"""Player sessions. The manager checks every packet before a game sees it."""

import asyncio
from collections import OrderedDict

from mpbench.protocol import Packet, PacketError, applog, constants, decode, encode
from mpbench.transport import SendError, now

IDLE_TIMEOUT_NS = 30_000_000_000
IDLE_SWEEP_INTERVAL_S = 1
MAX_SESSIONS = 200_000
NANOS_PER_MICRO = 1000

REASON_SESSION_LIMIT = "session limit reached"
REASON_OTHER_SCENARIO = "join for another scenario"
REASON_UNKNOWN_SESSION = "unknown session"
REASON_OTHER_REMOTE = "session used from another remote"
REASON_TEXT_FRAME = "non-binary WebSocket frame"


class Session:
    __slots__ = ("id", "conn", "out_seq", "last_seen")

    def __init__(self, session_id, conn, last_seen):
        self.id = session_id
        self.conn = conn
        self.out_seq = 0
        self.last_seen = last_seen


class Manager:
    """Owns the sessions. The listener (matchmaking) gets the events of valid sessions."""

    def __init__(self, scenario, collector, max_sessions=MAX_SESSIONS):
        self._scenario = scenario
        self._collector = collector
        self._max_sessions = max_sessions
        self._listener = None
        self._rejected = applog.Limiter()
        # The order of `_by_id` is the order of the last packet: the oldest session is first.
        self._by_id = OrderedDict()
        self._by_key = {}
        self._last_id = 0
        # One packet that `_send_to` fills for every send. Nothing runs in parallel, so no one else sees it.
        self._outgoing = Packet()

    def set_listener(self, listener):
        self._listener = listener

    def on_packet(self, source, data, recv_at):
        self._collector.add_packet_in(len(data))
        try:
            packet = decode(data)
        except PacketError as exc:
            self._reject_packet(f"invalid packet: {exc}", source, bytes=len(data))
            return
        if packet.message_type == constants.TYPE_JOIN:
            self._handle_join(source, packet, recv_at)
        else:
            self._handle_session_packet(source, packet, recv_at)

    def on_invalid(self, source):
        self._reject_packet(REASON_TEXT_FRAME, source)

    def on_close(self, source):
        found = self._by_key.get(source.key)
        if found is not None:
            self._remove(found)

    def on_send_error(self, source, error):
        self._collector.add_error()
        self._rejected.warn("send failed", remote=source, error=str(error))

    def send(self, player, packet, recv_at):
        found = self._by_id.get(player)
        if found is not None:
            self._send_to(found, packet, recv_at)

    def reject(self, player, reason):
        """Count one error for a packet that a game dropped."""
        self._collector.add_error()
        self._rejected.warn("packet rejected", reason=reason, session=player)

    def _reject_packet(self, reason, source, **fields):
        self._collector.add_error()
        self._rejected.warn("packet rejected", reason=reason, remote=source, **fields)

    def _handle_join(self, source, packet, recv_at):
        if packet.payload[0] != self._scenario:
            self._reject_packet(
                REASON_OTHER_SCENARIO, source, got=packet.payload[0], want=self._scenario
            )
            return
        joined = self._by_key.get(source.key)
        if joined is None:
            joined = self._create(source, recv_at)
            if joined is None:
                return
            self._listener.on_join(joined.id)
        else:
            self._touch(joined, recv_at)
        self._send_welcome(joined, packet, recv_at)

    def _create(self, source, recv_at):
        if len(self._by_id) >= self._max_sessions:
            self._reject_packet(REASON_SESSION_LIMIT, source)
            return None
        created = Session(self._allocate_id(), source, recv_at)
        self._by_id[created.id] = created
        self._by_key[source.key] = created
        self._collector.add_clients(1)
        applog.debug("session created", session=created.id, remote=source)
        return created

    def _allocate_id(self):
        """Skip 0, which means "no session" on the wire, and IDs still in use after a wrap.

        The caller has checked the session limit, so a free ID exists.
        """
        while True:
            self._last_id = (self._last_id + 1) & constants.UINT32_MASK
            if self._last_id != 0 and self._last_id not in self._by_id:
                return self._last_id

    def _handle_session_packet(self, source, packet, recv_at):
        found = self._by_id.get(packet.session)
        if found is None:
            self._reject_packet(REASON_UNKNOWN_SESSION, source, session=packet.session,
                                type=constants.TYPE_NAMES[packet.message_type])
            return
        if found.conn.key != source.key:
            self._reject_packet(REASON_OTHER_REMOTE, source, session=packet.session)
            return
        self._touch(found, recv_at)
        self._listener.on_packet(found.id, packet, recv_at)

    def _touch(self, target, recv_at):
        target.last_seen = recv_at
        self._by_id.move_to_end(target.id)

    def _send_welcome(self, target, join_packet, recv_at):
        welcome = Packet(message_type=constants.TYPE_WELCOME, client_time=join_packet.client_time)
        self._send_to(target, welcome, recv_at)

    def _send_to(self, target, packet, recv_at):
        outgoing = self._outgoing
        target.out_seq = (target.out_seq + 1) & constants.UINT32_MASK
        outgoing.message_type = packet.message_type
        outgoing.session = target.id
        outgoing.seq = target.out_seq
        outgoing.client_time = packet.client_time
        outgoing.payload = packet.payload
        outgoing.server_proc_us = self._measure_proc_us(recv_at)
        wire = encode(outgoing)
        try:
            target.conn.send(wire)
        except SendError as exc:
            self.on_send_error(target.conn, exc)
            return
        self._collector.add_packet_out(len(wire))

    def _measure_proc_us(self, recv_at):
        """Time from the socket read to this socket write. It is 0 for a packet with no cause."""
        if not recv_at:
            return 0
        proc_us = max((now() - recv_at) // NANOS_PER_MICRO, 0)
        self._collector.record_proc(proc_us)
        return min(proc_us, constants.UINT32_MASK)

    def _remove(self, target):
        if self._by_id.pop(target.id, None) is None:
            return
        del self._by_key[target.conn.key]
        self._collector.add_clients(-1)
        self._collector.add_disconnect()
        applog.debug("session removed", session=target.id, remote=target.conn)
        self._listener.on_leave(target.id)
        target.conn.close()

    async def run_sweeper(self):
        """Remove the sessions that sent nothing for IDLE_TIMEOUT_NS. A cancel stops it."""
        while True:
            await asyncio.sleep(IDLE_SWEEP_INTERVAL_S)
            self.remove_idle()

    def remove_idle(self):
        cutoff = now() - IDLE_TIMEOUT_NS
        idle = []
        for candidate in self._by_id.values():
            if candidate.last_seen >= cutoff:
                break
            idle.append(candidate)
        for candidate in idle:
            self._remove(candidate)
