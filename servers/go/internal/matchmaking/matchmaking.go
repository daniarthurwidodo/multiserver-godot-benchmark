// Package matchmaking puts players in matches.
package matchmaking

import (
	"sync"

	"mpbench/protocol"
	"mpbench/protocol/applog"
	"mpbench/protocol/metrics"
	"mpbench/servers/go/internal/match"
)

// GameFactory makes the rules for one new match.
type GameFactory func() match.Game

// Matchmaker gives each player a match of one player, which is what echo needs.
// Grouping of players in bigger matches comes with the room and fighting scenarios.
type Matchmaker struct {
	mutex     sync.RWMutex
	matches   map[uint32]*match.Match
	factory   GameFactory
	collector *metrics.Collector
	dropped   applog.Limiter
}

func New(factory GameFactory, collector *metrics.Collector) *Matchmaker {
	return &Matchmaker{matches: make(map[uint32]*match.Match), factory: factory, collector: collector}
}

func (matchmaker *Matchmaker) OnJoin(player uint32) {
	started := match.Start(matchmaker.factory())
	matchmaker.mutex.Lock()
	matchmaker.matches[player] = started
	matchmaker.mutex.Unlock()
}

func (matchmaker *Matchmaker) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	matchmaker.mutex.RLock()
	found := matchmaker.matches[player]
	matchmaker.mutex.RUnlock()
	if found == nil {
		matchmaker.drop("player has no match", player)
		return
	}
	if !found.Deliver(player, packet, recvAt) {
		matchmaker.drop("match inbox full", player)
	}
}

func (matchmaker *Matchmaker) drop(reason string, player uint32) {
	matchmaker.collector.AddError()
	matchmaker.dropped.Warn("packet dropped", "reason", reason, "session", player)
}

func (matchmaker *Matchmaker) OnLeave(player uint32) {
	matchmaker.mutex.Lock()
	found := matchmaker.matches[player]
	delete(matchmaker.matches, player)
	matchmaker.mutex.Unlock()
	if found != nil {
		found.Stop()
	}
}
