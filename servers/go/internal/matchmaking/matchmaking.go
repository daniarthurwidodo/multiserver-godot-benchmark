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

// room is one match and the count of its players. A leaving player does not free a place.
type room struct {
	match   *match.Match
	joined  int
	present int
}

// Matchmaker puts players in the open match in order of arrival. The open match closes when it
// holds playersPerMatch players. The next player opens a new match.
type Matchmaker struct {
	mutex           sync.RWMutex
	rooms           map[uint32]*room
	open            *room
	playersPerMatch int
	factory         GameFactory
	collector       *metrics.Collector
	dropped         applog.Limiter
}

func New(factory GameFactory, playersPerMatch int, collector *metrics.Collector) *Matchmaker {
	return &Matchmaker{
		rooms:           make(map[uint32]*room),
		playersPerMatch: playersPerMatch,
		factory:         factory,
		collector:       collector,
	}
}

// OnJoin queues the join event while it holds the mutex. This keeps the join order of a match
// equal to the order of the places.
func (matchmaker *Matchmaker) OnJoin(player uint32) {
	matchmaker.mutex.Lock()
	defer matchmaker.mutex.Unlock()
	if matchmaker.open == nil {
		matchmaker.open = &room{match: match.Start(matchmaker.factory())}
	}
	target := matchmaker.open
	target.joined++
	target.present++
	matchmaker.rooms[player] = target
	if target.joined >= matchmaker.playersPerMatch {
		matchmaker.open = nil
	}
	target.match.Join(player)
}

func (matchmaker *Matchmaker) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	matchmaker.mutex.RLock()
	found := matchmaker.rooms[player]
	matchmaker.mutex.RUnlock()
	if found == nil {
		matchmaker.drop("player has no match", player)
		return
	}
	if !found.match.Deliver(player, packet, recvAt) {
		matchmaker.drop("match inbox full", player)
	}
}

func (matchmaker *Matchmaker) drop(reason string, player uint32) {
	matchmaker.collector.AddError()
	matchmaker.dropped.Warn("packet dropped", "reason", reason, "session", player)
}

func (matchmaker *Matchmaker) OnLeave(player uint32) {
	found, isEmpty := matchmaker.remove(player)
	if found == nil {
		return
	}
	found.match.Leave(player)
	if isEmpty {
		found.match.Stop()
	}
}

func (matchmaker *Matchmaker) remove(player uint32) (found *room, isEmpty bool) {
	matchmaker.mutex.Lock()
	defer matchmaker.mutex.Unlock()
	found = matchmaker.rooms[player]
	if found == nil {
		return nil, false
	}
	delete(matchmaker.rooms, player)
	found.present--
	isEmpty = found.present == 0
	if isEmpty && matchmaker.open == found {
		matchmaker.open = nil
	}
	return found, isEmpty
}
