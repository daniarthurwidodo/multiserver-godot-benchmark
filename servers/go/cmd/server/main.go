// Command server runs the Go benchmark server.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"mpbench/protocol/applog"
	"mpbench/servers/go/internal/app"
)

const (
	defaultUDPAddress = ":9000"
	defaultWSAddress  = ":9001"
	exitFailure       = 1
	defaultLogLevel   = "info"
)

func main() {
	var config app.Config
	flag.StringVar(&config.Lang, "lang", "go", "language label in the metrics")
	flag.StringVar(&config.Scenario, "scenario", "echo", "scenario to run")
	flag.StringVar(&config.UDPAddress, "udp", defaultUDPAddress, "UDP listen address")
	flag.StringVar(&config.WSAddress, "ws", defaultWSAddress, "WebSocket listen address")
	flag.StringVar(&config.MetricsPath, "metrics", "server-metrics.jsonl", "metrics file")
	logLevel := flag.String("log-level", defaultLogLevel, "debug, info, warn or error")
	flag.Parse()

	if err := applog.Setup("go-server", *logLevel, os.Stderr); err != nil {
		slog.Error("bad flag", "error", err)
		os.Exit(exitFailure)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, config); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(exitFailure)
	}
}
