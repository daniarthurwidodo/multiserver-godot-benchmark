package loadgen

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"mpbench/loadgen/scenario"
	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

const (
	testMatchFrames   = 120
	testFakeProcUs    = 5
	testFirstSeed     = 0xDEADBEEF
	testPairCount     = 3
	testPairTimeout   = 20 * time.Second
	testChecksumSeed  = 1
	testWorkPerFrame  = 3 * time.Millisecond
	testLateFrame     = 10
	testLateWork      = 40 * time.Millisecond
	testFramesChecked = 130
)

func TestChecksumHashMatchesIndependentFNV1aVectors(t *testing.T) {
	// The expected values come from a second implementation of FNV-1a 32 (python3) over struct.pack("<II", seed, frame).
	cases := []struct {
		seed, frame, want uint32
	}{
		{0, 0, 0x9be17165},
		{testFirstSeed, 599, 0xa5e663f2},
		{testChecksumSeed, 59, 0xb8b29b2f},
	}
	for _, tc := range cases {
		if got := checksumHash(tc.seed, tc.frame); got != tc.want {
			t.Errorf("checksumHash(%d, %d) = %#x, want %#x", tc.seed, tc.frame, got, tc.want)
		}
	}
}

func TestInputPayloadRepeatsUpToFourFrames(t *testing.T) {
	cases := []struct {
		frame     uint32
		wantCount int
	}{{0, 1}, {1, 2}, {3, 4}, {4, 4}, {599, 4}}
	for _, tc := range cases {
		payload := inputPayload(tc.frame)
		wantLength := 5 + 2*tc.wantCount
		if len(payload) != wantLength || int(payload[4]) != tc.wantCount || binary.LittleEndian.Uint32(payload) != tc.frame {
			t.Errorf("frame %d: payload %v, want count %d and %d bytes", tc.frame, payload, tc.wantCount, wantLength)
		}
	}
}

func TestChecksumFramesAreTheLastFrameOfEachInterval(t *testing.T) {
	for frame, want := range map[uint32]bool{0: false, 58: false, 59: true, 60: false, 119: true, 599: true} {
		if got := isChecksumFrame(frame); got != want {
			t.Errorf("isChecksumFrame(%d) = %v, want %v", frame, got, want)
		}
	}
}

