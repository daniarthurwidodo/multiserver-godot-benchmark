package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const testReadyURL = "http://127.0.0.1:1/healthz"

func TestContainerName(t *testing.T) {
	cases := []struct {
		name    string
		command []string
		want    string
	}{
		{"name flag", []string{"docker", "run", "--rm", "--name", "mpbench-1", "image"}, "mpbench-1"},
		{"name flag with equals", []string{"/usr/bin/docker", "run", "--name=mpbench-2", "image"}, "mpbench-2"},
		{"podman", []string{"podman", "run", "--rm", "--name", "mpbench-3", "image"}, "mpbench-3"},
		{"no name flag", []string{"docker", "run", "--rm", "image"}, ""},
		{"name flag without value", []string{"docker", "run", "--name"}, ""},
		{"not docker", []string{"bin/go-server", "--name", "x"}, ""},
		{"docker but not run", []string{"docker", "ps", "--name", "x"}, ""},
		{"empty command", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containerName(tc.command); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExpandCommand(t *testing.T) {
	got := expandCommand([]string{"run", "{run_id}", "{run_dir}/x"}, "/runs/a", "a")

	if !slices.Equal(got, []string{"run", "a", "/runs/a/x"}) {
		t.Fatalf("got %v", got)
	}
}

func TestStartServerReturnsWhenServerExitsEarly(t *testing.T) {
	spec := serverSpec{command: []string{"sh", "-c", "echo boom; exit 3"}, logPath: filepath.Join(t.TempDir(), "server.log"), readyURL: testReadyURL}
	finished := make(chan error, 1)

	go func() {
		_, err := startServer(context.Background(), spec)
		finished <- err
	}()

	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("want an error when the server exits before it is ready")
		}
	case <-time.After(readyTimeout):
		t.Fatal("startServer hangs when the server exits early")
	}
}

func TestStartServerStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	spec := serverSpec{command: []string{"sleep", "30"}, logPath: filepath.Join(t.TempDir(), "server.log"), readyURL: testReadyURL}

	if _, err := startServer(ctx, spec); err == nil {
		t.Fatal("want an error for a cancelled context")
	}
}
