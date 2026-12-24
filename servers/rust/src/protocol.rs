//! The Rust side of protocol/SPEC.md. Values must match protocol/constants.json.
//! Shared base: every module can use it.

use std::fmt;

pub const VERSION: u8 = 1;
pub const HEADER_BYTES: usize = 31;
pub const MAX_PACKET_BYTES: usize = 1200;
pub const MAX_PAYLOAD_BYTES: usize = MAX_PACKET_BYTES - HEADER_BYTES;
pub const JOIN_PAYLOAD_BYTES: usize = 1;
pub const ROOM_SIZE: usize = 50;
pub const ROOM_SENDER_BYTES: usize = 4;
pub const FIGHTING_PLAYERS: usize = 2;
pub const INPUT_REDUNDANCY_MAX: usize = 4;
pub const RETRANSMIT_MS: i64 = 100;
pub const RETRANSMIT_ATTEMPTS: u32 = 20;
pub const ACK_DELAY_MS: i64 = 20;
pub const XORSHIFT32_SEED: u32 = 2_463_534_242;

// Event kinds: the first payload byte of an event packet.
pub const EVENT_MATCH_START: u8 = 1;
pub const EVENT_CHECKSUM: u8 = 2;
pub const EVENT_DESYNC: u8 = 3;
pub const EVENT_ACK: u8 = 4;

pub const FLAG_RELIABLE: u8 = 1;
pub const FLAG_FRAGMENT: u8 = 2;
// Bit 1 (fragment) is reserved and rejected in v1.
const ALLOWED_FLAGS: u8 = FLAG_RELIABLE;

// Header field offsets, see SPEC.md section 1.
const OFFSET_VERSION: usize = 0;
const OFFSET_TYPE: usize = 1;
const OFFSET_FLAGS: usize = 2;
const OFFSET_SESSION: usize = 3;
const OFFSET_SEQ: usize = 7;
const OFFSET_ACK: usize = 11;
const OFFSET_ACK_BITS: usize = 15;
const OFFSET_CLIENT_TIME: usize = 19;
const OFFSET_PROC_US: usize = 27;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum MessageType {
    Join = 1,
    Welcome = 2,
    Input = 3,
    Snapshot = 4,
    Event = 5,
    Ping = 6,
    Result = 7,
}

impl MessageType {
    pub fn from_byte(value: u8) -> Option<MessageType> {
        match value {
            1 => Some(MessageType::Join),
            2 => Some(MessageType::Welcome),
            3 => Some(MessageType::Input),
            4 => Some(MessageType::Snapshot),
            5 => Some(MessageType::Event),
            6 => Some(MessageType::Ping),
            7 => Some(MessageType::Result),
            _ => None,
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            MessageType::Join => "join",
            MessageType::Welcome => "welcome",
            MessageType::Input => "input",
            MessageType::Snapshot => "snapshot",
            MessageType::Event => "event",
            MessageType::Ping => "ping",
            MessageType::Result => "result",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Scenario {
    Echo = 1,
    Room = 2,
    Fighting = 3,
    Racing = 4,
    BattleRoyale = 5,
}

impl Scenario {
    pub fn parse(name: &str) -> Option<Scenario> {
        match name {
            "echo" => Some(Scenario::Echo),
            "room" => Some(Scenario::Room),
            "fighting" => Some(Scenario::Fighting),
            "racing" => Some(Scenario::Racing),
            "battle_royale" => Some(Scenario::BattleRoyale),
            _ => None,
        }
    }

    pub fn id(self) -> u8 {
        self as u8
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum CodecError {
    TooShort,
    TooLarge,
    Version,
    Type,
    Flags,
    Payload,
}

impl CodecError {
    /// The reason text for a reject log line. It has no dynamic part, so a hot path does not allocate.
    pub fn reason(self) -> &'static str {
        match self {
            CodecError::TooShort => "invalid packet: packet shorter than header",
            CodecError::TooLarge => "invalid packet: packet larger than maximum",
            CodecError::Version => "invalid packet: wrong protocol version",
            CodecError::Type => "invalid packet: unknown message type",
            CodecError::Flags => "invalid packet: reserved flag bit set",
            CodecError::Payload => "invalid packet: payload does not fit message type",
        }
    }
}

impl fmt::Display for CodecError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.reason())
    }
}

impl std::error::Error for CodecError {}

/// The header fields that the session layer sets when it sends a packet.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Stamp {
    pub session: u32,
    pub seq: u32,
    pub ack: u32,
    pub ack_bits: u32,
    pub server_proc_us: u32,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Packet {
    pub version: u8,
    pub msg_type: MessageType,
    pub flags: u8,
    pub session: u32,
    pub seq: u32,
    pub ack: u32,
    pub ack_bits: u32,
    pub client_time: u64,
    pub server_proc_us: u32,
    pub payload: Vec<u8>,
}

impl Packet {
    /// A packet that a game sends. The session sets `session`, `seq` and `server_proc_us` when it writes the packet.
    pub fn new(msg_type: MessageType, client_time: u64, payload: Vec<u8>) -> Packet {
        Packet {
            version: VERSION,
            msg_type,
            flags: 0,
            session: 0,
            seq: 0,
            ack: 0,
            ack_bits: 0,
            client_time,
            server_proc_us: 0,
            payload,
        }
    }