func TestRunFramesIsDueFromStartTimeAndDoesNotDrift(t *testing.T) {
	timer := newFakeClock()
	start := timer.now()
	sentAt := make([]time.Time, testFramesChecked)

	err := runFrames(context.Background(), timer, testFramesChecked, func(frame uint32) error {
		sentAt[frame] = timer.now()
		work := testWorkPerFrame
		if frame == testLateFrame {
			work = testLateWork
		}
		timer.advance(work)
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
	for frame, got := range sentAt {
		due := start.Add(time.Second * time.Duration(frame) / protocol.TickHz)
		isCatchingUp := frame > testLateFrame && frame < testLateFrame+4
		if !isCatchingUp && got != due {
			t.Fatalf("frame %d sent at %v, want %v", frame, got.Sub(start), due.Sub(start))
		}
	}
	if sentAt[protocol.TickHz] != start.Add(time.Second) {
		t.Fatalf("frame %d must be sent at exactly 1 s, got %v", protocol.TickHz, sentAt[protocol.TickHz].Sub(start))
	}
}

func TestRunFramesStopsWhenSendFails(t *testing.T) {
	boom := errors.New("boom")
	calls := 0

	err := runFrames(context.Background(), newFakeClock(), testMatchFrames, func(uint32) error {
		calls++
		return boom
	})

	if !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("err %v after %d calls, want boom after 1", err, calls)
	}
}

// memoryLink is a link to the fake server. send gives the packet to the server, receive waits for a server packet.
type memoryLink struct {
	toBot  chan []byte
	toSrv  func(data []byte)
	closed chan struct{}
	once   sync.Once
}

func (connection *memoryLink) send(data []byte) error {
	connection.toSrv(append([]byte(nil), data...))
	return nil
}

func (connection *memoryLink) receive() ([]byte, error) {
	select {
	case data := <-connection.toBot:
		return data, nil
	case <-connection.closed:
		return nil, io.EOF
	}
}

func (connection *memoryLink) close() { connection.once.Do(func() { close(connection.closed) }) }

// fakeServer plays the fighting server in memory: it pairs players in join order, relays inputs and answers results.
type fakeServer struct {
	mutex       sync.Mutex
	nextSession uint32
	matches     [][]*fakePlayer
	players     []*fakePlayer
	desyncOnSum bool
	dropWelcome bool
	resultState uint8
}

type fakePlayer struct {
	owner   string
	session uint32
	link    *memoryLink
	match   int
	hasDone bool
}

// dialAs returns a dial function whose links belong to the named pair.
func (server *fakeServer) dialAs(owner string) dialFunc {
	return func(context.Context, string, string) (link, error) {
		player := &fakePlayer{owner: owner, match: -1}
		player.link = &memoryLink{
			toBot: make(chan []byte, testMatchFrames*protocol.FightingPlayers*2), closed: make(chan struct{}),
			toSrv: func(data []byte) { server.handle(player, data) },
		}
		return player.link, nil
	}
}

func (server *fakeServer) reply(player *fakePlayer, packet protocol.Packet) {
	packet.Version, packet.Session = protocol.Version, player.session
	wire, err := packet.Encode()
	if err != nil {
		panic(err)
	}
	player.link.toBot <- wire
}

func (server *fakeServer) handle(player *fakePlayer, data []byte) {
	packet, err := protocol.Decode(data)
	if err != nil {
		panic(err)
	}
	server.mutex.Lock()
	defer server.mutex.Unlock()
	switch packet.Type {
	case protocol.TypeJoin:
		server.join(player)
	case protocol.TypeInput:
		packet.ServerProcUS = testFakeProcUs
		server.reply(server.partner(player), packet)
	case protocol.TypeEvent:
		server.onEvent(player, packet)
	case protocol.TypeResult:
		server.onResult(player, packet)
	}
}

func (server *fakeServer) join(player *fakePlayer) {
	server.nextSession++
	player.session = server.nextSession
	if !server.dropWelcome {
		server.reply(player, protocol.Packet{Type: protocol.TypeWelcome})
	}
	if len(server.matches) == 0 || len(server.matches[len(server.matches)-1]) == protocol.FightingPlayers {
		server.matches = append(server.matches, nil)
	}
	index := len(server.matches) - 1
	player.match = index
	server.matches[index] = append(server.matches[index], player)
	if len(server.matches[index]) < protocol.FightingPlayers {
		return
	}
	for slot, member := range server.matches[index] {
		payload := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventMatchStart), byte(slot)}, uint32(index+1)^testFirstSeed)
		server.reply(member, protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Payload: payload})
	}
}

func (server *fakeServer) partner(player *fakePlayer) *fakePlayer {
	for _, member := range server.matches[player.match] {
		if member != player {
			return member
		}
	}
	panic("player has no partner")
}

func (server *fakeServer) onEvent(player *fakePlayer, packet protocol.Packet) {
	if packet.Payload[0] != byte(protocol.EventChecksum) || !server.desyncOnSum {
		return
	}
	server.desyncOnSum = false
	for _, member := range server.matches[player.match] {
		server.reply(member, protocol.Packet{Type: protocol.TypeEvent, Payload: []byte{byte(protocol.EventDesync), 0, 0, 0, 0}})
	}
}

func (server *fakeServer) onResult(player *fakePlayer, packet protocol.Packet) {
	player.hasDone = true
	other := server.partner(player)
	if !other.hasDone {
		return
	}
	reply := append([]byte{server.resultState}, packet.Payload...)
	for _, member := range []*fakePlayer{player, other} {
		server.reply(member, protocol.Packet{Type: protocol.TypeResult, Flags: protocol.FlagReliable, Payload: reply})
	}
}

func newTestPair(server *fakeServer, owner string, collector *metrics.Collector, joinLock *sync.Mutex) *pairRunner {
	config := botConfig{transport: scenario.TransportWS, target: "fake", scenarioID: protocol.ScenarioFighting}
	pair := newPairRunner(config, collector, joinLock)
	pair.timer, pair.dial, pair.matchFrames = newFakeClock(), server.dialAs(owner), testMatchFrames
	return pair
}

