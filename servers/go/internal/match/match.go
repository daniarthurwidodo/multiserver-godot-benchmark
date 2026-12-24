// Package match runs the games of one match on one goroutine.
package match

import (
	"sync"

	"mpbench/protocol"
)

const inboxSize = 256

// Game is the rule set of one match. Only the match goroutine calls it.
type Game interface {
	OnJoin(player uint32)
	OnLeave(player uint32)
	OnPacket(player uint32, packet protocol.Packet, recvAt int64)
}

// PlayerOutput sends a packet to one player. recvAt is the arrival time of the
// packet that caused the reply, or 0 if there is none.
type PlayerOutput interface {
	Send(player uint32, packet protocol.Packet, recvAt int64)
	// Reject drops a packet of the player for the reason and counts one error.
	Reject(player uint32, reason string)
}

type eventKind uint8

const (
	eventPacket eventKind = iota
	eventJoin
	eventLeave
)

type inboxItem struct {
	kind   eventKind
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
			match.dispatch(item)
		case <-match.done:
			return
		}
	}
}

func (match *Match) dispatch(item inboxItem) {
	switch item.kind {
	case eventJoin:
		match.game.OnJoin(item.player)
	case eventLeave:
		match.game.OnLeave(item.player)
	default:
		match.game.OnPacket(item.player, item.packet, item.recvAt)
	}
}

// Deliver queues a packet without blocking. It returns false when the inbox is full.
func (match *Match) Deliver(player uint32, packet protocol.Packet, recvAt int64) bool {
	select {
	case match.inbox <- inboxItem{kind: eventPacket, player: player, packet: packet, recvAt: recvAt}:
		return true
	default:
		return false
	}
}

// Join queues a join event and waits for room in the inbox. A join must never be lost.
func (match *Match) Join(player uint32) { match.post(inboxItem{kind: eventJoin, player: player}) }

// Leave queues a leave event and waits for room in the inbox.
func (match *Match) Leave(player uint32) { match.post(inboxItem{kind: eventLeave, player: player}) }

func (match *Match) post(item inboxItem) {
	select {
	case match.inbox <- item:
	case <-match.done:
	}
}

// IsStopped reports whether Stop was called.
func (match *Match) IsStopped() bool {
	select {
	case <-match.done:
		return true
	default:
		return false
	}
}

func (match *Match) Stop() { match.stopOnce.Do(func() { close(match.done) }) }