    fn validate(&self) -> Result<(), CodecError> {
        if self.version != VERSION {
            return Err(CodecError::Version);
        }
        if self.flags & !ALLOWED_FLAGS != 0 {
            return Err(CodecError::Flags);
        }
        self.validate_payload()
    }

    fn validate_payload(&self) -> Result<(), CodecError> {
        if self.payload.len() > MAX_PAYLOAD_BYTES {
            return Err(CodecError::TooLarge);
        }
        if self.msg_type == MessageType::Join && self.payload.len() != JOIN_PAYLOAD_BYTES {
            return Err(CodecError::Payload);
        }
        if self.msg_type == MessageType::Welcome && !self.payload.is_empty() {
            return Err(CodecError::Payload);
        }
        Ok(())
    }

    /// Returns the wire form of the packet.
    pub fn encode(&self) -> Result<Vec<u8>, CodecError> {
        self.encode_with(self.session, self.seq, self.server_proc_us)
    }

    /// Returns the wire form with another session, seq and server_proc_us.
    /// The room game uses it to send one packet to many players without a copy of the payload.
    pub fn encode_with(&self, session: u32, seq: u32, server_proc_us: u32) -> Result<Vec<u8>, CodecError> {
        self.encode_stamped(&Stamp { session, seq, ack: self.ack, ack_bits: self.ack_bits, server_proc_us })
    }

