package loadgen

import (
	"bytes"
	"context"
	"encoding/binary"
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

const (
	testOwnSession   = 7
	testOtherSession = 9
	testPayloadBytes = 16
	testRTTAgeUs     = 5000
)

func newRoomTestBot(collector *metrics.Collector) *bot {
	settings := botConfig{interval: testBotInterval, payloadBytes: testPayloadBytes, scenarioID: protocol.ScenarioRoom}
	client := newBot(settings, collector, testBotIndex)
	client.session.Store(testOwnSession)
	return client
}

func encodeTestPing(t *testing.T, payload []byte, clientTime uint64) []byte {
	t.Helper()
	wire, err := protocol.Packet{
		Version: protocol.Version, Type: protocol.TypePing, Session: testOwnSession, ClientTime: clientTime, Payload: payload,
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestBuildPayloadStartsWithSessionInRoom(t *testing.T) {
	config := botConfig{payloadBytes: testPayloadBytes, scenarioID: protocol.ScenarioRoom}

	payload := buildPayload(testBotIndex, testOwnSession, config)

	if len(payload) != testPayloadBytes || binary.LittleEndian.Uint32(payload) != testOwnSession {
		t.Fatalf("payload %v must be %d bytes and start with session %d", payload, testPayloadBytes, testOwnSession)
	}
}

func TestBuildPayloadIsFillerInEcho(t *testing.T) {
	config := botConfig{payloadBytes: testPayloadBytes, scenarioID: protocol.ScenarioEcho}

	payload := buildPayload(testBotIndex, testOwnSession, config)

	if !bytes.Equal(payload, make([]byte, testPayloadBytes)) {
		t.Fatalf("echo payload %v must be filler only", payload)
	}
}

func TestRoomBotCountsOwnCopyAsReplyAndOthersAsFanout(t *testing.T) {
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceLoadgen})
	client := newRoomTestBot(collector)
	own := buildPayload(testBotIndex, testOwnSession, client.config)
	other := buildPayload(testBotIndex, testOtherSession, client.config)
	sentAt := uint64(nowMicros() - testRTTAgeUs)

	client.handle(encodeTestPing(t, own, sentAt))
	client.handle(encodeTestPing(t, other, sentAt))
	client.handle(encodeTestPing(t, other, sentAt))

	line := collector.Flush()
	if line.PacketsIn != 1 || line.FanoutIn != 2 {
		t.Fatalf("packets_in %d fanout_in %d, want 1 and 2", line.PacketsIn, line.FanoutIn)
	}
	if line.RTTUs == nil || line.RTTUs.Total() != 1 {
		t.Fatalf("want exactly one RTT sample, got %+v", line.RTTUs)
	}
}

func TestEchoBotNeverCountsFanout(t *testing.T) {
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceLoadgen})
	client := newTestBot("unused", collector)
	client.session.Store(testOwnSession)

	client.handle(encodeTestPing(t, buildPayload(testBotIndex, testOtherSession, botConfig{payloadBytes: testPayloadBytes}), 0))

	if line := collector.Flush(); line.PacketsIn != 1 || line.FanoutIn != 0 {
		t.Fatalf("packets_in %d fanout_in %d, want 1 and 0", line.PacketsIn, line.FanoutIn)
	}
}
