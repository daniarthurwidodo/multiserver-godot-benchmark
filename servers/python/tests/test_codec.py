import unittest

from mpbench.protocol import PacketError, constants, decode, encode
from tests.protocol_files import load_constants, load_vectors

PACKET_FIELDS = ("version", "flags", "session", "seq", "ack", "ack_bits", "server_proc_us")


class ConstantsTest(unittest.TestCase):
    def test_constants_match_constants_json(self):
        shared = load_constants()
        self.assertEqual(constants.VERSION, shared["protocol_version"])
        self.assertEqual(constants.HEADER_BYTES, shared["header_bytes"])
        self.assertEqual(constants.MAX_PACKET_BYTES, shared["max_packet_bytes"])
        self.assertEqual(constants.JOIN_PAYLOAD_BYTES, shared["join_payload_bytes"])
        self.assertEqual(constants.ROOM_SIZE, shared["room_size"])
        self.assertEqual(constants.ROOM_SENDER_BYTES, shared["room_sender_bytes"])
        self.assertEqual(constants.SCENARIO_IDS, shared["scenarios"])
        self.assertEqual({name: value for value, name in constants.TYPE_NAMES.items()}, shared["message_types"])
        self.assertEqual(constants.FLAG_RELIABLE, shared["flags"]["reliable"])
        self.assertEqual(constants.FLAG_FRAGMENT, shared["flags"]["fragment"])


class VectorsTest(unittest.TestCase):
    def test_every_vector_is_checked(self):
        vectors = load_vectors()
        self.assertGreaterEqual(len(vectors), 23)
        for vector in vectors:
            with self.subTest(vector["name"]):
                if vector["valid"]:
                    self.check_valid(vector)
                else:
                    self.check_invalid(vector)

    def check_valid(self, vector):
        wire = bytes.fromhex(vector["hex"])
        expected = vector["packet"]
        packet = decode(wire)
        for field in PACKET_FIELDS:
            self.assertEqual(getattr(packet, field), expected[field], field)
        self.assertEqual(constants.TYPE_NAMES[packet.message_type], expected["type"])
        self.assertEqual(packet.client_time, int(expected["client_time"]))
        self.assertEqual(packet.payload, bytes.fromhex(expected["payload_hex"]))
        self.assertEqual(encode(packet), wire)

    def check_invalid(self, vector):
        with self.assertRaises(PacketError) as raised:
            decode(bytes.fromhex(vector["hex"]))
        self.assertEqual(raised.exception.code, vector["error"])

    def test_payload_is_a_copy(self):
        wire = bytearray.fromhex(load_vectors()[3]["hex"])
        packet = decode(bytes(wire))
        wire[-1] ^= 0xFF
        self.assertEqual(packet.payload, bytes.fromhex("deadbeef"))


if __name__ == "__main__":
    unittest.main()
