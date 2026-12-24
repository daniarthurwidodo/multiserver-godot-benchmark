package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"mpbench/protocol"
	"mpbench/protocol/applog"
	"mpbench/protocol/metrics"
)

const (
	envServerBinary   = "E2E_SERVER_BIN"
	envImage          = "E2E_IMAGE"
	envEngine         = "E2E_CONTAINER_ENGINE"
	defaultEngine     = "docker"
	defaultImage      = "mpbench-go-server"
	readyTimeout      = 20 * time.Second
	stopTimeout       = 15 * time.Second
	readTimeout       = 2 * time.Second
	silenceTimeout    = 300 * time.Millisecond
	metricsWait       = 6 * time.Second
	metricsPollPeriod = 200 * time.Millisecond
	containerUDPPort  = "9000"
	containerWSPort   = "9001"
	serverLogLines    = 40
	healthTimeout     = 2 * time.Second
	scenarioEcho      = "echo"
	scenarioRoom      = "room"
)

type server struct {
	udpAddress  string
	wsURL       string
	metricsPath string
}

// startServer runs a fresh echo server for one test group.
func startServer(t *testing.T) *server {
	t.Helper()
	return startServerFor(t, scenarioEcho)
}

// startServerFor runs a fresh server with the named scenario for one test group.
// It uses the Docker image, or the binary named in E2E_SERVER_BIN.
func startServerFor(t *testing.T, scenario string) *server {
	t.Helper()
	udpPort, wsPort := freePort(t, "udp"), freePort(t, "tcp")
	metricsDir := t.TempDir()
	name := fmt.Sprintf("mpbench-e2e-%d-%d", os.Getpid(), time.Now().UnixNano())
	command := serverCommand(launch{name: name, scenario: scenario, metricsDir: metricsDir, udpPort: udpPort, wsPort: wsPort})
	logPath := filepath.Join(t.TempDir(), "server.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	t.Cleanup(func() {
		logFile.Close()
		if t.Failed() {
			t.Logf("last %d lines of the server log:\n%s", serverLogLines, applog.Tail(logPath, serverLogLines))
		}
	})
	t.Cleanup(func() { stopServer(command, name) })
	running := &server{
		udpAddress:  net.JoinHostPort("127.0.0.1", udpPort),
		wsURL:       "ws://" + net.JoinHostPort("127.0.0.1", wsPort) + "/ws",
		metricsPath: filepath.Join(metricsDir, "server.jsonl"),
	}
	waitReady(t, net.JoinHostPort("127.0.0.1", wsPort))
	return running
}

type launch struct {
	name       string
	scenario   string
	metricsDir string
	udpPort    string
	wsPort     string
}

func serverCommand(spec launch) *exec.Cmd {
	if binary := os.Getenv(envServerBinary); binary != "" {
		return exec.Command(binary, "-scenario", spec.scenario,
			"-udp", "127.0.0.1:"+spec.udpPort, "-ws", "127.0.0.1:"+spec.wsPort,
			"-metrics", filepath.Join(spec.metricsDir, "server.jsonl"))
	}
	image := os.Getenv(envImage)
	if image == "" {
		image = defaultImage
	}
	return exec.Command(containerEngine(), "run", "--rm", "--name", spec.name, "--cpus", "1", "--memory", "8g",
		"-p", spec.udpPort+":"+containerUDPPort+"/udp", "-p", spec.wsPort+":"+containerWSPort,
		"-v", spec.metricsDir+":/metrics", image, "-scenario", spec.scenario,
		"-udp", ":"+containerUDPPort, "-ws", ":"+containerWSPort, "-metrics", "/metrics/server.jsonl")
}

// containerEngine is docker, or the program in E2E_CONTAINER_ENGINE (for example podman).
func containerEngine() string {
	if engine := os.Getenv(envEngine); engine != "" {
		return engine
	}
	return defaultEngine
}

