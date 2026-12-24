package matchmaking

import (
	"sync"
	"testing"
	"time"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
	"mpbench/servers/go/internal/match"
)

const (
	testRoomSize     = 50
	waitLimit        = 2 * time.Second
	pollInterval     = time.Millisecond
	firstPlayer      = 1
	secondPlayer     = 2
	unknownPlayer    = 999
	extraPlayerCount = 1
)

type recordingGame struct {
	mutex  sync.Mutex
	joined []uint32
	left   []uint32
}

func (game *recordingGame) OnJoin(player uint32) {
	game.mutex.Lock()
	defer game.mutex.Unlock()
	game.joined = append(game.joined, player)
}

func (game *recordingGame) OnLeave(player uint32) {
	game.mutex.Lock()
	defer game.mutex.Unlock()
	game.left = append(game.left, player)
}

func (game *recordingGame) OnPacket(uint32, protocol.Packet, int64) {}

func (game *recordingGame) counts() (joined, left int) {
	game.mutex.Lock()
	defer game.mutex.Unlock()
	return len(game.joined), len(game.left)
}

func newTestMatchmaker(playersPerMatch int) (*Matchmaker, *[]*recordingGame) {
	var games []*recordingGame
	factory := func() match.Game {
		game := &recordingGame{}
		games = append(games, game)
		return game
	}
	collector := metrics.NewCollector(metrics.Labels{Source: metrics.SourceServer})
	return New(factory, playersPerMatch, collector), &games
}

func waitUntil(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout while waiting for %s", description)
		}
		time.Sleep(pollInterval)
	}
}

func joinPlayers(matchmaker *Matchmaker, count int) {
	for player := uint32(1); player <= uint32(count); player++ {
		matchmaker.OnJoin(player)
	}
}

func TestRoomClosesAtRoomSizeAndNextPlayerOpensNewRoom(t *testing.T) {
	matchmaker, games := newTestMatchmaker(testRoomSize)
	joinPlayers(matchmaker, testRoomSize+extraPlayerCount)

	if len(*games) != 2 {
		t.Fatalf("matches = %d, want 2", len(*games))
	}
	waitUntil(t, "joins in both matches", func() bool {
		first, _ := (*games)[0].counts()
		second, _ := (*games)[1].counts()
		return first == testRoomSize && second == extraPlayerCount
	})
}

func TestPlayersJoinTheirRoomInOrderOfArrival(t *testing.T) {
	matchmaker, games := newTestMatchmaker(testRoomSize)
	joinPlayers(matchmaker, testRoomSize)

	waitUntil(t, "all joins", func() bool { joined, _ := (*games)[0].counts(); return joined == testRoomSize })
	for index, player := range (*games)[0].joined {
		if player != uint32(index+1) {
			t.Fatalf("join %d = player %d, want %d", index, player, index+1)
		}
	}
}

func TestLeavingPlayerDoesNotFreeItsPlace(t *testing.T) {
	matchmaker, games := newTestMatchmaker(testRoomSize)
	joinPlayers(matchmaker, testRoomSize)
	matchmaker.OnLeave(firstPlayer)
	matchmaker.OnJoin(testRoomSize + 1)

	if len(*games) != 2 {
		t.Fatalf("matches = %d, want 2", len(*games))
	}
	waitUntil(t, "leave event", func() bool { _, left := (*games)[0].counts(); return left == 1 })
}

func TestEmptyRoomIsRemoved(t *testing.T) {
	matchmaker, _ := newTestMatchmaker(testRoomSize)
	joinPlayers(matchmaker, 2)
	first := matchmaker.rooms[firstPlayer].match
	matchmaker.OnLeave(firstPlayer)
	matchmaker.OnLeave(secondPlayer)

	if len(matchmaker.rooms) != 0 {
		t.Errorf("tracked players = %d, want 0", len(matchmaker.rooms))
	}
	waitUntil(t, "match stop", func() bool { return first.IsStopped() })
}

func TestEmptyOpenRoomIsNotReused(t *testing.T) {
	matchmaker, games := newTestMatchmaker(testRoomSize)
	matchmaker.OnJoin(firstPlayer)
	matchmaker.OnLeave(firstPlayer)
	matchmaker.OnJoin(secondPlayer)

	if len(*games) != 2 {
		t.Fatalf("matches = %d, want 2", len(*games))
	}
}

func TestEchoGroupingGivesEachPlayerItsOwnMatch(t *testing.T) {
	matchmaker, games := newTestMatchmaker(1)
	joinPlayers(matchmaker, 3)

	if len(*games) != 3 {
		t.Fatalf("matches = %d, want 3", len(*games))
	}
}

func TestLeaveOfUnknownPlayerIsIgnored(t *testing.T) {
	matchmaker, _ := newTestMatchmaker(testRoomSize)
	matchmaker.OnLeave(unknownPlayer)
}
