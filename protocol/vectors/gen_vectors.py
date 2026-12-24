"""Write packets.json. Run: python3 protocol/vectors/gen_vectors.py
This script does not use any server codec. It is the independent source of the vectors."""
import json
import os
import struct

HEADER_FORMAT = "<BBBIIIIQI"
HEADER_BYTES = 31
MAX_PACKET_BYTES = 1200
TYPES = {"join": 1, "welcome": 2, "input": 3, "snapshot": 4, "event": 5, "ping": 6, "result": 7}
U32_MAX = 0xFFFFFFFF
U64_MAX = 0xFFFFFFFFFFFFFFFF
FLOAT_SAFE_LIMIT = 2**53


def build(version=1, type_value=6, flags=0, session=0, seq=0, ack=0, ack_bits=0,
          client_time=0, proc_us=0, payload=b""):
    header = struct.pack(HEADER_FORMAT, version, type_value, flags, session, seq, ack,
                         ack_bits, client_time, proc_us)
    assert len(header) == HEADER_BYTES
    return header + payload


def valid(name, type_name, payload=b"", **fields):
    raw = build(type_value=TYPES[type_name], payload=payload, **fields)
    packet = {
        "version": fields.get("version", 1),
        "type": type_name,
        "flags": fields.get("flags", 0),
        "session": fields.get("session", 0),
        "seq": fields.get("seq", 0),
        "ack": fields.get("ack", 0),
        "ack_bits": fields.get("ack_bits", 0),
        "client_time": str(fields.get("client_time", 0)),
        "server_proc_us": fields.get("proc_us", 0),
        "payload_hex": payload.hex(),
    }
    return {"name": name, "valid": True, "hex": raw.hex(), "packet": packet}


def invalid(name, error, raw):
    return {"name": name, "valid": False, "error": error, "hex": raw.hex()}


vectors = [
    valid("join_echo", "join", b"\x01", seq=1, client_time=1000000),
    valid("welcome", "welcome", session=42, seq=1, client_time=1000000, proc_us=35),
    valid("ping_empty_payload", "ping", session=42, seq=2, client_time=2000000),
    valid("ping_payload", "ping", bytes.fromhex("deadbeef"), session=42, seq=3, client_time=3),
    valid("ping_all_max", "ping", b"\x00", flags=1, session=U32_MAX, seq=U32_MAX, ack=U32_MAX,
          ack_bits=U32_MAX, client_time=U64_MAX, proc_us=U32_MAX),
    valid("ping_u64_above_float_limit", "ping", session=1, seq=1, client_time=FLOAT_SAFE_LIMIT + 1),
    valid("ping_byte_order", "ping", session=0x01020304, seq=0x05060708, ack=0x090A0B0C,
          ack_bits=0x0D0E0F10, client_time=0x1112131415161718, proc_us=0x191A1B1C),
    valid("ping_reliable_flag", "ping", flags=1, session=7, seq=9, client_time=9),
    valid("ping_max_size", "ping", bytes(i % 251 for i in range(MAX_PACKET_BYTES - HEADER_BYTES)),
          session=7, seq=10, client_time=10),
]

good_ping = build(session=1, seq=1, client_time=1)
vectors += [
    invalid("empty", "too_short", b""),
    invalid("one_byte_short_of_header", "too_short", good_ping[:HEADER_BYTES - 1]),
    invalid("one_byte_over_max", "too_large", good_ping + bytes(MAX_PACKET_BYTES + 1 - HEADER_BYTES)),
    invalid("version_0", "version", build(version=0)),
    invalid("version_2", "version", build(version=2)),
    invalid("type_0", "type", build(type_value=0)),
    invalid("type_8", "type", build(type_value=8)),
    invalid("type_255", "type", build(type_value=255)),
    invalid("flag_bit_2", "flags", build(flags=4)),
    invalid("flag_fragment_reserved", "flags", build(flags=2)),
    invalid("flag_bit_7", "flags", build(flags=128)),
    invalid("join_empty_payload", "payload", build(type_value=1)),
    invalid("join_two_byte_payload", "payload", build(type_value=1, payload=b"\x01\x01")),
    invalid("welcome_with_payload", "payload", build(type_value=2, payload=b"\x00")),
]

out_path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "packets.json")
with open(out_path, "w") as out_file:
    json.dump(vectors, out_file, indent=1)
    out_file.write("\n")
print(f"wrote {len(vectors)} vectors to {out_path}")
