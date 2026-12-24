// Command bench runs one scenario against one server and writes a report.
//
//	bench run [-out reports] [-db reports/benchmark.db] scenarios/echo-udp.json
//	bench report [-db reports/benchmark.db] reports/<run folder>
//	bench export [-db reports/benchmark.db] [-out runs.json]
//	bench build <language> [-engine docker|podman] [-db reports/benchmark.db] [-root .]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"mpbench/loadgen"
	"mpbench/loadgen/report"
	"mpbench/loadgen/scenario"
	"mpbench/protocol/applog"
	"mpbench/protocol/metrics"
)

const (
	exitFailure       = 1
	exitUsage         = 2
	runDirMode        = 0o755
	runIDLayout       = "20060102-150405"
	defaultOutDir     = "reports"
	defaultExportPath = "dashboard/public/data/runs.json"
	defaultDBPath     = "reports/benchmark.db"
	defaultLogLevel   = "info"
	commandRun        = "run"
	commandReport     = "report"
	commandExport     = "export"
	serverLogName     = "server.log"
	// idleSettleTime gives the server time to write metrics lines with no clients. The report takes idle memory from them.
	idleSettleTime = 3 * time.Second
	usage          = "usage: bench run [-out dir] [-db file] <scenario.json> | bench report [-db file] <run folder> | bench export [-db file] [-out runs.json] | bench build <language> [-engine docker|podman] [-db file] [-root dir]"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(exitUsage)
	}
	if err := applog.Setup("bench", defaultLogLevel, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitFailure)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	commands := map[string]func(context.Context, []string) error{
		commandRun: runCommand, commandReport: reportCommand, commandExport: exportCommand, commandBuild: buildCommand,
	}
	command, known := commands[os.Args[1]]
	if !known {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(exitUsage)
	}
	if err := command(ctx, os.Args[2:]); err != nil {
		slog.Error("bench failed", "error", err)
		os.Exit(exitFailure)
	}
}

func runCommand(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet(commandRun, flag.ContinueOnError)
	outDir := flags.String("out", defaultOutDir, "folder for run folders")
	dbPath := flags.String("db", defaultDBPath, "report database file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		return fmt.Errorf(usage)
	}
	config, err := scenario.ReadFile(flags.Arg(0))
	if err != nil {
		return err
	}
	setup, err := prepareRunDir(*outDir, config)
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(setup.dir, report.FileBenchLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, applog.FileMode)
	if err != nil {
		return err
	}
	defer logFile.Close()
	if err := applog.Setup("bench", defaultLogLevel, io.MultiWriter(os.Stderr, logFile)); err != nil {
		return err
	}
	runErr := executeRun(ctx, config, setup)
	if errors.Is(runErr, context.Canceled) {
		slog.Info("run interrupted")
		runErr = nil
	}
	if runErr != nil {
		slog.Error("run did not finish", "error", runErr)
	}
	if err := buildReport(setup.dir, *dbPath); err != nil {
		return errors.Join(runErr, err)
	}
	return runErr
}

// runSetup is what a run needs from prepareRunDir.
type runSetup struct {
	dir           string
	serverCommand []string
}

func prepareRunDir(outDir string, config scenario.Config) (runSetup, error) {
	started := time.Now().UTC()
	runID := fmt.Sprintf("%s-%s-%s-%s", started.Format(runIDLayout), config.Lang, config.Scenario, config.Transport)
	runDir, err := filepath.Abs(filepath.Join(outDir, runID))
	if err != nil {
		return runSetup{}, err
	}
	if err := os.MkdirAll(runDir, runDirMode); err != nil {
		return runSetup{}, err
	}
	command := expandCommand(config.Server.Command, runDir, runID)
	env := report.CaptureEnv(runID, started.Format(time.RFC3339), command)
	if err := report.WriteJSON(filepath.Join(runDir, report.FileConfig), config); err != nil {
		return runSetup{}, err
	}
	if err := report.WriteJSON(filepath.Join(runDir, report.FileEnv), env); err != nil {
		return runSetup{}, err
	}
	return runSetup{dir: runDir, serverCommand: command}, nil
}

// executeRun starts the server (if the scenario has a command), runs the ramp and stops the server.
func executeRun(ctx context.Context, config scenario.Config, setup runSetup) error {
	if len(setup.serverCommand) > 0 {
		spec := serverSpec{
			command: setup.serverCommand, logPath: filepath.Join(setup.dir, serverLogName), readyURL: config.Server.ReadyURL,
		}
		process, err := startServer(ctx, spec)
		if err != nil {
			return err
		}
		defer process.stop()
		if err := waitIdle(ctx); err != nil {
			return err
		}
	}
	writer, err := metrics.NewLineWriter(filepath.Join(setup.dir, report.FileLoadgen))
	if err != nil {
		return err
	}
	defer writer.Close()
	slog.Info("run started", "dir", setup.dir)
	return loadgen.RunRamp(ctx, config, writer)
}

func waitIdle(ctx context.Context) error {
	select {
	case <-time.After(idleSettleTime):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func reportCommand(_ context.Context, args []string) error {
	flags := flag.NewFlagSet(commandReport, flag.ContinueOnError)
	dbPath := flags.String("db", defaultDBPath, "report database file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		return fmt.Errorf(usage)
	}
	runDir, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	return buildReport(runDir, *dbPath)
}

func buildReport(runDir, dbPath string) error {
	run, err := report.Load(runDir)
	if err != nil {
		return err
	}
	text, err := report.WriteMarkdown(run)
	if err != nil {
		return err
	}
	if err := report.SaveSQLite(dbPath, run); err != nil {
		return err
	}
	fmt.Print(text)
	slog.Info("report written", "report", filepath.Join(runDir, report.FileReport), "database", dbPath,
		"capacity_clients", run.CapacityClients, "limit_found", run.LimitFound, "valid", run.Valid)
	return nil
}

func exportCommand(_ context.Context, args []string) error {
	flags := flag.NewFlagSet(commandExport, flag.ContinueOnError)
	dbPath := flags.String("db", defaultDBPath, "report database file")
	outPath := flags.String("out", defaultExportPath, "dashboard data file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return fmt.Errorf(usage)
	}
	file, err := report.ExportDatabase(*dbPath)
	if err != nil {
		return err
	}
	if err := report.WriteExport(*outPath, file); err != nil {
		return err
	}
	slog.Info("dashboard data written", "file", *outPath, "runs", len(file.Runs))
	return nil
}
