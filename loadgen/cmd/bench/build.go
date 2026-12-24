package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"mpbench/loadgen/report"
	"mpbench/protocol/applog"
)

const (
	commandBuild    = "build"
	buildLogDir     = "reports/builds"
	defaultRootDir  = "."
	imageNameFormat = "mpbench-%s-server"
	dockerfileFmt   = "servers/%s/Dockerfile"
	inspectSizeFmt  = "{{.Size}}"
	buildUsage      = "usage: bench build <language> [-engine docker|podman] [-db file] [-root dir]"
)

// buildLanguages are the server languages that have a Dockerfile in servers/<language>/.
var buildLanguages = []string{"go", "java", "node", "rust", "csharp", "lua", "python"}

// buildSpec says what to build and where to write the log.
type buildSpec struct {
	engine   string
	language string
	root     string
	logPath  string
}

func (spec buildSpec) image() string { return fmt.Sprintf(imageNameFormat, spec.language) }

func buildCommand(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New(buildUsage)
	}
	flags := flag.NewFlagSet(commandBuild, flag.ContinueOnError)
	engine := flags.String("engine", engineDocker, "container engine: docker or podman")
	dbPath := flags.String("db", defaultDBPath, "report database file")
	root := flags.String("root", defaultRootDir, "repository root")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New(buildUsage)
	}
	spec := buildSpec{engine: *engine, language: args[0], root: *root}
	if err := spec.validate(); err != nil {
		return err
	}
	build, err := runBuild(ctx, spec)
	if err != nil {
		return err
	}
	return report.SaveBuild(*dbPath, build)
}

func (spec buildSpec) validate() error {
	if !slices.Contains(buildLanguages, spec.language) {
		return fmt.Errorf("unknown language %q, use one of %s", spec.language, strings.Join(buildLanguages, ", "))
	}
	if containerEngine([]string{spec.engine, dockerRunCommand}) == "" {
		return fmt.Errorf("engine %q must be %s or %s", spec.engine, engineDocker, enginePodman)
	}
	dockerfile := filepath.Join(spec.root, fmt.Sprintf(dockerfileFmt, spec.language))
	if _, err := os.Stat(dockerfile); err != nil {
		return fmt.Errorf("dockerfile: %w", err)
	}
	return nil
}

// runBuild builds the image, measures the build time and reads the image size.
func runBuild(ctx context.Context, spec buildSpec) (report.Build, error) {
	builtAt := time.Now().UTC()
	spec.logPath = filepath.Join(spec.root, buildLogDir, fmt.Sprintf("%s-%s.log", spec.language, builtAt.Format(runIDLayout)))
	elapsed, err := timedBuild(ctx, spec)
	if err != nil {
		return report.Build{}, err
	}
	imageBytes, err := imageSize(ctx, spec)
	if err != nil {
		return report.Build{}, err
	}
	build := report.NewBuild(spec.language, builtAt.Format(time.RFC3339), spec.engine)
	build.BuildSeconds, build.ImageBytes = elapsed.Seconds(), imageBytes
	slog.Info("build done", "language", spec.language, "seconds", build.BuildSeconds,
		"image_bytes", build.ImageBytes, "log", spec.logPath)
	return build, nil
}

// timedBuild runs the build command and writes its output to the log file. The time covers the command only.
func timedBuild(ctx context.Context, spec buildSpec) (time.Duration, error) {
	if err := os.MkdirAll(filepath.Dir(spec.logPath), runDirMode); err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(spec.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, logFileMode)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	command := exec.CommandContext(ctx, spec.engine, "build", "--no-cache",
		"-f", fmt.Sprintf(dockerfileFmt, spec.language), "-t", spec.image(), ".")
	command.Dir = spec.root
	command.Stdout, command.Stderr = logFile, logFile
	started := time.Now()
	runErr := command.Run()
	elapsed := time.Since(started)
	if runErr != nil {
		return 0, fmt.Errorf("build %s failed: %w (log: %s)\n--- last %d lines ---\n%s",
			spec.language, runErr, spec.logPath, tailLines, applog.Tail(spec.logPath, tailLines))
	}
	return elapsed, nil
}

func imageSize(ctx context.Context, spec buildSpec) (int64, error) {
	output, err := exec.CommandContext(ctx, spec.engine, "image", "inspect", "--format", inspectSizeFmt, spec.image()).Output()
	if err != nil {
		return 0, fmt.Errorf("image inspect %s: %w", spec.image(), err)
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
	if err != nil || size <= 0 {
		return 0, fmt.Errorf("image inspect %s: bad size %q", spec.image(), strings.TrimSpace(string(output)))
	}
	return size, nil
}
