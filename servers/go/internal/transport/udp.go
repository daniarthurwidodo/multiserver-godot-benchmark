package transport

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"mpbench/protocol"
)

const (
	socketBufferBytes = 4 << 20
	readRetryDelay    = 10 * time.Millisecond
)

type UDPServer struct {
	socket  *net.UDPConn
	handler Handler
}

type udpPeer struct {
	socket *net.UDPConn
	remote netip.AddrPort
}

func (peer *udpPeer) Remote() netip.AddrPort { return peer.remote }
func (peer *udpPeer) IsLossy() bool          { return true }
func (peer *udpPeer) Close() error           { return nil }

func (peer *udpPeer) Send(data []byte) error {
	_, err := peer.socket.WriteToUDPAddrPort(data, peer.remote)
	return err
}

func ListenUDP(address string, handler Handler) (*UDPServer, error) {
	udpAddress, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return nil, err
	}
	socket, err := net.ListenUDP("udp", udpAddress)
	if err != nil {
		return nil, err
	}
	if err := socket.SetReadBuffer(socketBufferBytes); err != nil {
		slog.Warn("set UDP read buffer failed", "error", err)
	}
	if err := socket.SetWriteBuffer(socketBufferBytes); err != nil {
		slog.Warn("set UDP write buffer failed", "error", err)
	}
	return &UDPServer{socket: socket, handler: handler}, nil
}

func (server *UDPServer) Addr() net.Addr { return server.socket.LocalAddr() }
func (server *UDPServer) Close() error   { return server.socket.Close() }

// Serve reads datagrams until the socket closes. One byte more than the maximum
// lets the decoder see an oversize packet.
func (server *UDPServer) Serve() {
	buffer := make([]byte, protocol.MaxPacketBytes+1)
	for {
		size, remote, err := server.socket.ReadFromUDPAddrPort(buffer)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			slog.Warn("UDP read failed", "error", err)
			time.Sleep(readRetryDelay)
			continue
		}
		receivedAt := Now()
		peer := &udpPeer{socket: server.socket, remote: remote}
		server.handler.OnPacket(peer, buffer[:size], receivedAt)
	}
}
