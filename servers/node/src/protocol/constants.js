// The values of protocol/constants.json. A unit test compares both.

export const VERSION = 1;
export const HEADER_BYTES = 31;
export const MAX_PACKET_BYTES = 1200;
export const MAX_PAYLOAD_BYTES = MAX_PACKET_BYTES - HEADER_BYTES;
export const JOIN_PAYLOAD_BYTES = 1;
export const WELCOME_PAYLOAD_BYTES = 0;
export const CLIENT_TIME_BYTES = 8;
export const ROOM_SIZE = 50;
export const ROOM_SENDER_BYTES = 4;
export const HISTOGRAM_SUB_BUCKETS = 32;

export const FLAG_RELIABLE = 1;
export const FLAG_FRAGMENT = 2;
export const ALLOWED_FLAGS = FLAG_RELIABLE;

export const MessageType = Object.freeze({
  JOIN: 1,
  WELCOME: 2,
  INPUT: 3,
  SNAPSHOT: 4,
  EVENT: 5,
  PING: 6,
  RESULT: 7,
});

export const MESSAGE_TYPE_NAMES = Object.freeze(
  Object.fromEntries(Object.entries(MessageType).map(([name, value]) => [value, name.toLowerCase()])),
);

export const SCENARIO_IDS = Object.freeze({
  echo: 1,
  room: 2,
  fighting: 3,
  racing: 4,
  battle_royale: 5,
});
