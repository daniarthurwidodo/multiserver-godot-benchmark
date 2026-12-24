// Package scenario reads the scenario files of scenarios/. See protocol/SPEC.md section 5.
package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"mpbench/protocol"
)

const (
	TransportUDP = "udp"
	TransportWS  = "ws"
	// maxMsgPerSec keeps the send timer of a bot usable: a bot sleeps between sends.
	maxMsgPerSec = 1000
)

// langPattern limits lang to characters that are safe in a folder name and a Docker name.
var langPattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

type Server struct {
	Command  []string `json:"command"`
	ReadyURL string   `json:"ready_url"`
}

type Load struct {
	StartClients  int `json:"start_clients"`
	StepClients   int `json:"step_clients"`
	MaxClients    int `json:"max_clients"`
	StepSeconds   int `json:"step_seconds"`
	WarmupSeconds int `json:"warmup_seconds"`
	MsgPerSec     int `json:"msg_per_sec"`
	PayloadBytes  int `json:"payload_bytes"`
}

// Limits are the limits of a step. In the fighting scenario the "rtt" is the client-to-client delay of
// relayed inputs: rtt_p99_us limits its p99. proc_p99_us (fighting only, 0 = no limit) limits the p99
// of the server relay time (server_proc_us of the relayed inputs).
type Limits struct {
	RTTP99Us  uint32  `json:"rtt_p99_us"`
	ErrorRate float64 `json:"error_rate"`
	ProcP99Us uint32  `json:"proc_p99_us,omitempty"`
}

type Config struct {
	Scenario  string   `json:"scenario"`
	Transport string   `json:"transport"`
	Lang      string   `json:"lang"`
	Targets   []string `json:"targets"`
	Server    Server   `json:"server"`
	Load      Load     `json:"load"`
	Limits    Limits   `json:"limits"`
}

func ReadFile(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var config Config
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return config, config.Validate()
}

func (config Config) Validate() error {
	if _, found := protocol.ParseScenario(config.Scenario); !found {
		return fmt.Errorf("unknown scenario %q", config.Scenario)
	}
	if config.Transport != TransportUDP && config.Transport != TransportWS {
		return fmt.Errorf("transport must be %q or %q", TransportUDP, TransportWS)
	}
	if !langPattern.MatchString(config.Lang) {
		return fmt.Errorf("lang %q must match %s", config.Lang, langPattern)
	}
	if err := validateTargets(config.Targets); err != nil {
		return err
	}
	if err := config.Server.validate(); err != nil {
		return err
	}
	if err := config.Limits.validate(); err != nil {
		return err
	}
	if err := config.Load.validate(); err != nil {
		return err
	}
	return config.validateScenarioRules()
}

// validateScenarioRules checks the rules that only some scenarios have.
func (config Config) validateScenarioRules() error {
	scenarioID, _ := protocol.ParseScenario(config.Scenario)
	if scenarioID != protocol.ScenarioFighting && config.Limits.ProcP99Us != 0 {
		return errors.New("limits: proc_p99_us is only for the fighting scenario")
	}
	switch scenarioID {
	case protocol.ScenarioRoom:
		return config.validateRoom()
	case protocol.ScenarioFighting:
		return config.validateFighting()
	}
	return nil
}

// validateFighting checks that the clients are whole matches and that the frame rate is the tick rate.
// The "clients" of a fighting scenario are players: a match has protocol.FightingPlayers of them.
func (config Config) validateFighting() error {
	load := config.Load
	counts := []struct {
		name  string
		value int
	}{{"start_clients", load.StartClients}, {"step_clients", load.StepClients}, {"max_clients", load.MaxClients}}
	for _, count := range counts {
		if count.value%protocol.FightingPlayers != 0 {
			return fmt.Errorf("scenario %q counts players: %s %d must be a multiple of %d", config.Scenario, count.name, count.value, protocol.FightingPlayers)
		}
	}
	if load.MsgPerSec != protocol.TickHz {
		return fmt.Errorf("scenario %q sends one input for each frame: msg_per_sec must be %d, got %d", config.Scenario, protocol.TickHz, load.MsgPerSec)
	}
	return nil
}

// validateRoom checks the rules that only the room scenario has: it uses WebSocket
// and every ping starts with the sender session.
func (config Config) validateRoom() error {
	if config.Transport != TransportWS {
		return fmt.Errorf("scenario %q needs transport %q", config.Scenario, TransportWS)
	}
	if config.Load.PayloadBytes < protocol.RoomSenderBytes {
		return fmt.Errorf("scenario %q needs payload_bytes >= %d", config.Scenario, protocol.RoomSenderBytes)
	}
	return nil
}

func validateTargets(targets []string) error {
	if len(targets) == 0 {
		return errors.New("targets are required")
	}
	for index, target := range targets {
		if strings.TrimSpace(target) == "" {
			return fmt.Errorf("targets[%d] is empty", index)
		}
	}
	return nil
}

func (server Server) validate() error {
	if len(server.Command) > 0 && server.ReadyURL == "" {
		return errors.New("server: ready_url is required when command is set")
	}
	return nil
}

func (limits Limits) validate() error {
	if limits.RTTP99Us == 0 {
		return errors.New("limits: rtt_p99_us must be above 0")
	}
	if limits.ErrorRate <= 0 || limits.ErrorRate > 1 {
		return errors.New("limits: error_rate must be above 0 and at most 1")
	}
	return nil
}

func (load Load) validate() error {
	if load.StartClients < 1 || load.StepClients < 1 || load.MaxClients < load.StartClients {
		return errors.New("load: need start_clients >= 1, step_clients >= 1, max_clients >= start_clients")
	}
	if load.StepSeconds < 1 || load.WarmupSeconds < 0 || load.WarmupSeconds >= load.StepSeconds {
		return errors.New("load: need step_seconds >= 1 and 0 <= warmup_seconds < step_seconds")
	}
	if load.MsgPerSec < 1 || load.MsgPerSec > maxMsgPerSec || load.PayloadBytes < 0 || load.PayloadBytes > protocol.MaxPayloadBytes {
		return fmt.Errorf("load: need 1 <= msg_per_sec <= %d and payload_bytes within the packet limit", maxMsgPerSec)
	}
	return nil
}
