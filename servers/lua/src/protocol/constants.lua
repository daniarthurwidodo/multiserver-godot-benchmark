-- Lua side of protocol/constants.json. A unit test compares the two.
local constants = {
  VERSION = 1,
  HEADER_BYTES = 31,
  MAX_PACKET_BYTES = 1200,
  MAX_PAYLOAD_BYTES = 1169,
  JOIN_PAYLOAD_BYTES = 1,
  WELCOME_PAYLOAD_BYTES = 0,
  ROOM_SIZE = 50,
  ROOM_SENDER_BYTES = 4,
  HISTOGRAM_SUB_BUCKETS = 32,
  FIGHTING_PLAYERS = 2,
  TICK_HZ = 60,
  INPUT_REDUNDANCY_MAX = 4,
  CHECKSUM_INTERVAL_FRAMES = 60,
  RETRANSMIT_MS = 100,
  RETRANSMIT_ATTEMPTS = 20,
  ACK_DELAY_MS = 20,
  XORSHIFT32_SEED = 2463534242,
  EVENT = { MATCH_START = 1, CHECKSUM = 2, DESYNC = 3, ACK = 4 },

  TYPE = { JOIN = 1, WELCOME = 2, INPUT = 3, SNAPSHOT = 4, EVENT = 5, PING = 6, RESULT = 7 },
  TYPE_NAMES = {
    [1] = "join", [2] = "welcome", [3] = "input", [4] = "snapshot",
    [5] = "event", [6] = "ping", [7] = "result",
  },

  FLAG_RELIABLE = 1,
  FLAG_FRAGMENT = 2,
  ALLOWED_FLAGS = 1,

  SCENARIO = { ECHO = 1, ROOM = 2, FIGHTING = 3, RACING = 4, BATTLE_ROYALE = 5 },
  SCENARIO_BY_NAME = { echo = 1, room = 2, fighting = 3, racing = 4, battle_royale = 5 },

  MAX_U32 = 4294967295,
  TWO_POW_31 = 2147483648,
  TWO_POW_32 = 4294967296,
}

return constants
