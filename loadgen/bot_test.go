package loadgen

import (
	"context"
	"net"
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	testBotInterval = 10 * time.Millisecond
	testBotTimeout  = 10 * time.Second
	testBotIndex    = 0
)

// closedUDPAddress returns a local UDP address with no listener.
func closedUDPAddress(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := conn.LocalAddr().String()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

func newTestBot(target string, collector *metrics.Collector) *bot {
	settings := botConfig{transport: "udp", target: target, interval: testBotInterval, scenarioID: protocol.ScenarioEcho}
	return newBot(settings, collector, testBotIndex)
}

func TestBotCountsOneDisconnectWhenLinkDiesDuringHandshake(t *testing.T) {
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceLoadgen})
	target := closedUDPAddress(t)
	botDone := make(chan struct{})

	go func() {
		newTestBot(target, collector).run(context.Background())
		close(botDone)
	}()

	select {
	case <-botDone:
	case <-time.After(testBotTimeout):
		t.Fatal("bot did not end after the link died")
	}
	if line := collector.Flush(); line.Disconnects != 1 {
		t.Fatalf("disconnects %d, want 1", line.Disconnects)
	}
}

func TestBotCountsNoDisconnectWhenRunEnds(t *testing.T) {
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceLoadgen})
	ctx, cancel := context.WithCancel(context.Background())
	botDone := make(chan struct{})

	go func() {
		newTestBot(server.LocalAddr().String(), collector).run(ctx)
		close(botDone)
	}()
	time.Sleep(testBotInterval)
	cancel()

	select {
	case <-botDone:
	case <-time.After(testBotTimeout):
		t.Fatal("bot did not stop when the run ended")
	}
	if line := collector.Flush(); line.Disconnects != 0 {
		t.Fatalf("disconnects %d, want 0", line.Disconnects)
	}
}
