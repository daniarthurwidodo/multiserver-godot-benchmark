"""Values of protocol/constants.json. A unit test checks that both files agree."""

VERSION = 1
HEADER_BYTES = 31
MAX_PACKET_BYTES = 1200
MAX_PAYLOAD_BYTES = MAX_PACKET_BYTES - HEADER_BYTES
JOIN_PAYLOAD_BYTES = 1
ROOM_SIZE = 50
ROOM_SENDER_BYTES = 4
UINT32_MASK = 0xFFFFFFFF
UINT64_MASK = 0xFFFFFFFFFFFFFFFF

TYPE_JOIN = 1
TYPE_WELCOME = 2
TYPE_INPUT = 3
TYPE_SNAPSHOT = 4
TYPE_EVENT = 5
TYPE_PING = 6
TYPE_RESULT = 7

TYPE_NAMES = {
    TYPE_JOIN: "join",
    TYPE_WELCOME: "welcome",
    TYPE_INPUT: "input",
    TYPE_SNAPSHOT: "snapshot",
    TYPE_EVENT: "event",
    TYPE_PING: "ping",
    TYPE_RESULT: "result",
}

FLAG_RELIABLE = 1
FLAG_FRAGMENT = 2
# The fragment flag is reserved and rejected in v1.
ALLOWED_FLAGS = FLAG_RELIABLE

SCENARIO_ECHO = 1
SCENARIO_ROOM = 2

SCENARIO_IDS = {
    "echo": SCENARIO_ECHO,
    "room": SCENARIO_ROOM,
    "fighting": 3,
    "racing": 4,
    "battle_royale": 5,
}