func newTestCollector() *metrics.Collector {
	return metrics.NewCollector(metrics.Labels{Source: metrics.SourceLoadgen})
}

func TestPairPlaysOneMatchAndCountsInputsChecksumsAndRelays(t *testing.T) {
	server := &fakeServer{}
	collector := newTestCollector()
	pair := newTestPair(server, "a", collector, &sync.Mutex{})

	if err := pair.playMatch(context.Background()); err != nil {
		t.Fatal(err)
	}

	line := collector.Flush()
	checksums := testMatchFrames / protocol.ChecksumIntervalFrames
	wantOut := uint64(protocol.FightingPlayers * (1 + testMatchFrames + checksums + 1))
	wantRelayed := uint64(protocol.FightingPlayers * testMatchFrames)
	if line.PacketsOut != wantOut || line.FanoutIn != wantRelayed {
		t.Fatalf("packets_out %d fanout_in %d, want %d and %d", line.PacketsOut, line.FanoutIn, wantOut, wantRelayed)
	}
	wantOtherIn := uint64(protocol.FightingPlayers * 3)
	if line.PacketsIn != wantOtherIn || line.Errors != 0 || line.Desyncs != 0 || line.Disconnects != 0 {
		t.Fatalf("packets_in %d (want %d), errors %d, desyncs %d, disconnects %d", line.PacketsIn, wantOtherIn, line.Errors, line.Desyncs, line.Disconnects)
	}
	if line.RTTUs == nil || line.RTTUs.Total() != wantRelayed || line.ProcUs == nil || line.ProcUs.Total() != wantRelayed {
		t.Fatalf("want %d c2c and proc samples, got rtt %v proc %v", wantRelayed, line.RTTUs != nil, line.ProcUs != nil)
	}
}

func TestPairCountsDesyncEventAndDifferentResult(t *testing.T) {
	server := &fakeServer{desyncOnSum: true, resultState: 1}
	collector := newTestCollector()
	pair := newTestPair(server, "a", collector, &sync.Mutex{})

	if err := pair.playMatch(context.Background()); err != nil {
		t.Fatal(err)
	}

	wantDesyncs := uint64(protocol.FightingPlayers * 2)
	if line := collector.Flush(); line.Desyncs != wantDesyncs {
		t.Fatalf("desyncs %d, want %d (one desync event and one result status 1 for each bot)", line.Desyncs, wantDesyncs)
	}
}

