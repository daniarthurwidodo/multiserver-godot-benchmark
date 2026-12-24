import {
  ALLOWED_FLAGS,
  CLIENT_TIME_BYTES,
  HEADER_BYTES,
  JOIN_PAYLOAD_BYTES,
  MAX_PACKET_BYTES,
  MAX_PAYLOAD_BYTES,
  MessageType,
  VERSION,
  WELCOME_PAYLOAD_BYTES,
} from './constants.js';

const OFFSET_VERSION = 0;
const OFFSET_TYPE = 1;
const OFFSET_FLAGS = 2;
const OFFSET_SESSION = 3;
const OFFSET_SEQ = 7;
const OFFSET_ACK = 11;
const OFFSET_ACK_BITS = 15;
const OFFSET_CLIENT_TIME = 19;
const OFFSET_SERVER_PROC_US = 27;

/** Eight zero bytes. A message without a client time uses it. */
export const ZERO_CLIENT_TIME = Buffer.alloc(CLIENT_TIME_BYTES);

export class PacketError extends Error {
  constructor(code, message) {
    super(message);
    this.name = 'PacketError';
    this.code = code;
  }
}

// One shared error object for each reason. A hostile sender cannot make the server build stack traces.
export const ERR_TOO_SHORT = new PacketError('too_short', 'packet shorter than header');
export const ERR_TOO_LARGE = new PacketError('too_large', 'packet larger than maximum');
export const ERR_VERSION = new PacketError('version', 'wrong protocol version');
export const ERR_TYPE = new PacketError('type', 'unknown message type');
export const ERR_FLAGS = new PacketError('flags', 'reserved flag bit set');
export const ERR_PAYLOAD = new PacketError('payload', 'payload does not fit message type');

/**
 * One packet. `clientTime` is a view of the 8 wire bytes: the server sends it back without a BigInt.
 * @typedef {object} Packet
 * @property {number} version
 * @property {number} type
 * @property {number} flags
 * @property {number} session
 * @property {number} seq
 * @property {number} ack
 * @property {number} ackBits
 * @property {Buffer | bigint} clientTime
 * @property {number} serverProcUs
 * @property {Buffer} payload
 */

function validatePayload(packet) {
  if (packet.payload.length > MAX_PAYLOAD_BYTES) throw ERR_TOO_LARGE;
  if (packet.type === MessageType.JOIN && packet.payload.length !== JOIN_PAYLOAD_BYTES) throw ERR_PAYLOAD;
  if (packet.type === MessageType.WELCOME && packet.payload.length !== WELCOME_PAYLOAD_BYTES) throw ERR_PAYLOAD;
}

/** Throws a PacketError when the packet breaks a rule of SPEC section 1. */
export function validate(packet) {
  if (packet.version !== VERSION) throw ERR_VERSION;
  if (packet.type < MessageType.JOIN || packet.type > MessageType.RESULT) throw ERR_TYPE;
  if ((packet.flags & ~ALLOWED_FLAGS) !== 0) throw ERR_FLAGS;
  validatePayload(packet);
}

/**
 * Checks and parses one packet. The result points into `data`: do not change `data` while you use it.
 * @param {Buffer} data
 * @returns {Packet}
 */
export function decode(data) {
  if (data.length < HEADER_BYTES) throw ERR_TOO_SHORT;
  if (data.length > MAX_PACKET_BYTES) throw ERR_TOO_LARGE;
  const packet = {
    version: data[OFFSET_VERSION],
    type: data[OFFSET_TYPE],
    flags: data[OFFSET_FLAGS],
    session: data.readUInt32LE(OFFSET_SESSION),
    seq: data.readUInt32LE(OFFSET_SEQ),
    ack: data.readUInt32LE(OFFSET_ACK),
    ackBits: data.readUInt32LE(OFFSET_ACK_BITS),
    clientTime: data.subarray(OFFSET_CLIENT_TIME, OFFSET_CLIENT_TIME + CLIENT_TIME_BYTES),
    serverProcUs: data.readUInt32LE(OFFSET_SERVER_PROC_US),
    payload: data.subarray(HEADER_BYTES),
  };
  validate(packet);
  return packet;
}

function writeClientTime(wire, clientTime) {
  if (typeof clientTime === 'bigint') {
    wire.writeBigUInt64LE(clientTime, OFFSET_CLIENT_TIME);
    return;
  }
  if (clientTime.length !== CLIENT_TIME_BYTES) throw new RangeError('clientTime must have 8 bytes');
  clientTime.copy(wire, OFFSET_CLIENT_TIME);
}

/**
 * Validates the packet and returns its wire form.
 * @param {Packet} packet
 * @returns {Buffer}
 */
export function encode(packet) {
  validate(packet);
  const wire = Buffer.allocUnsafe(HEADER_BYTES + packet.payload.length);
  wire[OFFSET_VERSION] = packet.version;
  wire[OFFSET_TYPE] = packet.type;
  wire[OFFSET_FLAGS] = packet.flags;
  wire.writeUInt32LE(packet.session, OFFSET_SESSION);
  wire.writeUInt32LE(packet.seq, OFFSET_SEQ);
  wire.writeUInt32LE(packet.ack, OFFSET_ACK);
  wire.writeUInt32LE(packet.ackBits, OFFSET_ACK_BITS);
  writeClientTime(wire, packet.clientTime);
  wire.writeUInt32LE(packet.serverProcUs, OFFSET_SERVER_PROC_US);
  packet.payload.copy(wire, HEADER_BYTES);
  return wire;
}
