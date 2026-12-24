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
	// FightingPlayers is the number of players in one fighting match.
	FightingPlayers = 2
	// TickHz is the frame rate of the fighting simulation on the clients.
	TickHz = 60
	// InputRedundancyMax is the highest number of frames in one input packet.
	InputRedundancyMax = 4
	// ChecksumIntervalFrames is the number of frames between two checksum events.
	ChecksumIntervalFrames = 60
	// RetransmitMs is the time before a reliable packet is sent again.
	RetransmitMs = 100
	// RetransmitAttempts is the number of resends before the session ends.
	RetransmitAttempts = 20
	// AckDelayMs is the time after which a receiver sends an ack event on its own.
	AckDelayMs = 20
	// Xorshift32Seed is the seed of the shared random number generator.
	Xorshift32Seed = 2463534242
)

// EventKind is the first payload byte of an event packet.
type EventKind uint8

const (
	EventMatchStart EventKind = 1
	EventChecksum   EventKind = 2
	EventDesync     EventKind = 3
	EventAck        EventKind = 4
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
