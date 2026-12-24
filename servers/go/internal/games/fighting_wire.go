package games

import (
	"encoding/binary"

	"mpbench/protocol"
)

// Payload sizes of the fighting messages. See SPEC.md "Fighting flow".
const (
	u32Bytes         = 4
	kindBytes        = 1
	buttonsBytes     = 2
	inputHeaderBytes = u32Bytes + 1
	inputMinBytes    = inputHeaderBytes + buttonsBytes
	checksumBytes    = kindBytes + 2*u32Bytes
	resultBytes      = 1 + 2*u32Bytes
	resultSame       = 0
	resultDifferent  = 1
)

func isValidInput(payload []byte) bool {
	if len(payload) < inputMinBytes {
		return false
	}
	count := int(payload[u32Bytes])
	if count < 1 || count > protocol.InputRedundancyMax {
		return false
	}
	return len(payload) == inputHeaderBytes+buttonsBytes*count
}

func reliableEvent(payload []byte) protocol.Packet {
	return protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Payload: payload}
}

func matchStartPayload(slot int, seed uint32) []byte {
	payload := []byte{byte(protocol.EventMatchStart), byte(slot)}
	return binary.LittleEndian.AppendUint32(payload, seed)
}

func desyncPayload(frame uint32) []byte {
	payload := []byte{byte(protocol.EventDesync)}
	return binary.LittleEndian.AppendUint32(payload, frame)
}

func resultReplyPayload(status byte, first []byte) []byte {
	return append([]byte{status}, first...)
}

// checksumFields reads frame and hash from a checksum event payload of the right size.
func checksumFields(payload []byte) (frame, hash uint32) {
	return binary.LittleEndian.Uint32(payload[kindBytes:]), binary.LittleEndian.Uint32(payload[kindBytes+u32Bytes:])
}
