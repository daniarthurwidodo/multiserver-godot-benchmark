package protocol

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"
)

type vectorPacket struct {
	Version      uint8  `json:"version"`
	Type         string `json:"type"`
	Flags        uint8  `json:"flags"`
	Session      uint32 `json:"session"`
	Seq          uint32 `json:"seq"`
	Ack          uint32 `json:"ack"`
	AckBits      uint32 `json:"ack_bits"`
	ClientTime   string `json:"client_time"`
	ServerProcUS uint32 `json:"server_proc_us"`
	PayloadHex   string `json:"payload_hex"`
}

type vector struct {
	Name   string       `json:"name"`
	Valid  bool         `json:"valid"`
	Error  string       `json:"error"`
	Hex    string       `json:"hex"`
	Packet vectorPacket `json:"packet"`
}

var errorByName = map[string]error{
	"too_short": ErrTooShort, "too_large": ErrTooLarge, "version": ErrVersion,
	"type": ErrType, "flags": ErrFlags, "payload": ErrPayload,
}

func loadVectors(t *testing.T) []vector {
	t.Helper()
	raw, err := os.ReadFile("vectors/packets.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []vector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	return vectors
}

func expectedPacket(t *testing.T, fields vectorPacket) Packet {
	t.Helper()
	clientTime, err := strconv.ParseUint(fields.ClientTime, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := hex.DecodeString(fields.PayloadHex)
	if err != nil {
		t.Fatal(err)
	}
	var messageType MessageType
	for candidate, name := range typeNames {
		if name == fields.Type {
			messageType = candidate
		}
	}
	return Packet{
		Version: fields.Version, Type: messageType, Flags: fields.Flags, Session: fields.Session,
		Seq: fields.Seq, Ack: fields.Ack, AckBits: fields.AckBits, ClientTime: clientTime,
		ServerProcUS: fields.ServerProcUS, Payload: payload,
	}
}

func TestVectors(t *testing.T) {
	for _, item := range loadVectors(t) {
		t.Run(item.Name, func(t *testing.T) {
			wire, err := hex.DecodeString(item.Hex)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := Decode(wire)
			if !item.Valid {
				if !errors.Is(err, errorByName[item.Error]) {
					t.Fatalf("want error %s, got %v", item.Error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := expectedPacket(t, item.Packet)
			if !bytes.Equal(decoded.Payload, want.Payload) {
				t.Fatalf("payload differs")
			}
			decoded.Payload, want.Payload = nil, nil
			if !reflect.DeepEqual(decoded, want) {
				t.Fatalf("decoded %+v, want %+v", decoded, want)
			}
			encoded, err := expectedPacket(t, item.Packet).Encode()
			if err != nil || !bytes.Equal(encoded, wire) {
				t.Fatalf("encode differs: %x vs %x (%v)", encoded, wire, err)
			}
		})
	}
}

func TestConstantsMatchJSON(t *testing.T) {
	raw, err := os.ReadFile("constants.json")
	if err != nil {
		t.Fatal(err)
	}
	var constants struct {
		Version                int              `json:"protocol_version"`
		HeaderBytes            int              `json:"header_bytes"`
		MaxPacket              int              `json:"max_packet_bytes"`
		MessageTypes           map[string]uint8 `json:"message_types"`
		Flags                  map[string]uint8 `json:"flags"`
		Scenarios              map[string]uint8 `json:"scenarios"`
		JoinPayload            int              `json:"join_payload_bytes"`
		RoomSize               int              `json:"room_size"`
		RoomSender             int              `json:"room_sender_bytes"`
		FightingPlayers        int              `json:"fighting_players"`
		TickHz                 int              `json:"tick_hz"`
		InputRedundancyMax     int              `json:"input_redundancy_max"`
		ChecksumIntervalFrames int              `json:"checksum_interval_frames"`
		RetransmitMs           int              `json:"retransmit_ms"`
		RetransmitAttempts     int              `json:"retransmit_attempts"`
		AckDelayMs             int              `json:"ack_delay_ms"`
		Xorshift32Seed         uint32           `json:"xorshift32_seed"`
		EventKinds             map[string]uint8 `json:"event_kinds"`
	}
	if err := json.Unmarshal(raw, &constants); err != nil {
		t.Fatal(err)
	}
	if constants.Version != Version || constants.HeaderBytes != HeaderBytes ||
		constants.MaxPacket != MaxPacketBytes || constants.JoinPayload != JoinPayloadBytes ||
		constants.RoomSize != RoomSize || constants.RoomSender != RoomSenderBytes {
		t.Fatalf("scalar constants differ from constants.json")
	}
	if constants.FightingPlayers != FightingPlayers || constants.TickHz != TickHz ||
		constants.InputRedundancyMax != InputRedundancyMax || constants.ChecksumIntervalFrames != ChecksumIntervalFrames ||
		constants.RetransmitMs != RetransmitMs || constants.RetransmitAttempts != RetransmitAttempts ||
		constants.AckDelayMs != AckDelayMs || constants.Xorshift32Seed != Xorshift32Seed {
		t.Fatalf("fighting constants differ from constants.json")
	}
	eventKinds := map[string]EventKind{"match_start": EventMatchStart, "checksum": EventChecksum, "desync": EventDesync, "ack": EventAck}
	for name, kind := range eventKinds {
		if constants.EventKinds[name] != uint8(kind) {
			t.Fatalf("event kind %s differs", name)
		}
	}
	for value, name := range typeNames {
		if constants.MessageTypes[name] != uint8(value) {
			t.Fatalf("message type %s differs", name)
		}
	}
	if constants.Flags["reliable"] != FlagReliable || constants.Flags["fragment"] != FlagFragment {
		t.Fatalf("flags differ")
	}
	for name, id := range scenarioNames {
		if constants.Scenarios[name] != uint8(id) {
			t.Fatalf("scenario %s differs", name)
		}
	}
}
