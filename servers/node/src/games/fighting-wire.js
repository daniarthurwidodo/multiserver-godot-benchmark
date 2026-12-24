import { EventKind, FLAG_RELIABLE, INPUT_REDUNDANCY_MAX, MessageType } from '../protocol/constants.js';

// Payload sizes of the fighting messages. See SPEC "Fighting flow".
const U32_BYTES = 4;
const KIND_BYTES = 1;
const BUTTONS_BYTES = 2;
const INPUT_HEADER_BYTES = U32_BYTES + 1;
const INPUT_MIN_BYTES = INPUT_HEADER_BYTES + BUTTONS_BYTES;
const MATCH_START_BYTES = KIND_BYTES + 1 + U32_BYTES;
const DESYNC_BYTES = KIND_BYTES + U32_BYTES;
export const CHECKSUM_BYTES = KIND_BYTES + 2 * U32_BYTES;
export const RESULT_BYTES = 1 + 2 * U32_BYTES;
export const RESULT_SAME = 0;
export const RESULT_DIFFERENT = 1;

/** True when the payload is frame (u32), count (1 to 4) and `count` buttons (u16 each). */
export function isValidInput(payload) {
  if (payload.length < INPUT_MIN_BYTES) return false;
  const count = payload[U32_BYTES];
  if (count < 1 || count > INPUT_REDUNDANCY_MAX) return false;
  return payload.length === INPUT_HEADER_BYTES + BUTTONS_BYTES * count;
}

export function reliableEvent(payload) {
  return { type: MessageType.EVENT, flags: FLAG_RELIABLE, payload };
}

export function matchStartPayload({ slot, seed }) {
  const payload = Buffer.alloc(MATCH_START_BYTES);
  payload[0] = EventKind.MATCH_START;
  payload[KIND_BYTES] = slot;
  payload.writeUInt32LE(seed, KIND_BYTES + 1);
  return payload;
}

export function desyncPayload(frame) {
  const payload = Buffer.alloc(DESYNC_BYTES);
  payload[0] = EventKind.DESYNC;
  payload.writeUInt32LE(frame, KIND_BYTES);
  return payload;
}

export function resultReplyPayload({ status, first }) {
  return Buffer.concat([Buffer.from([status]), first]);
}

/** Reads frame and hash from a checksum event payload of the right size. */
export function checksumFields(payload) {
  return { frame: payload.readUInt32LE(KIND_BYTES), hash: payload.readUInt32LE(KIND_BYTES + U32_BYTES) };
}
