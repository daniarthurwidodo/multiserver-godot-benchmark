// Package transport moves bytes over UDP and WebSocket. It knows nothing about sessions.
package transport

import (
	"net/netip"
	"time"
)

var epoch = time.Now()

// Now returns monotonic nanoseconds. Use it to stamp the arrival of a packet.
func Now() int64 { return int64(time.Since(epoch)) }

// Conn is one remote peer. A UDP peer is an address. A WebSocket peer is a connection.
type Conn interface {
	Remote() netip.AddrPort
	// IsLossy is true when the peer can lose or repeat packets (UDP). TCP-based peers return false.
	IsLossy() bool
	Send(data []byte) error
	Close() error
}

// Handler receives what the transports read. It must not keep data after it returns.
type Handler interface {
	OnPacket(from Conn, data []byte, recvAt int64)
	OnInvalid(from Conn)
	OnClose(from Conn)
}
