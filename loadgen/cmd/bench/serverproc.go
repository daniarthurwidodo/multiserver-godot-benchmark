package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"mpbench/protocol/applog"
)

const (
	readyTimeout     = 60 * time.Second
	readyPoll        = 200 * time.Millisecond
	readyHTTPTimeout = 2 * time.Second
	stopTimeout      = 20 * time.Second
	logFileMode      = 0o644
	tailLines        = 25
	engineDocker     = "docker"
	enginePodman     = "podman"
	dockerRunCommand = "run"
	dockerRemove     = "rm"
	dockerForceFlag  = "-f"
	dockerNameFlag   = "--name"
)

var readyClient = &http.Client{Timeout: readyHTTPTimeout}

type serverProcess struct {
	command         *exec.Cmd
	containerEngine string
	containerName   string
	// done is closed after Wait returns. waitErr is set before that.
	done    chan struct{}
	waitErr error
	logFile *os.File
}

// serverSpec says how to start a server and how to know that it is ready.
type serverSpec struct {
	command  []string
	logPath  string
	readyURL string
}

// expandCommand replaces {run_dir} and {run_id} in a server command.
func expandCommand(command []string, runDir, runID string) []string {
	replacer := strings.NewReplacer("{run_dir}", runDir, "{run_id}", runID)
	expanded := make([]string, len(command))
	for index, part := range command {
		expanded[index] = replacer.Replace(part)
	}
	return expanded
}

// containerEngine returns "docker" or "podman" when the command is "<engine> run ...", or "" for any other command.
func containerEngine(command []string) string {
	if len(command) < 2 || command[1] != dockerRunCommand {
		return ""
	}
	engine := filepath.Base(command[0])
	if engine == engineDocker || engine == enginePodman {
		return engine
	}
	return ""
}

// containerName returns the --name of a container run command, or "" for any other command.
func containerName(command []string) string {
	if containerEngine(command) == "" {
		return ""
	}
	for index, argument := range command {
		if argument == dockerNameFlag && index+1 < len(command) {
			return command[index+1]
		}
		if value, found := strings.CutPrefix(argument, dockerNameFlag+"="); found {
			return value
		}
	}
	return ""
}

// startServer starts the server command and waits until the ready URL answers 200.
func startServer(ctx context.Context, spec serverSpec) (*serverProcess, error) {
	logFile, err := os.OpenFile(spec.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, logFileMode)
	if err != nil {
		return nil, err
	}
	command := exec.Command(spec.command[0], spec.command[1:]...)
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("start server: %w", err)
	}
	process := &serverProcess{
		command: command, containerEngine: containerEngine(spec.command), containerName: containerName(spec.command), done: make(chan struct{}), logFile: logFile,
	}
	go func() {
		process.waitErr = command.Wait()
		close(process.done)
	}()
	if err := process.waitReady(ctx, spec.readyURL); err != nil {
		process.stop()
		return nil, fmt.Errorf("%w\n--- last %d lines of %s ---\n%s", err, tailLines, spec.logPath, applog.Tail(spec.logPath, tailLines))
	}
	return process, nil
}

func (process *serverProcess) waitReady(ctx context.Context, readyURL string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, readyURL, nil)
	if err != nil {
		return fmt.Errorf("ready_url: %w", err)
	}
	deadline := time.After(readyTimeout)
	for {
		if isReady(request) {
			return nil
		}
		select {
		case <-process.done:
			return fmt.Errorf("server exited before it was ready: %v", process.waitErr)
		case <-deadline:
			return fmt.Errorf("server not ready after %s", readyTimeout)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readyPoll):
		}
	}
}

func isReady(request *http.Request) bool {
	response, err := readyClient.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// stop sends SIGTERM so that the server writes its last metrics line, then waits.
// After stopTimeout it kills the process and removes the Docker container.
func (process *serverProcess) stop() {
	defer process.logFile.Close()
	if err := process.command.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		slog.Warn("could not send SIGTERM to the server", "error", err)
	}
	select {
	case <-process.done:
	case <-time.After(stopTimeout):
		slog.Warn("server did not stop in time, killing it", "timeout", stopTimeout)
		process.kill()
	}
}

func (process *serverProcess) kill() {
	if err := process.command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		slog.Warn("could not kill the server process", "error", err)
	}
	if process.containerName != "" {
		removeContainer(process.containerEngine, process.containerName)
	}
	<-process.done
}

// removeContainer is needed because killing "docker run" or "podman run" does not stop the container.
func removeContainer(engine, name string) {
	output, err := exec.Command(engine, dockerRemove, dockerForceFlag, name).CombinedOutput()
	if err != nil {
		slog.Warn("could not remove the container", "container", name, "error", err, "output", strings.TrimSpace(string(output)))
	}
}