func TestPairsJoinOneAfterTheOtherSoMatchesHoldOnePair(t *testing.T) {
	server := &fakeServer{}
	collector := newTestCollector()
	joinLock := &sync.Mutex{}
	ctx, cancel := context.WithTimeout(context.Background(), testPairTimeout)
	defer cancel()
	var running sync.WaitGroup
	for _, owner := range []string{"a", "b", "c"} {
		pair := newTestPair(server, owner, collector, joinLock)
		running.Go(func() {
			if err := pair.playMatch(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	running.Wait()

	server.mutex.Lock()
	defer server.mutex.Unlock()
	if len(server.matches) != testPairCount {
		t.Fatalf("got %d matches, want %d", len(server.matches), testPairCount)
	}
	for index, members := range server.matches {
		if len(members) != protocol.FightingPlayers || members[0].owner != members[1].owner {
			t.Fatalf("match %d mixes pairs: %q and %q", index, members[0].owner, members[len(members)-1].owner)
		}
	}
}

func TestSwarmAddsPlayersInPairs(t *testing.T) {
	config := scenario.Config{
		Scenario: "fighting", Transport: scenario.TransportWS, Targets: []string{"a", "b"},
		Load: scenario.Load{MsgPerSec: protocol.TickHz},
	}
	swarm := NewSwarm(context.Background(), config, newTestCollector())
	swarm.cancel()

	swarm.Add(2 * protocol.FightingPlayers)
	swarm.bots.Wait()

	if swarm.started != 2*protocol.FightingPlayers {
		t.Fatalf("started %d players, want %d", swarm.started, 2*protocol.FightingPlayers)
	}
}

// discardLink drops every packet that a fighter sends.
type discardLink struct {
	sent  int
	wires [][]byte
}

func (connection *discardLink) send(data []byte) error {
	connection.sent++
	connection.wires = append(connection.wires, append([]byte(nil), data...))
	return nil
}

func (connection *discardLink) receive() ([]byte, error) { return nil, io.EOF }
func (connection *discardLink) close()                   {}

func TestFighterEndsAfterRetransmitAttemptsWithoutAck(t *testing.T) {
	timer := newFakeClock()
	connection := &discardLink{}
	player := newFighter(newTestCollector(), connection, newReliableChannel(timer.now, true))
	player.sendChecksum(protocol.ChecksumIntervalFrames - 1)

	var err error
	for range protocol.RetransmitAttempts + 2 {
		timer.advance(retransmit)
		if err = player.maintain(); err != nil {
			break
		}
	}

	if !errors.Is(err, errPeerDead) {
		t.Fatalf("err %v, want errPeerDead", err)
	}
	if connection.sent != 1+protocol.RetransmitAttempts {
		t.Fatalf("sent %d packets, want the first one and %d resends", connection.sent, protocol.RetransmitAttempts)
	}
}

func relayedInput(t *testing.T, session uint32, seq uint32) []byte {
	t.Helper()
	wire, err := protocol.Packet{
		Version: protocol.Version, Type: protocol.TypeInput, Session: session, Seq: seq,
		ClientTime: uint64(nowMicros()), ServerProcUS: testFakeProcUs, Payload: inputPayload(0),
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestFighterCountsRelayedInputOnceAsFanoutAndDropsDuplicate(t *testing.T) {
	collector := newTestCollector()
	player := newFighter(collector, &discardLink{}, newReliableChannel(newFakeClock().now, true))
	wire := relayedInput(t, 1, 1)

	player.handle(wire)
	player.handle(wire)

	line := collector.Flush()
	if line.FanoutIn != 1 || line.PacketsIn != 0 || line.RTTUs == nil || line.RTTUs.Total() != 1 || line.ProcUs == nil || line.ProcUs.Total() != 1 {
		t.Fatalf("fanout_in %d packets_in %d, want 1 and 0 with one c2c and one proc sample", line.FanoutIn, line.PacketsIn)
	}
}

func encodeServerPacket(t *testing.T, packet protocol.Packet) []byte {
	t.Helper()
	packet.Version = protocol.Version
	wire, err := packet.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func matchStartPacket(session, seq uint32) protocol.Packet {
	return protocol.Packet{
		Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Session: session, Seq: seq,
		Payload: binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventMatchStart), 1}, testFirstSeed),
	}
}

func TestFighterTakesSessionFromFirstServerPacketAndKeepsIt(t *testing.T) {
	player := newFighter(newTestCollector(), &discardLink{}, newReliableChannel(newFakeClock().now, false))

	player.handle(encodeServerPacket(t, matchStartPacket(42, 1)))
	player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeWelcome, Session: 99, Seq: 2}))

	<-player.started.done
	if player.session.Load() != 42 || player.match.slot != 1 || player.match.seed != testFirstSeed {
		t.Fatalf("session %d match %+v, want session 42 from match_start", player.session.Load(), player.match)
	}
}

func TestFighterAcksWithSessionBeforeWelcomeArrives(t *testing.T) {
	timer := newFakeClock()
	connection := &discardLink{}
	player := newFighter(newTestCollector(), connection, newReliableChannel(timer.now, true))
	player.handle(encodeServerPacket(t, matchStartPacket(42, 1)))

	timer.advance(ackDelay)
	if err := player.maintain(); err != nil {
		t.Fatal(err)
	}

	sent, err := protocol.Decode(connection.wires[len(connection.wires)-1])
	if err != nil || sent.Session != 42 || sent.Type != protocol.TypeEvent || len(sent.Payload) != ackHeaderOnlyBytes || sent.Ack != 1 {
		t.Fatalf("want a header-only ack event with session 42 and ack 1, got %+v (%v)", sent, err)
	}
}

func TestFighterJoinKeepsSessionZeroWhenSessionIsKnown(t *testing.T) {
	connection := &discardLink{}
	player := newFighter(newTestCollector(), connection, newReliableChannel(newFakeClock().now, true))
	player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeWelcome, Session: 42, Seq: 1}))

	player.sendJoin()

	sent, err := protocol.Decode(connection.wires[0])
	if err != nil || sent.Session != 0 || sent.Type != protocol.TypeJoin {
		t.Fatalf("a join must use session 0, got %+v (%v)", sent, err)
	}
}