func stopServer(command *exec.Cmd, name string) {
	command.Process.Signal(syscall.SIGTERM)
	finished := make(chan struct{})
	go func() { command.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(stopTimeout):
		command.Process.Kill()
		if err := exec.Command(containerEngine(), "rm", "-f", name).Run(); err != nil {
			slog.Warn("could not remove the test container", "container", name, "error", err)
		}
	}
}

func freePort(t *testing.T, network string) string {
	t.Helper()
	var address string
	if network == "udp" {
		socket, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address = socket.LocalAddr().String()
		socket.Close()
	} else {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address = listener.Addr().String()
		listener.Close()
	}
	_, port, _ := net.SplitHostPort(address)
	return port
}

var healthClient = &http.Client{Timeout: healthTimeout}

func waitReady(t *testing.T, tcpAddress string) {
	t.Helper()
	deadline := time.Now().Add(readyTimeout)
	for time.Now().Before(deadline) {
		response, err := healthClient.Get("http://" + tcpAddress + "/healthz")
		if err == nil {
			response.Body.Close()
			return
		}
		time.Sleep(metricsPollPeriod)
	}
	t.Fatalf("server not ready after %s", readyTimeout)
}

// readMetrics returns every line that the server wrote so far.
func readMetrics(t *testing.T, path string) []metrics.Line {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []metrics.Line
	for _, text := range splitLines(raw) {
		var line metrics.Line
		if err := json.Unmarshal(text, &line); err != nil {
			t.Fatalf("bad metrics line %q: %v", text, err)
		}
		lines = append(lines, line)
	}
	return lines
}

func splitLines(raw []byte) [][]byte {
	var lines [][]byte
	start := 0
	for index, char := range raw {
		if char == '\n' {
			lines = append(lines, raw[start:index])
			start = index + 1
		}
	}
	return lines
}

// waitMetrics polls until check accepts the metrics lines.
func waitMetrics(t *testing.T, path string, check func([]metrics.Line) bool) []metrics.Line {
	t.Helper()
	deadline := time.Now().Add(metricsWait)
	for {
		lines := readMetrics(t, path)
		if check(lines) || time.Now().After(deadline) {
			return lines
		}
		time.Sleep(metricsPollPeriod)
	}
}

// peer is a test client on one transport.
type peer interface {
	send(t *testing.T, data []byte)
	receive(timeout time.Duration) ([]byte, error)
	close()
}

type udpPeer struct{ conn *net.UDPConn }

func dialUDP(t *testing.T, address string) peer {
	t.Helper()
	remote, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		t.Fatal(err)
	}
	return &udpPeer{conn: conn}
}

func (p *udpPeer) send(t *testing.T, data []byte) {
	t.Helper()
	if _, err := p.conn.Write(data); err != nil {
		t.Fatal(err)
	}
}

func (p *udpPeer) receive(timeout time.Duration) ([]byte, error) {
	buffer := make([]byte, protocol.MaxPacketBytes+1)
	p.conn.SetReadDeadline(time.Now().Add(timeout))
	size, err := p.conn.Read(buffer)
	return buffer[:size], err
}

func (p *udpPeer) close() { p.conn.Close() }

type wsPeer struct{ conn *websocket.Conn }

func dialWS(t *testing.T, url string) peer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &wsPeer{conn: conn}
}

func (p *wsPeer) send(t *testing.T, data []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	if err := p.conn.Write(ctx, websocket.MessageBinary, data); err != nil {
		t.Fatal(err)
	}
}

func (p *wsPeer) receive(timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, data, err := p.conn.Read(ctx)
	return data, err
}

func (p *wsPeer) close() { p.conn.CloseNow() }

type transportCase struct {
	name string
	dial func(t *testing.T, running *server) peer
}

var transportCases = []transportCase{
	{"udp", func(t *testing.T, running *server) peer { return dialUDP(t, running.udpAddress) }},
	{"ws", func(t *testing.T, running *server) peer { return dialWS(t, running.wsURL) }},
}
