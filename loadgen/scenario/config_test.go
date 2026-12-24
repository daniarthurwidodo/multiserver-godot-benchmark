package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"mpbench/protocol"
)

const scenarioGlob = "../../scenarios/*.json"

func validConfig() Config {
	return Config{
		Scenario: "echo", Transport: TransportUDP, Lang: "go", Targets: []string{"127.0.0.1:9000"},
		Load: Load{
			StartClients: 10, StepClients: 10, MaxClients: 30, StepSeconds: 10, WarmupSeconds: 2,
			MsgPerSec: 20, PayloadBytes: 32,
		},
		Limits: Limits{RTTP99Us: 100_000, ErrorRate: 0.001},
	}
}

func writeConfig(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func marshalConfig(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestReadFileAcceptsEveryShippedScenario(t *testing.T) {
	paths, err := filepath.Glob(scenarioGlob)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no scenario files match %s", scenarioGlob)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if _, err := ReadFile(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReadFileAcceptsValidConfigAtLimits(t *testing.T) {
	config := validConfig()
	config.Load.WarmupSeconds = 0
	config.Load.PayloadBytes = protocol.MaxPayloadBytes
	config.Load.MaxClients = config.Load.StartClients
	config.Load.MsgPerSec = maxMsgPerSec
	config.Limits.ErrorRate = 1
	config.Lang = "csharp-2_x"
	config.Server = Server{Command: []string{"server"}, ReadyURL: "http://127.0.0.1:9001/healthz"}

	if _, err := ReadFile(writeConfig(t, marshalConfig(t, config))); err != nil {
		t.Fatal(err)
	}
}

func TestReadFileRejectsInvalidConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"unknown scenario", func(c *Config) { c.Scenario = "chess" }},
		{"bad transport", func(c *Config) { c.Transport = "tcp" }},
		{"no targets", func(c *Config) { c.Targets = nil }},
		{"no lang", func(c *Config) { c.Lang = "" }},
		{"lang with path characters", func(c *Config) { c.Lang = "../go" }},
		{"lang with upper case", func(c *Config) { c.Lang = "Go" }},
		{"empty target", func(c *Config) { c.Targets = []string{"127.0.0.1:9000", " "} }},
		{"command without ready url", func(c *Config) { c.Server = Server{Command: []string{"server"}} }},
		{"zero rtt limit", func(c *Config) { c.Limits.RTTP99Us = 0 }},
		{"zero error rate", func(c *Config) { c.Limits.ErrorRate = 0 }},
		{"error rate above one", func(c *Config) { c.Limits.ErrorRate = 1.5 }},
		{"too many messages per second", func(c *Config) { c.Load.MsgPerSec = maxMsgPerSec + 1 }},
		{"warm-up equals step length", func(c *Config) { c.Load.WarmupSeconds = c.Load.StepSeconds }},
		{"negative warm-up", func(c *Config) { c.Load.WarmupSeconds = -1 }},
		{"max clients below start clients", func(c *Config) { c.Load.MaxClients = c.Load.StartClients - 1 }},
		{"zero start clients", func(c *Config) { c.Load.StartClients = 0 }},
		{"zero step clients", func(c *Config) { c.Load.StepClients = 0 }},
		{"zero messages per second", func(c *Config) { c.Load.MsgPerSec = 0 }},
		{"negative payload", func(c *Config) { c.Load.PayloadBytes = -1 }},
		{"payload too large", func(c *Config) { c.Load.PayloadBytes = protocol.MaxPayloadBytes + 1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validConfig()
			tc.mutate(&config)

			if _, err := ReadFile(writeConfig(t, marshalConfig(t, config))); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestReadFileRejectsUnknownJSONField(t *testing.T) {
	var fields map[string]any
	if err := json.Unmarshal(marshalConfig(t, validConfig()), &fields); err != nil {
		t.Fatal(err)
	}
	fields["unexpected_field"] = 1

	if _, err := ReadFile(writeConfig(t, marshalConfig(t, fields))); err == nil {
		t.Fatal("want an error for an unknown field")
	}
}

func TestReadFileFailsForMissingFile(t *testing.T) {
	if _, err := ReadFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

func validRoomConfig() Config {
	config := validConfig()
	config.Scenario = "room"
	config.Transport = TransportWS
	config.Load.PayloadBytes = protocol.RoomSenderBytes
	return config
}

func TestValidateAcceptsRoomWithWebSocketAndSenderBytes(t *testing.T) {
	if err := validRoomConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsInvalidRoomConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"room over udp", func(c *Config) { c.Transport = TransportUDP }},
		{"payload below sender bytes", func(c *Config) { c.Load.PayloadBytes = protocol.RoomSenderBytes - 1 }},
		{"no payload", func(c *Config) { c.Load.PayloadBytes = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validRoomConfig()
			tc.mutate(&config)

			if err := config.Validate(); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestValidateKeepsEchoRulesForUDPAndEmptyPayload(t *testing.T) {
	config := validConfig()
	config.Load.PayloadBytes = 0

	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
}

func validFightingConfig() Config {
	config := validConfig()
	config.Scenario = "fighting"
	config.Load.StartClients, config.Load.StepClients, config.Load.MaxClients = 20, 20, 100
	config.Load.MsgPerSec = protocol.TickHz
	return config
}

func TestValidateAcceptsFightingOverBothTransports(t *testing.T) {
	for _, transport := range []string{TransportUDP, TransportWS} {
		config := validFightingConfig()
		config.Transport = transport
		config.Limits.ProcP99Us = 5000

		if err := config.Validate(); err != nil {
			t.Fatalf("%s: %v", transport, err)
		}
	}
}

func TestValidateRejectsInvalidFightingConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"odd start clients", func(c *Config) { c.Load.StartClients = 21 }},
		{"odd step clients", func(c *Config) { c.Load.StepClients = 3 }},
		{"odd max clients", func(c *Config) { c.Load.MaxClients = 101 }},
		{"wrong message rate", func(c *Config) { c.Load.MsgPerSec = 20 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validFightingConfig()
			tc.mutate(&config)

			if err := config.Validate(); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestValidateAllowsProcLimitOnlyForFighting(t *testing.T) {
	echo := validConfig()
	echo.Limits.ProcP99Us = 1000

	if err := echo.Validate(); err == nil {
		t.Fatal("proc_p99_us must be rejected outside the fighting scenario")
	}
}