    /// Returns the wire form with the header fields that the session layer owns.
    pub fn encode_stamped(&self, stamp: &Stamp) -> Result<Vec<u8>, CodecError> {
        self.validate()?;
        let mut wire = Vec::with_capacity(HEADER_BYTES + self.payload.len());
        wire.push(self.version);
        wire.push(self.msg_type as u8);
        wire.push(self.flags);
        wire.extend_from_slice(&stamp.session.to_le_bytes());
        wire.extend_from_slice(&stamp.seq.to_le_bytes());
        wire.extend_from_slice(&stamp.ack.to_le_bytes());
        wire.extend_from_slice(&stamp.ack_bits.to_le_bytes());
        wire.extend_from_slice(&self.client_time.to_le_bytes());
        wire.extend_from_slice(&stamp.server_proc_us.to_le_bytes());
        wire.extend_from_slice(&self.payload);
        Ok(wire)
    }
}

fn read_u32(data: &[u8], offset: usize) -> u32 {
    u32::from_le_bytes([data[offset], data[offset + 1], data[offset + 2], data[offset + 3]])
}

fn read_u64(data: &[u8], offset: usize) -> u64 {
    let mut bytes = [0u8; 8];
    bytes.copy_from_slice(&data[offset..offset + 8]);
    u64::from_le_bytes(bytes)
}

/// Checks and parses one packet. The payload is a copy: the caller may reuse `data`.
pub fn decode(data: &[u8]) -> Result<Packet, CodecError> {
    if data.len() < HEADER_BYTES {
        return Err(CodecError::TooShort);
    }
    if data.len() > MAX_PACKET_BYTES {
        return Err(CodecError::TooLarge);
    }
    if data[OFFSET_VERSION] != VERSION {
        return Err(CodecError::Version);
    }
    let msg_type = MessageType::from_byte(data[OFFSET_TYPE]).ok_or(CodecError::Type)?;
    let packet = Packet {
        version: data[OFFSET_VERSION],
        msg_type,
        flags: data[OFFSET_FLAGS],
        session: read_u32(data, OFFSET_SESSION),
        seq: read_u32(data, OFFSET_SEQ),
        ack: read_u32(data, OFFSET_ACK),
        ack_bits: read_u32(data, OFFSET_ACK_BITS),
        client_time: read_u64(data, OFFSET_CLIENT_TIME),
        server_proc_us: read_u32(data, OFFSET_PROC_US),
        payload: data[HEADER_BYTES..].to_vec(),
    };
    packet.validate()?;
    Ok(packet)
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::Value;

    const VECTORS_PATH: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/../../protocol/vectors/packets.json");
    const CONSTANTS_PATH: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/../../protocol/constants.json");

    fn read_json(path: &str) -> Value {
        let text = std::fs::read_to_string(path).expect("read JSON file");
        serde_json::from_str(&text).expect("parse JSON file")
    }

    fn from_hex(text: &str) -> Vec<u8> {
        assert!(text.len() % 2 == 0, "odd hex length");
        (0..text.len())
            .step_by(2)
            .map(|index| u8::from_str_radix(&text[index..index + 2], 16).expect("hex digit"))
            .collect()
    }

    fn error_by_name(name: &str) -> CodecError {
        match name {
            "too_short" => CodecError::TooShort,
            "too_large" => CodecError::TooLarge,
            "version" => CodecError::Version,
            "type" => CodecError::Type,
            "flags" => CodecError::Flags,
            "payload" => CodecError::Payload,
            other => panic!("unknown error name {other}"),
        }
    }

    fn type_by_name(name: &str) -> MessageType {
        (1..=7)
            .filter_map(MessageType::from_byte)
            .find(|candidate| candidate.name() == name)
            .expect("known message type name")
    }

    fn number(fields: &Value, key: &str) -> u64 {
        fields[key].as_u64().expect("number field")
    }

    fn expected_packet(fields: &Value) -> Packet {
        Packet {
            version: number(fields, "version") as u8,
            msg_type: type_by_name(fields["type"].as_str().expect("type name")),
            flags: number(fields, "flags") as u8,
            session: number(fields, "session") as u32,
            seq: number(fields, "seq") as u32,
            ack: number(fields, "ack") as u32,
            ack_bits: number(fields, "ack_bits") as u32,
            client_time: fields["client_time"].as_str().expect("client_time text").parse().expect("u64"),
            server_proc_us: number(fields, "server_proc_us") as u32,
            payload: from_hex(fields["payload_hex"].as_str().expect("payload_hex")),
        }
    }

    #[test]
    fn all_vectors_decode_and_encode() {
        let vectors = read_json(VECTORS_PATH);
        let vectors = vectors.as_array().expect("vector list");
        assert!(!vectors.is_empty());
        for item in vectors {
            let name = item["name"].as_str().expect("name");
            let wire = from_hex(item["hex"].as_str().expect("hex"));
            let decoded = decode(&wire);
            if !item["valid"].as_bool().expect("valid") {
                let want = error_by_name(item["error"].as_str().expect("error name"));
                assert_eq!(decoded, Err(want), "vector {name}");
                continue;
            }
            let want = expected_packet(&item["packet"]);
            assert_eq!(decoded, Ok(want.clone()), "vector {name}");
            assert_eq!(want.encode(), Ok(wire), "vector {name} encode");
        }
    }

    #[test]
    fn encode_with_changes_only_session_seq_and_proc() {
        let packet = Packet::new(MessageType::Ping, 77, vec![1, 2, 3, 4]);
        let wire = packet.encode_with(9, 10, 11).expect("encode");
        let decoded = decode(&wire).expect("decode");
        assert_eq!((decoded.session, decoded.seq, decoded.server_proc_us), (9, 10, 11));
        assert_eq!((decoded.client_time, decoded.payload), (77, vec![1, 2, 3, 4]));
    }

    #[test]
    fn encode_stamped_sets_the_ack_fields() {
        let packet = Packet::new(MessageType::Ping, 5, vec![9]);
        let stamp = Stamp { session: 1, seq: 2, ack: 3, ack_bits: 4, server_proc_us: 5 };
        let decoded = decode(&packet.encode_stamped(&stamp).expect("encode")).expect("decode");
        assert_eq!((decoded.session, decoded.seq, decoded.ack, decoded.ack_bits, decoded.server_proc_us), (1, 2, 3, 4, 5));
    }

    #[test]
    fn encode_rejects_a_bad_packet() {
        let mut packet = Packet::new(MessageType::Welcome, 1, vec![1]);
        assert_eq!(packet.encode(), Err(CodecError::Payload));
        packet = Packet::new(MessageType::Ping, 1, vec![0; MAX_PAYLOAD_BYTES + 1]);
        assert_eq!(packet.encode(), Err(CodecError::TooLarge));
    }

    #[test]
    fn constants_match_json() {
        let constants = read_json(CONSTANTS_PATH);
        assert_eq!(number(&constants, "protocol_version"), u64::from(VERSION));
        assert_eq!(number(&constants, "header_bytes"), HEADER_BYTES as u64);
        assert_eq!(number(&constants, "max_packet_bytes"), MAX_PACKET_BYTES as u64);
        assert_eq!(number(&constants, "join_payload_bytes"), JOIN_PAYLOAD_BYTES as u64);
        assert_eq!(number(&constants, "room_size"), ROOM_SIZE as u64);
        assert_eq!(number(&constants, "room_sender_bytes"), ROOM_SENDER_BYTES as u64);
        for value in 1..=7u8 {
            let name = MessageType::from_byte(value).expect("type").name();
            assert_eq!(number(&constants["message_types"], name), u64::from(value));
        }
        assert_eq!(number(&constants["flags"], "reliable"), u64::from(FLAG_RELIABLE));
        assert_eq!(number(&constants["flags"], "fragment"), u64::from(FLAG_FRAGMENT));
        assert_eq!(number(&constants, "fighting_players"), FIGHTING_PLAYERS as u64);
        assert_eq!(number(&constants, "input_redundancy_max"), INPUT_REDUNDANCY_MAX as u64);
        assert_eq!(number(&constants, "retransmit_ms"), RETRANSMIT_MS as u64);
        assert_eq!(number(&constants, "retransmit_attempts"), u64::from(RETRANSMIT_ATTEMPTS));
        assert_eq!(number(&constants, "ack_delay_ms"), ACK_DELAY_MS as u64);
        assert_eq!(number(&constants, "xorshift32_seed"), u64::from(XORSHIFT32_SEED));
        for (name, kind) in [("match_start", EVENT_MATCH_START), ("checksum", EVENT_CHECKSUM), ("desync", EVENT_DESYNC), ("ack", EVENT_ACK)] {
            assert_eq!(number(&constants["event_kinds"], name), u64::from(kind));
        }
        for (name, scenario) in [("echo", Scenario::Echo), ("room", Scenario::Room), ("fighting", Scenario::Fighting)] {
            assert_eq!(number(&constants["scenarios"], name), u64::from(scenario.id()));
            assert_eq!(Scenario::parse(name), Some(scenario));
        }
        assert_eq!(Scenario::parse("nope"), None);
    }
}
