"""The reliability state of one UDP session. See protocol/SPEC.md "Reliability (UDP, from M3)"."""

from dataclasses import dataclass, field

from mpbench.protocol import Packet, constants

NANOS_PER_MILLI = 1_000_000
RETRANSMIT_INTERVAL_NS = constants.RETRANSMIT_MS * NANOS_PER_MILLI
ACK_DELAY_NS = constants.ACK_DELAY_MS * NANOS_PER_MILLI
RECEIVE_WINDOW_SIZE = 64
WINDOW_MASK = (1 << RECEIVE_WINDOW_SIZE) - 1
ACK_BITS_COUNT = 32
SIGN_BIT = 1 << 31
UINT32_RANGE = 1 << 32


def distance_behind(newer, older):
    """Return newer - older as a signed 32-bit number (sequence numbers wrap)."""
    difference = (newer - older) & constants.UINT32_MASK
    return difference - UINT32_RANGE if difference & SIGN_BIT else difference


def covers(ack, ack_bits, seq):
    """Tell if `seq` is the ack itself or one of the 32 packets before it that `ack_bits` marks."""
    behind = (ack - seq) & constants.UINT32_MASK
    if behind == 0:
        return True
    return behind <= ACK_BITS_COUNT and (ack_bits >> (behind - 1)) & 1 == 1


class PendingPacket:
    """A reliable packet that waits for an ack."""

    __slots__ = ("packet", "last_sent_at", "resends")

    def __init__(self, packet, last_sent_at):
        self.packet = packet
        self.last_sent_at = last_sent_at
        self.resends = 0


@dataclass(slots=True)
class PollResult:
    resends: list = field(default_factory=list)
    explicit_acks: list = field(default_factory=list)
    send_ack: bool = False
    expired: bool = False


class Reliability:
    """Sequence numbers, acks and resends of one session. `clock` returns nanoseconds."""

    def __init__(self, clock):
        self._clock = clock
        self._next_seq = 0
        self._highest = 0
        self._window = 0
        self._ack_pending = False
        self._last_sent_at = clock()
        self._pending = []
        # Seqs that ack_bits can no longer name (more than 32 below the highest).
        self._explicit_acks = []

    @property
    def needs_polling(self):
        return bool(self._pending) or self._ack_pending or bool(self._explicit_acks)

    def stamp(self, packet):
        """Give the packet its seq and ack fields. Keep a copy of a reliable packet for resends."""
        now = self._clock()
        self._next_seq = (self._next_seq + 1) & constants.UINT32_MASK
        packet.seq = self._next_seq
        self._fill_ack(packet)
        self._mark_sent(now)
        if packet.flags & constants.FLAG_RELIABLE:
            self._pending.append(PendingPacket(Packet(*self._fields_of(packet)), now))

    @staticmethod
    def _fields_of(packet):
        return (
            packet.version, packet.message_type, packet.flags, packet.session, packet.seq, packet.ack,
            packet.ack_bits, packet.client_time, packet.server_proc_us, packet.payload,
        )

    def on_receive(self, packet):
        """Read the ack fields and record the seq. Return False for a duplicate."""
        self._acknowledge(packet.ack, packet.ack_bits)
        is_reliable = bool(packet.flags & constants.FLAG_RELIABLE)
        if is_reliable:
            self._ack_pending = True
        is_new = self._record(packet.seq)
        if is_reliable and distance_behind(self._highest, packet.seq) > ACK_BITS_COUNT:
            self._explicit_acks.append(packet.seq)
        return is_new

    def release(self, seq):
        """Remove one packet from the resend queue. An explicit ack event calls it."""
        self._pending = [entry for entry in self._pending if entry.packet.seq != seq]

    def poll(self):
        """Return the packets to resend, and tell if an ack event is due or the session is dead."""
        now = self._clock()
        result = PollResult(explicit_acks=self._explicit_acks)
        self._explicit_acks = []
        for entry in self._pending:
            if now - entry.last_sent_at < RETRANSMIT_INTERVAL_NS:
                continue
            if entry.resends >= constants.RETRANSMIT_ATTEMPTS:
                return PollResult(expired=True)
            entry.resends += 1
            entry.last_sent_at = now
            self._fill_ack(entry.packet)
            result.resends.append(entry.packet)
        if result.resends:
            self._mark_sent(now)
        result.send_ack = self._ack_pending and now - self._last_sent_at >= ACK_DELAY_NS
        return result

    def _mark_sent(self, now):
        self._last_sent_at = now
        self._ack_pending = False

    def _fill_ack(self, packet):
        packet.ack = self._highest
        packet.ack_bits = (self._window >> 1) & constants.UINT32_MASK

    def _acknowledge(self, ack, ack_bits):
        if self._pending:
            self._pending = [entry for entry in self._pending if not covers(ack, ack_bits, entry.packet.seq)]

    def _record(self, seq):
        """Return False when `seq` was seen before or is older than the receive window."""
        if seq == 0:
            return True
        if self._highest == 0:
            self._highest, self._window = seq, 1
            return True
        ahead = distance_behind(seq, self._highest)
        if ahead > 0:
            self._advance(seq, ahead)
            return True
        age = (self._highest - seq) & constants.UINT32_MASK
        if age >= RECEIVE_WINDOW_SIZE or self._window & (1 << age):
            return False
        self._window |= 1 << age
        return True

    def _advance(self, seq, shift):
        self._highest = seq
        if shift >= RECEIVE_WINDOW_SIZE:
            self._window = 1
        else:
            self._window = ((self._window << shift) | 1) & WINDOW_MASK
