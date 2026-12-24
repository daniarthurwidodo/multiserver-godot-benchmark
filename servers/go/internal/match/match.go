// Package match runs the games of one match on one goroutine.
package match

import (
	"sync"

	"mpbench/protocol"
)

const inboxSize = 256

// Game is the rule set of one match. Only the match goroutine calls it.
type Game interface {
	OnPacket(player uint32, packet protocol.Packet, recvAt int64)
}

// PlayerOutput sends a packet to one player. recvAt is the arrival time of the
// packet that caused the reply, or 0 if there is none.
type PlayerOutput interface {
	Send(player uint32, packet protocol.Packet, recvAt int64)
}

type inboxItem struct {
	player uint32
	packet protocol.Packet
	recvAt int64
}

type Match struct {
	game     Game
	inbox    chan inboxItem
	done     chan struct{}
	stopOnce sync.Once
}

// Start creates the match and starts its goroutine.
func Start(game Game) *Match {
	match := &Match{game: game, inbox: make(chan inboxItem, inboxSize), done: make(chan struct{})}
	go match.loop()
	return match
}

func (match *Match) loop() {
	for {
		select {
		case item := <-match.inbox:
			match.game.OnPacket(item.player, item.packet, item.recvAt)
		case <-match.done:
			return
		}
	}
}

// Deliver queues a packet without blocking. It returns false when the inbox is full.
func (match *Match) Deliver(player uint32, packet protocol.Packet, recvAt int64) bool {
	select {
	case match.inbox <- inboxItem{player: player, packet: packet, recvAt: recvAt}:
		return true
	default:
		return false
	}
}

func (match *Match) Stop() { match.stopOnce.Do(func() { close(match.done) }) }