func TestFighterSendsExplicitAckForLateResendAndReleasesOnExplicitAck(t *testing.T) {
	timer := newFakeClock()
	connection := &discardLink{}
	player := newFighter(newTestCollector(), connection, newReliableChannel(timer.now, true))
	player.session.Store(42)
	const lateSeq, newest = 1, 50
	for seq := uint32(2); seq <= newest; seq++ {
		player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeInput, Session: 42, Seq: seq, Payload: inputPayload(0)}))
	}

	player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeEvent, Flags: protocol.FlagReliable, Session: 42, Seq: lateSeq, Payload: []byte{byte(protocol.EventDesync), 0, 0, 0, 0}}))
	if err := player.maintain(); err != nil {
		t.Fatal(err)
	}

	sent, err := protocol.Decode(connection.wires[len(connection.wires)-1])
	want := binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventAck)}, lateSeq)
	if err != nil || string(sent.Payload) != string(want) || len(sent.Payload) != ackWithSeqBytes {
		t.Fatalf("want an ack event with the 5 byte payload %v, got %+v (%v)", want, sent, err)
	}

	player.sendChecksum(protocol.ChecksumIntervalFrames - 1)
	reliableSeq := uint32(len(connection.wires))
	player.handle(encodeServerPacket(t, protocol.Packet{
		Type: protocol.TypeEvent, Session: 42, Seq: newest + 1,
		Payload: binary.LittleEndian.AppendUint32([]byte{byte(protocol.EventAck)}, reliableSeq),
	}))
	timer.advance(retransmit)
	sentBefore := connection.sent
	if err := player.maintain(); err != nil || connection.sent != sentBefore {
		t.Fatalf("an explicit ack must clear the resend queue (err %v, %d new packets)", err, connection.sent-sentBefore)
	}
}

func TestFighterCountsInvalidAckEventLength(t *testing.T) {
	collector := newTestCollector()
	player := newFighter(collector, &discardLink{}, newReliableChannel(newFakeClock().now, false))

	player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeEvent, Seq: 1, Payload: []byte{byte(protocol.EventAck), 1, 2}}))
	player.handle(encodeServerPacket(t, protocol.Packet{Type: protocol.TypeEvent, Seq: 2, Payload: []byte{byte(protocol.EventAck)}}))

	if line := collector.Flush(); line.Errors != 1 {
		t.Fatalf("errors %d, want 1 (only the 3 byte ack event is invalid)", line.Errors)
	}
}

func TestPairStartsWhenWelcomeIsLost(t *testing.T) {
	server := &fakeServer{dropWelcome: true}
	collector := newTestCollector()
	pair := newTestPair(server, "a", collector, &sync.Mutex{})

	if err := pair.playMatch(context.Background()); err != nil {
		t.Fatalf("a pair must start from match_start alone: %v", err)
	}

	if line := collector.Flush(); line.FanoutIn != uint64(protocol.FightingPlayers*testMatchFrames) {
		t.Fatalf("fanout_in %d, want a full match", line.FanoutIn)
	}
}

func TestFightingPairsUseOneTargetForBothBots(t *testing.T) {
	targets := []string{"t0", "t1", "t2"}
	config := scenario.Config{
		Scenario: "fighting", Transport: scenario.TransportUDP, Targets: targets,
		Load: scenario.Load{MsgPerSec: protocol.TickHz},
	}
	var dialed []string
	swarm := NewSwarm(context.Background(), config, newTestCollector())
	swarm.dial = func(_ context.Context, _, target string) (link, error) {
		dialed = append(dialed, target)
		return &discardLink{}, nil
	}

	for pairNumber := range 2 * len(targets) {
		dialed = nil
		pair := swarm.newPair()
		bots, err := pair.openPlayers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		bots.close()

		want := targets[pairNumber%len(targets)]
		if len(dialed) != protocol.FightingPlayers || dialed[0] != want || dialed[1] != want {
			t.Fatalf("pair %d dialed %v, want both bots on %s", pairNumber, dialed, want)
		}
	}
}
