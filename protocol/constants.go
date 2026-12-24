// Package protocol is the Go side of protocol/SPEC.md. Values must match constants.json.
package protocol

const (
	Version          = 1
	HeaderBytes      = 31
	MaxPacketBytes   = 1200
	MaxPayloadBytes  = MaxPacketBytes - HeaderBytes
	JoinPayloadBytes = 1
	// RoomSize is the number of players in one full room.
	RoomSize = 50
	// RoomSenderBytes is the length of the sender session at the start of a room message.
	RoomSenderBytes = 4
)

type MessageType uint8

const (
	TypeJoin     MessageType = 1
	TypeWelcome  MessageType = 2
	TypeInput    MessageType = 3
	TypeSnapshot MessageType = 4
	TypeEvent    MessageType = 5
	TypePing     MessageType = 6
	TypeResult   MessageType = 7
)

const (
	FlagReliable uint8 = 1
	FlagFragment uint8 = 2
	// Bit 1 (fragment) is reserved and rejected in v1.
	AllowedFlags = FlagReliable
)

type Scenario uint8

const (
	ScenarioEcho         Scenario = 1
	ScenarioRoom         Scenario = 2
	ScenarioFighting     Scenario = 3
	ScenarioRacing       Scenario = 4
	ScenarioBattleRoyale Scenario = 5
)

var typeNames = map[MessageType]string{
	TypeJoin: "join", TypeWelcome: "welcome", TypeInput: "input", TypeSnapshot: "snapshot",
	TypeEvent: "event", TypePing: "ping", TypeResult: "result",
}

var scenarioNames = map[string]Scenario{
	"echo": ScenarioEcho, "room": ScenarioRoom, "fighting": ScenarioFighting,
	"racing": ScenarioRacing, "battle_royale": ScenarioBattleRoyale,
}

func (t MessageType) String() string { return typeNames[t] }

// ParseScenario maps a scenario name from a config file to its ID.
func ParseScenario(name string) (Scenario, bool) {
	scenario, found := scenarioNames[name]
	return scenario, found
}
