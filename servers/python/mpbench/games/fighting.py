import struct
from typing import Protocol

from mpbench.match import PlayerOutput
from mpbench.protocol import Packet, constants

MAX_WAITING_FRAMES = 8
U32_BYTES = 4
KIND_BYTES = 1
BUTTONS_BYTES = 2
INPUT_HEADER_BYTES = U32_BYTES + 1
INPUT_MIN_BYTES = INPUT_HEADER_BYTES + BUTTONS_BYTES
CHECKSUM_BYTES = KIND_BYTES + 2 * U32_BYTES
RESULT_BYTES = 1 + 2 * U32_BYTES
RESULT_SAME = 0
RESULT_DIFFERENT = 1
NO_SLOT = -1

CHECKSUM_FIELDS = struct.Struct("<II")
MATCH_START_FIELDS = struct.Struct("<BBI")
DESYNC_FIELDS = struct.Struct("<BI")

REASON_INVALID_INPUT = "fighting input payload is not valid"
REASON_INVALID_CHECKSUM = "fighting checksum payload is not valid"
REASON_INVALID_RESULT = "fighting result payload is not valid"
REASON_EMPTY_EVENT = "fighting event has no kind byte"
REASON_UNKNOWN_EVENT = "fighting event kind is not accepted from a client"


class DesyncCounter(Protocol):
    """Counts checksum and result mismatches. The metrics collector implements it."""

    def add_desync(self) -> None: ...


def is_valid_input(payload):
    """The payload of an input is frame u32, count u8 (1 to 4), then count x buttons u16."""
    if len(payload) < INPUT_MIN_BYTES:
        return False
    count = payload[U32_BYTES]
    if not 1 <= count <= constants.INPUT_REDUNDANCY_MAX:
        return False
    return len(payload) == INPUT_HEADER_BYTES + BUTTONS_BYTES * count


def reliable_event(payload):
    return Packet(message_type=constants.TYPE_EVENT, flags=constants.FLAG_RELIABLE, payload=payload)


class Fighting:
    """Relays inputs between two players and compares their checksums and results.

    It does not simulate the game. The seed is the match ID XOR the xorshift32 seed.
    """

    def __init__(self, output: PlayerOutput, desyncs: DesyncCounter, match_id):
        self._output = output
        self._desyncs = desyncs
        self._seed = (match_id ^ constants.XORSHIFT32_SEED) & constants.UINT32_MASK
        self._player_ids = []
        self._is_present = []
        # Entries are (frame, hash, slot): the first checksum of a frame that waits for the second.
        self._waiting = []
        self._results = [None] * constants.FIGHTING_PLAYERS
        self._result_sent = False

    def on_join(self, player):
        if len(self._player_ids) >= constants.FIGHTING_PLAYERS:
            return
        self._player_ids.append(player)
        self._is_present.append(True)
        if len(self._player_ids) == constants.FIGHTING_PLAYERS:
            self._start_match()

    def on_leave(self, player):
        slot = self._slot_of(player)
        if slot != NO_SLOT:
            self._is_present[slot] = False

    def on_packet(self, player, packet, recv_at):
        slot = self._slot_of(player)
        handler = _TYPE_HANDLERS.get(packet.message_type)
        if slot == NO_SLOT or handler is None:
            return
        handler(self, slot, packet, recv_at)

    def _start_match(self):
        for slot in range(constants.FIGHTING_PLAYERS):
            payload = MATCH_START_FIELDS.pack(constants.EVENT_MATCH_START, slot, self._seed)
            self._send_to_slot(slot, reliable_event(payload), 0)

    def _slot_of(self, player):
        for slot, candidate in enumerate(self._player_ids):
            if candidate == player:
                return slot
        return NO_SLOT

    def _send_to_slot(self, slot, packet, recv_at):
        if 0 <= slot < len(self._player_ids) and self._is_present[slot]:
            self._output.send(self._player_ids[slot], packet, recv_at)

    def _broadcast(self, packet, client_time, recv_at):
        packet.client_time = client_time
        for slot in range(len(self._player_ids)):
            self._send_to_slot(slot, packet, recv_at)

    def _reject(self, slot, reason):
        self._output.reject(self._player_ids[slot], reason)

    def _on_input(self, slot, packet, recv_at):
        if not is_valid_input(packet.payload):
            self._reject(slot, REASON_INVALID_INPUT)
            return
        relayed = Packet(message_type=constants.TYPE_INPUT, client_time=packet.client_time, payload=packet.payload)
        self._send_to_slot(constants.FIGHTING_PLAYERS - 1 - slot, relayed, recv_at)

    def _on_event(self, slot, packet, recv_at):
        if not packet.payload:
            self._reject(slot, REASON_EMPTY_EVENT)
            return
        handler = _EVENT_HANDLERS.get(packet.payload[0])
        if handler is None:
            self._reject(slot, REASON_UNKNOWN_EVENT)
            return
        handler(self, slot, packet, recv_at)

    def _on_ack_event(self, slot, packet, recv_at):
        """A WebSocket session has no ack layer, so an ack event can reach the game. It means nothing."""

    def _on_checksum(self, slot, packet, recv_at):
        if len(packet.payload) != CHECKSUM_BYTES:
            self._reject(slot, REASON_INVALID_CHECKSUM)
            return
        frame, checksum = CHECKSUM_FIELDS.unpack_from(packet.payload, KIND_BYTES)
        index = self._find_waiting(frame)
        if index is None:
            self._hold_checksum((frame, checksum, slot))
            return
        _, first_checksum, first_slot = self._waiting[index]
        if first_slot == slot:
            return
        del self._waiting[index]
        if first_checksum != checksum:
            self._desyncs.add_desync()
            payload = DESYNC_FIELDS.pack(constants.EVENT_DESYNC, frame)
            self._broadcast(reliable_event(payload), packet.client_time, recv_at)

    def _find_waiting(self, frame):
        for index, entry in enumerate(self._waiting):
            if entry[0] == frame:
                return index
        return None

    def _hold_checksum(self, entry):
        self._waiting.append(entry)
        if len(self._waiting) > MAX_WAITING_FRAMES:
            del self._waiting[0]

    def _on_result(self, slot, packet, recv_at):
        if len(packet.payload) != RESULT_BYTES:
            self._reject(slot, REASON_INVALID_RESULT)
            return
        if self._results[slot] is None:
            self._results[slot] = packet.payload
        self._finish_if_complete(packet.client_time, recv_at)

    def _finish_if_complete(self, client_time, recv_at):
        first, second = self._results
        if first is None or second is None or self._result_sent:
            return
        self._result_sent = True
        status = RESULT_SAME
        if first != second:
            status = RESULT_DIFFERENT
            self._desyncs.add_desync()
        reply = Packet(
            message_type=constants.TYPE_RESULT, flags=constants.FLAG_RELIABLE, payload=bytes([status]) + first
        )
        self._broadcast(reply, client_time, recv_at)


_TYPE_HANDLERS = {
    constants.TYPE_INPUT: Fighting._on_input,
    constants.TYPE_EVENT: Fighting._on_event,
    constants.TYPE_RESULT: Fighting._on_result,
}
_EVENT_HANDLERS = {
    constants.EVENT_CHECKSUM: Fighting._on_checksum,
    constants.EVENT_ACK: Fighting._on_ack_event,
}
