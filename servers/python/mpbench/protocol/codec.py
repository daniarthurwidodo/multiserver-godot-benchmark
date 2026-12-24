"""The packet codec of protocol/SPEC.md section 1."""

import struct
from dataclasses import dataclass

from mpbench.protocol import constants

HEADER = struct.Struct("<BBBIIIIQI")

ERROR_TOO_SHORT = "too_short"
ERROR_TOO_LARGE = "too_large"
ERROR_VERSION = "version"
ERROR_TYPE = "type"
ERROR_FLAGS = "flags"
ERROR_PAYLOAD = "payload"


class PacketError(ValueError):
    """A packet that a receiver must drop. `code` is the error name of the test vectors."""

    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


@dataclass(slots=True)
class Packet:
    version: int = constants.VERSION
    message_type: int = 0
    flags: int = 0
    session: int = 0
    seq: int = 0
    ack: int = 0
    ack_bits: int = 0
    client_time: int = 0
    server_proc_us: int = 0
    payload: bytes = b""


def decode(data):
    """Check and parse one packet. The payload is a copy: the caller may reuse `data`."""
    size = len(data)
    if size < constants.HEADER_BYTES:
        raise PacketError(ERROR_TOO_SHORT, "packet shorter than header")
    if size > constants.MAX_PACKET_BYTES:
        raise PacketError(ERROR_TOO_LARGE, "packet larger than maximum")
    packet = Packet(*HEADER.unpack_from(data), data[constants.HEADER_BYTES:])
    _validate(packet)
    return packet


def _validate(packet):
    if packet.version != constants.VERSION:
        raise PacketError(ERROR_VERSION, "wrong protocol version")
    if packet.message_type not in constants.TYPE_NAMES:
        raise PacketError(ERROR_TYPE, "unknown message type")
    if packet.flags & ~constants.ALLOWED_FLAGS:
        raise PacketError(ERROR_FLAGS, "reserved flag bit set")
    _validate_payload(packet)


def _validate_payload(packet):
    payload_size = len(packet.payload)
    is_bad_join = packet.message_type == constants.TYPE_JOIN and payload_size != constants.JOIN_PAYLOAD_BYTES
    is_bad_welcome = packet.message_type == constants.TYPE_WELCOME and payload_size != 0
    if is_bad_join or is_bad_welcome:
        raise PacketError(ERROR_PAYLOAD, "payload does not fit message type")


def encode(packet):
    """Return the wire form of a packet. It does not validate: `struct` rejects out-of-range numbers."""
    return HEADER.pack(
        packet.version,
        packet.message_type,
        packet.flags,
        packet.session,
        packet.seq,
        packet.ack,
        packet.ack_bits,
        packet.client_time,
        packet.server_proc_us,
    ) + packet.payload
