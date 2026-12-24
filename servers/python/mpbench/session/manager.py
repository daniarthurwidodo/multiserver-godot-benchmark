"""Player sessions. The manager checks every packet before a game sees it."""

import asyncio
from collections import OrderedDict
from dataclasses import dataclass

from mpbench.protocol import Packet, PacketError, applog, constants, decode, encode
from mpbench.session.reliability import Reliability
from mpbench.transport import SendError, now

IDLE_TIMEOUT_NS = 30_000_000_000
IDLE_SWEEP_INTERVAL_S = 1
MAX_SESSIONS = 200_000
NANOS_PER_MICRO = 1000
MILLIS_PER_SECOND = 1000
RELIABILITY_TICK_S = constants.ACK_DELAY_MS / MILLIS_PER_SECOND / 2
ACK_SEQ_BYTES = 4
# The scenarios that use the UDP reliability layer. Echo and room packets stay as they were.
RELIABLE_SCENARIOS = frozenset({constants.SCENARIO_FIGHTING})
PLAIN_ACK_PAYLOAD = bytes([constants.EVENT_ACK])

REASON_SESSION_LIMIT = "session limit reached"
REASON_OTHER_SCENARIO = "join for another scenario"
REASON_UNKNOWN_SESSION = "unknown session"
REASON_OTHER_REMOTE = "session used from another remote"
REASON_TEXT_FRAME = "non-binary WebSocket frame"
REASON_ACK_PAYLOAD = "ack event payload is not valid"


@dataclass(frozen=True)
class ManagerOptions:
    """Settings that tests change. `clock` returns nanoseconds."""

    max_sessions: int = MAX_SESSIONS
    clock: object = now


class Session:
    __slots__ = ("id", "conn", "out_seq", "last_seen", "reliable")

    def __init__(self, session_id, conn, last_seen):
        self.id = session_id
        self.conn = conn
        self.out_seq = 0
        self.last_seen = last_seen
        self.reliable = None  # None when the scenario or the transport needs no reliability layer


class Manager:
    """Owns the sessions. The listener (matchmaking) gets the events of valid sessions."""

    def __init__(self, scenario, collector, options=ManagerOptions()):
        self._scenario = scenario
        self._collector = collector
        self._max_sessions = options.max_sessions
        self._clock = options.clock
        self._use_reliable = scenario in RELIABLE_SCENARIOS
        self._listener = None
        # The reliable sessions that have a resend or an ack to look after.
        self._active = set()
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
        try:
            packet = decode(data)
        except PacketError as exc:
            self._collector.add_packet_in(len(data))
            self._reject_packet(f"invalid packet: {exc}", source, bytes=len(data))
            return
        if self._use_reliable and self._is_duplicate(source, packet):
            return
        self._collector.add_packet_in(len(data))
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
        if self._use_reliable and source.is_lossy:
            created.reliable = Reliability(self._clock)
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
        if self._is_ack_event(found, packet):
            self._handle_ack_event(found, packet)
            return
        self._listener.on_packet(found.id, packet, recv_at)

    def _touch(self, target, recv_at):
        target.last_seen = recv_at
        self._by_id.move_to_end(target.id)

    def _send_welcome(self, target, join_packet, recv_at):
        welcome = Packet(message_type=constants.TYPE_WELCOME, client_time=join_packet.client_time)
        self._send_to(target, welcome, recv_at)

    def _send_to(self, target, packet, recv_at):
        outgoing = self._outgoing
        outgoing.message_type = packet.message_type
        outgoing.flags = packet.flags
        outgoing.session = target.id
        outgoing.client_time = packet.client_time
        outgoing.payload = packet.payload
        outgoing.server_proc_us = 0
        if target.reliable is None:
            target.out_seq = outgoing.seq = (target.out_seq + 1) & constants.UINT32_MASK
        else:
            target.reliable.stamp(outgoing)
            self._active.add(target)
        outgoing.server_proc_us = self._measure_proc_us(recv_at)
        self._write(target, outgoing)

    def _write(self, target, packet):
        """Encode, send and count a packet. A resend uses it too."""
        wire = encode(packet)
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
        self._active.discard(target)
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

    def _is_duplicate(self, source, packet):
        """Read the ack fields of a packet. Tell if the session saw its seq before.

        A duplicate counts as nothing: no packets_in, no error.
        """
        if packet.message_type == constants.TYPE_JOIN:
            return False
        found = self._by_id.get(packet.session)
        if found is None or found.reliable is None or found.conn.key != source.key:
            return False
        is_new = found.reliable.on_receive(packet)
        self._active.add(found)
        return not is_new

    @staticmethod
    def _is_ack_event(found, packet):
        payload = packet.payload
        return (
            found.reliable is not None
            and packet.message_type == constants.TYPE_EVENT
            and bool(payload)
            and payload[0] == constants.EVENT_ACK
        )

    def _handle_ack_event(self, found, packet):
        """An ack event never reaches the game. Its payload is the kind byte, or the kind byte and a seq."""
        extra_bytes = len(packet.payload) - 1
        if extra_bytes == ACK_SEQ_BYTES:
            found.reliable.release(int.from_bytes(packet.payload[1:], "little"))
            self._active.add(found)
        elif extra_bytes != 0:
            self._reject_packet(REASON_ACK_PAYLOAD, found.conn, session=found.id, bytes=len(packet.payload))

    async def run_reliability(self):
        """Resend reliable packets and send ack events. A cancel stops it."""
        if not self._use_reliable:
            return
        while True:
            await asyncio.sleep(RELIABILITY_TICK_S)
            self.poll_reliable()

    def poll_reliable(self):
        for target in list(self._active):
            self._service(target)

    def _service(self, target):
        result = target.reliable.poll()
        if result.expired:
            applog.warn("session ended: reliable packet not acknowledged", session=target.id, remote=target.conn)
            self._remove(target)
            return
        for packet in result.resends:
            self._write(target, packet)
        for seq in result.explicit_acks:
            self._send_to(target, _ack_event(seq.to_bytes(ACK_SEQ_BYTES, "little")), 0)
        if result.send_ack:
            self._send_to(target, _ack_event(b""), 0)
        if not target.reliable.needs_polling:
            self._active.discard(target)


def _ack_event(seq_bytes):
    return Packet(message_type=constants.TYPE_EVENT, payload=PLAIN_ACK_PAYLOAD + seq_bytes)
