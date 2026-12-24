package report

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	// HostEnvName is the environment variable that names the machine of a run (for example "home-xeon").
	HostEnvName       = "MPBENCH_HOST"
	hostLabelMaxChars = 40
	cpuInfoPath       = "/proc/cpuinfo"
	cpuInfoModelKey   = "model name"
	sysctlTimeout     = 2 * time.Second
	osLinux           = "linux"
	osDarwin          = "darwin"
)

var hostLabelPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// parseHostLabel trims the label and checks its characters and length. An empty value is a valid empty label.
func parseHostLabel(value string) (string, error) {
	label := strings.TrimSpace(value)
	if label == "" {
		return "", nil
	}
	if len(label) > hostLabelMaxChars || !hostLabelPattern.MatchString(label) {
		return "", fmt.Errorf("want 1 to %d characters from letters, digits, '-', '_' and '.'", hostLabelMaxChars)
	}
	return label, nil
}

// hostLabelFromEnv reads MPBENCH_HOST. An invalid value gives "" and one WARN.
func hostLabelFromEnv() string {
	label, err := parseHostLabel(os.Getenv(HostEnvName))
	if err != nil {
		slog.Warn("ignoring bad host label", "env", HostEnvName, "error", err)
		return ""
	}
	return label
}

// cpuModelFromCPUInfo returns the first "model name" of the text of /proc/cpuinfo, or "".
func cpuModelFromCPUInfo(text string) string {
	for _, line := range strings.Split(text, "\n") {
		key, value, found := strings.Cut(line, ":")
		if found && strings.TrimSpace(key) == cpuInfoModelKey {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// readCPUModel gives the CPU name of this machine, or "" when it is unknown.
func readCPUModel() string {
	switch runtime.GOOS {
	case osLinux:
		raw, err := os.ReadFile(cpuInfoPath)
		if err != nil {
			slog.Warn("cpu model unknown", "error", err)
			return ""
		}
		return cpuModelFromCPUInfo(string(raw))
	case osDarwin:
		return macCPUModel()
	}
	return ""
}

func macCPUModel() string {
	ctx, cancel := context.WithTimeout(context.Background(), sysctlTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sysctl", "-n", "machdep.cpu.brand_string").Output()
	if err != nil {
		slog.Warn("cpu model unknown", "error", err)
		return ""
	}
	return strings.TrimSpace(string(out))
}
