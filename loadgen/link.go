package loadgen

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/coder/websocket"

	"mpbench/loadgen/scenario"
	"mpbench/protocol"
)

const (
	dialTimeout  = 5 * time.Second
	writeTimeout = 5 * time.Second
	pathWS       = "/ws"
)

// link is one client connection to a server.
type link interface {
	send(data []byte) error
	receive() ([]byte, error)
	close()
}

func dial(ctx context.Context, transport, target string) (link, error) {
	if transport == scenario.TransportWS {
		return dialWS(ctx, target)
	}
	return dialUDP(target)
}

type udpLink struct {
	conn   *net.UDPConn
	buffer []byte
}

func dialUDP(target string) (link, error) {
	remote, err := net.ResolveUDPAddr("udp", target)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return nil, err
	}
	return &udpLink{conn: conn, buffer: make([]byte, protocol.MaxPacketBytes+1)}, nil
}

func (connection *udpLink) send(data []byte) error {
	_, err := connection.conn.Write(data)
	return err
}

func (connection *udpLink) receive() ([]byte, error) {
	size, err := connection.conn.Read(connection.buffer)
	return connection.buffer[:size], err
}

func (connection *udpLink) close() { connection.conn.Close() }

type wsLink struct {
	conn *websocket.Conn
	ctx  context.Context
}

func dialWS(ctx context.Context, target string) (link, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	conn, _, err := websocket.Dial(dialCtx, fmt.Sprintf("ws://%s%s", target, pathWS), nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(protocol.MaxPacketBytes + 1)
	return &wsLink{conn: conn, ctx: ctx}, nil
}

func (connection *wsLink) send(data []byte) error {
	ctx, cancel := context.WithTimeout(connection.ctx, writeTimeout)
	defer cancel()
	return connection.conn.Write(ctx, websocket.MessageBinary, data)
}

func (connection *wsLink) receive() ([]byte, error) {
	_, data, err := connection.conn.Read(connection.ctx)
	return data, err
}

func (connection *wsLink) close() { connection.conn.CloseNow() }
