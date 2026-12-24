// Command bench runs one scenario against one server and writes a report.
//
//	bench run [-out reports] [-db reports/benchmark.db] [-progress dashboard/public/data/progress.json] scenarios/echo-udp.json
//	bench report [-db reports/benchmark.db] reports/<run folder>
//	bench export [-db reports/benchmark.db] [-out runs.json]
//	bench build <language> [-engine docker|podman] [-db reports/benchmark.db] [-root .]
//
// The environment variable MPBENCH_HOST names the machine of a run (letters, digits, "-", "_" and ".", at most
// 40 characters). The report and the export show it with the CPU model.
//
// bench run writes a small JSON file each second (the -progress flag) for the dashboard. It has the state,
// the step, the clients and the last p99. -progress "" turns it off. The environment variable
// MPBENCH_QUEUE="3/42" (index/total) adds the place of the run in a batch.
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
	usage          = "usage: bench run [-out dir] [-db file] [-progress file] <scenario.json> (env MPBENCH_HOST=<label> names the machine) | bench report [-db file] <run folder> | bench export [-db file] [-out runs.json] | bench build <language> [-engine docker|podman] [-db file] [-root dir]"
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

// runOptions are the flags of bench run.
type runOptions struct {
	outDir       string
	dbPath       string
	progressPath string
	scenarioPath string
}

func parseRunOptions(args []string) (runOptions, error) {
	flags := flag.NewFlagSet(commandRun, flag.ContinueOnError)
	options := runOptions{}
	flags.StringVar(&options.outDir, "out", defaultOutDir, "folder for run folders")
	flags.StringVar(&options.dbPath, "db", defaultDBPath, "report database file")
	flags.StringVar(&options.progressPath, "progress", defaultProgressPath, "live progress file for the dashboard (empty turns it off)")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		return runOptions{}, errors.New(usage)
	}
	options.scenarioPath = flags.Arg(0)
	return options, nil
}

func runCommand(ctx context.Context, args []string) error {
	options, err := parseRunOptions(args)
	if err != nil {
		return err
	}
	config, err := scenario.ReadFile(options.scenarioPath)
	if err != nil {
		return err
	}
	identity := newRunIdentity(config)
	progress := newProgressWriter(options.progressPath, config, identity)
	progress.Start()
	capacity, err := executeAndReport(ctx, config, options, runSetup{identity: identity, progress: progress})
	progress.Finish(capacity, err)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// executeAndReport prepares the run folder, runs the scenario and builds the report.
// It returns the capacity from the report. An interrupted run returns context.Canceled.
func executeAndReport(ctx context.Context, config scenario.Config, options runOptions, setup runSetup) (int64, error) {
	setup, err := prepareRunDir(options.outDir, config, setup)
	if err != nil {
		return 0, err
	}
	setup.progress.SetRunDir(setup.dir)
	logFile, err := os.OpenFile(filepath.Join(setup.dir, report.FileBenchLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, applog.FileMode)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	if err := applog.Setup("bench", defaultLogLevel, io.MultiWriter(os.Stderr, logFile)); err != nil {
		return 0, err
	}
	runErr := executeRun(ctx, config, setup)
	if errors.Is(runErr, context.Canceled) {
		slog.Info("run interrupted")
	} else if runErr != nil {
		slog.Error("run did not finish", "error", runErr)
	}
	finished, reportErr := buildReport(setup.dir, options.dbPath)
	if reportErr != nil {
		if errors.Is(runErr, context.Canceled) {
			runErr = nil
		}
		return 0, errors.Join(runErr, reportErr)
	}
	return finished.CapacityClients, runErr
}

// runIdentity names a run. The progress file and the run folder use the same name.
type runIdentity struct {
	id        string
	startedAt time.Time
}

func newRunIdentity(config scenario.Config) runIdentity {
	started := time.Now().UTC()
	id := fmt.Sprintf("%s-%s-%s-%s", started.Format(runIDLayout), config.Lang, config.Scenario, config.Transport)
	return runIdentity{id: id, startedAt: started}
}

// runSetup is what a run needs. prepareRunDir fills dir and serverCommand.
type runSetup struct {
	identity      runIdentity
	progress      *progressWriter
	dir           string
	serverCommand []string
	env           report.Env
}

func prepareRunDir(outDir string, config scenario.Config, setup runSetup) (runSetup, error) {
	identity := setup.identity
	runDir, err := filepath.Abs(filepath.Join(outDir, identity.id))
	if err != nil {
		return runSetup{}, err
	}
	if err := os.MkdirAll(runDir, runDirMode); err != nil {
		return runSetup{}, err
	}
	command := expandCommand(config.Server.Command, runDir, identity.id)
	env := report.CaptureEnv(identity.id, identity.startedAt.Format(time.RFC3339), command)
	if err := report.WriteJSON(filepath.Join(runDir, report.FileConfig), config); err != nil {
		return runSetup{}, err
	}
	if err := report.WriteJSON(filepath.Join(runDir, report.FileEnv), env); err != nil {
		return runSetup{}, err
	}
	setup.dir, setup.serverCommand, setup.env = runDir, command, env
	return setup, nil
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
	slog.Info("run started", "dir", setup.dir, "cpu_model", setup.env.CPUModel, "host_label", setup.env.HostLabel)
	options := loadgen.RampOptions{Writer: writer, OnStep: setup.progress.StepStarted, OnLine: setup.progress.LineWritten}
	return loadgen.RunRamp(ctx, config, options)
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
	_, err = buildReport(runDir, *dbPath)
	return err
}

func buildReport(runDir, dbPath string) (*report.Run, error) {
	run, err := report.Load(runDir)
	if err != nil {
		return nil, err
	}
	text, err := report.WriteMarkdown(run)
	if err != nil {
		return nil, err
	}
	if err := report.SaveSQLite(dbPath, run); err != nil {
		return nil, err
	}
	fmt.Print(text)
	slog.Info("report written", "report", filepath.Join(runDir, report.FileReport), "database", dbPath,
		"capacity_clients", run.CapacityClients, "limit_found", run.LimitFound, "valid", run.Valid)
	return run, nil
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
