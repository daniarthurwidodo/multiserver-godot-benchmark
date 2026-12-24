package protocol

import (
	"encoding/binary"
	"errors"
)

var (
	ErrTooShort = errors.New("packet shorter than header")
	ErrTooLarge = errors.New("packet larger than maximum")
	ErrVersion  = errors.New("wrong protocol version")
	ErrType     = errors.New("unknown message type")
	ErrFlags    = errors.New("reserved flag bit set")
	ErrPayload  = errors.New("payload does not fit message type")
)

// Header field offsets, see SPEC.md section 1.
const (
	offsetVersion    = 0
	offsetType       = 1
	offsetFlags      = 2
	offsetSession    = 3
	offsetSeq        = 7
	offsetAck        = 11
	offsetAckBits    = 15
	offsetClientTime = 19
	offsetProcUS     = 27
)

type Packet struct {
	Version      uint8
	Type         MessageType
	Flags        uint8
	Session      uint32
	Seq          uint32
	Ack          uint32
	AckBits      uint32
	ClientTime   uint64
	ServerProcUS uint32
	Payload      []byte
}

// Decode checks and parses one packet. The payload is a copy: the caller may reuse data.
func Decode(data []byte) (Packet, error) {
	if len(data) < HeaderBytes {
		return Packet{}, ErrTooShort
	}
	if len(data) > MaxPacketBytes {
		return Packet{}, ErrTooLarge
	}
	packet := Packet{
		Version:      data[offsetVersion],
		Type:         MessageType(data[offsetType]),
		Flags:        data[offsetFlags],
		Session:      binary.LittleEndian.Uint32(data[offsetSession:]),
		Seq:          binary.LittleEndian.Uint32(data[offsetSeq:]),
		Ack:          binary.LittleEndian.Uint32(data[offsetAck:]),
		AckBits:      binary.LittleEndian.Uint32(data[offsetAckBits:]),
		ClientTime:   binary.LittleEndian.Uint64(data[offsetClientTime:]),
		ServerProcUS: binary.LittleEndian.Uint32(data[offsetProcUS:]),
		Payload:      append([]byte(nil), data[HeaderBytes:]...),
	}
	return packet, packet.validate()
}

func (packet Packet) validate() error {
	if packet.Version != Version {
		return ErrVersion
	}
	if _, known := typeNames[packet.Type]; !known {
		return ErrType
	}
	if packet.Flags&^AllowedFlags != 0 {
		return ErrFlags
	}
	return packet.validatePayload()
}

func (packet Packet) validatePayload() error {
	if len(packet.Payload) > MaxPayloadBytes {
		return ErrTooLarge
	}
	if packet.Type == TypeJoin && len(packet.Payload) != JoinPayloadBytes {
		return ErrPayload
	}
	if packet.Type == TypeWelcome && len(packet.Payload) != 0 {
		return ErrPayload
	}
	return nil
}

// AppendTo validates the packet and appends its wire form to buffer.
func (packet Packet) AppendTo(buffer []byte) ([]byte, error) {
	if err := packet.validate(); err != nil {
		return buffer, err
	}
	start := len(buffer)
	buffer = append(buffer, make([]byte, HeaderBytes)...)
	header := buffer[start:]
	header[offsetVersion] = packet.Version
	header[offsetType] = byte(packet.Type)
	header[offsetFlags] = packet.Flags
	binary.LittleEndian.PutUint32(header[offsetSession:], packet.Session)
	binary.LittleEndian.PutUint32(header[offsetSeq:], packet.Seq)
	binary.LittleEndian.PutUint32(header[offsetAck:], packet.Ack)
	binary.LittleEndian.PutUint32(header[offsetAckBits:], packet.AckBits)
	binary.LittleEndian.PutUint64(header[offsetClientTime:], packet.ClientTime)
	binary.LittleEndian.PutUint32(header[offsetProcUS:], packet.ServerProcUS)
	return append(buffer, packet.Payload...), nil
}

// Encode returns the wire form of the packet.
func (packet Packet) Encode() ([]byte, error) {
	return packet.AppendTo(make([]byte, 0, HeaderBytes+len(packet.Payload)))
}
