// Package app reads the configuration and connects all modules.
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"mpbench/protocol"
	"mpbench/protocol/metrics"
	"mpbench/servers/go/internal/games"
	"mpbench/servers/go/internal/match"
	"mpbench/servers/go/internal/matchmaking"
	"mpbench/servers/go/internal/session"
	"mpbench/servers/go/internal/transport"
)

type Config struct {
	Lang        string
	Scenario    string
	UDPAddress  string
	WSAddress   string
	MetricsPath string
}

type runtime struct {
	udpServer *transport.UDPServer
	wsServer  *transport.WSServer
	sessions  *session.Manager
	collector *metrics.Collector
	writer    *metrics.LineWriter
}

// gameParts is what one new match needs from the server.
type gameParts struct {
	output  match.PlayerOutput
	desyncs games.DesyncCounter
	matchID uint32
}

type gameBuilder func(parts gameParts) match.Game

type scenarioSetup struct {
	build           gameBuilder
	playersPerMatch int
}

// A new scenario needs one line here and one file in games.
var scenarioSetups = map[protocol.Scenario]scenarioSetup{
	protocol.ScenarioEcho: {
		build:           func(parts gameParts) match.Game { return games.NewEcho(parts.output) },
		playersPerMatch: 1,
	},
	protocol.ScenarioRoom: {
		build:           func(parts gameParts) match.Game { return games.NewRoom(parts.output) },
		playersPerMatch: protocol.RoomSize,
	},
	protocol.ScenarioFighting: {
		build: func(parts gameParts) match.Game {
			return games.NewFighting(parts.output, parts.desyncs, parts.matchID)
		},
		playersPerMatch: protocol.FightingPlayers,
	},
}

func Run(ctx context.Context, config Config) error {
	scenario, found := protocol.ParseScenario(config.Scenario)
	setup, available := scenarioSetups[scenario]
	if !found || !available {
		return fmt.Errorf("unknown scenario %q: use echo, room or fighting", config.Scenario)
	}
	slog.Info("server starting", "config", config)
	collector := metrics.NewCollector(metrics.Labels{
		Source: metrics.SourceServer, Lang: config.Lang, Scenario: config.Scenario,
	})
	sessions := session.NewManager(scenario, collector)
	var matchCount atomic.Uint32
	factory := func() match.Game {
		return setup.build(gameParts{output: sessions, desyncs: collector, matchID: matchCount.Add(1)})
	}
	sessions.SetListener(matchmaking.New(factory, setup.playersPerMatch, collector))

	udpServer, err := transport.ListenUDP(config.UDPAddress, sessions)
	if err != nil {
		return fmt.Errorf("listen UDP: %w", err)
	}
	wsServer, err := transport.ListenWS(config.WSAddress, sessions)
	if err != nil {
		closeAndLog("UDP server", udpServer)
		return fmt.Errorf("listen WebSocket: %w", err)
	}
	writer, err := metrics.NewLineWriter(config.MetricsPath)
	if err != nil {
		closeAndLog("UDP server", udpServer)
		closeAndLog("WebSocket server", wsServer)
		return fmt.Errorf("open metrics file: %w", err)
	}
	slog.Info("server ready", "scenario", config.Scenario, "udp", udpServer.Addr(), "ws", wsServer.Addr())
	running := runtime{udpServer: udpServer, wsServer: wsServer, sessions: sessions, collector: collector, writer: writer}
	running.serveUntilDone(ctx)
	return writer.Close()
}

func (running runtime) serveUntilDone(ctx context.Context) {
	var background sync.WaitGroup
	for _, task := range []func(){running.udpServer.Serve, running.wsServer.Serve} {
		background.Go(task)
	}
	background.Go(func() { running.sessions.RunSweeper(ctx) })
	background.Go(func() { running.sessions.RunReliability(ctx) })
	background.Go(func() { running.collector.Run(ctx, running.writer, nil) })
	<-ctx.Done()
	closeAndLog("UDP server", running.udpServer)
	closeAndLog("WebSocket server", running.wsServer)
	background.Wait()
}

func closeAndLog(name string, closer io.Closer) {
	if err := closer.Close(); err != nil {
		slog.Warn("close failed", "target", name, "error", err)
	}
}
