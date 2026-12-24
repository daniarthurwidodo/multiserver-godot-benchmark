package transport

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/coder/websocket"

	"mpbench/protocol"
)

const (
	pathWebSocket = "/ws"
	pathHealth    = "/healthz"
	writeTimeout  = 5 * time.Second

	readHeaderTimeout = 10 * time.Second
	idleReadTimeout   = 30 * time.Second
)

type WSServer struct {
	httpServer *http.Server
	listener   net.Listener
	handler    Handler
}

type wsPeer struct {
	conn   *websocket.Conn
	remote netip.AddrPort
}

func (peer *wsPeer) Remote() netip.AddrPort { return peer.remote }
func (peer *wsPeer) IsLossy() bool          { return false }

func (peer *wsPeer) Send(data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	return peer.conn.Write(ctx, websocket.MessageBinary, data)
}

// Close does not wait for the close handshake, so a slow peer cannot block the caller.
func (peer *wsPeer) Close() error {
	return peer.conn.CloseNow()
}

func ListenWS(address string, handler Handler) (*WSServer, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	server := &WSServer{listener: listener, handler: handler}
	mux := http.NewServeMux()
	mux.HandleFunc(pathWebSocket, server.accept)
	mux.HandleFunc(pathHealth, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	})
	server.httpServer = &http.Server{Handler: mux, ReadHeaderTimeout: readHeaderTimeout}
	return server, nil
}

func (server *WSServer) Addr() net.Addr { return server.listener.Addr() }
func (server *WSServer) Close() error   { return server.httpServer.Close() }

func (server *WSServer) Serve() {
	err := server.httpServer.Serve(server.listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("WebSocket server stopped", "error", err)
	}
}

func (server *WSServer) accept(writer http.ResponseWriter, request *http.Request) {
	conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{
		OriginPatterns:  []string{"*"},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	remote, err := netip.ParseAddrPort(request.RemoteAddr)
	if err != nil {
		slog.Warn("WebSocket remote address is invalid", "remote", request.RemoteAddr, "error", err)
		if closeErr := conn.Close(websocket.StatusPolicyViolation, "invalid remote address"); closeErr != nil {
			slog.Warn("close WebSocket failed", "error", closeErr)
		}
		return
	}
	conn.SetReadLimit(protocol.MaxPacketBytes + 1)
	peer := &wsPeer{conn: conn, remote: remote}
	defer server.handler.OnClose(peer)
	defer conn.CloseNow()
	server.readLoop(request.Context(), peer)
}

func (server *WSServer) readLoop(ctx context.Context, peer *wsPeer) {
	for {
		messageType, data, err := readWithTimeout(ctx, peer.conn)
		if err != nil {
			return
		}
		receivedAt := Now()
		if messageType != websocket.MessageBinary {
			server.handler.OnInvalid(peer)
			continue
		}
		server.handler.OnPacket(peer, data, receivedAt)
	}
}

func readWithTimeout(ctx context.Context, conn *websocket.Conn) (websocket.MessageType, []byte, error) {
	readCtx, cancel := context.WithTimeout(ctx, idleReadTimeout)
	defer cancel()
	return conn.Read(readCtx)
}
