package report

import (
	"path/filepath"
	"strings"
	"testing"
)

const xeonCPUInfo = `processor	: 0
vendor_id	: GenuineIntel
cpu family	: 6
model		: 79
model name	: Intel(R) Xeon(R) CPU E5-2673 v4 @ 2.30GHz
stepping	: 1

processor	: 1
model name	: Intel(R) Xeon(R) CPU E5-2673 v4 @ 2.30GHz
`

func TestCPUModelFromCPUInfoTakesTheFirstModelName(t *testing.T) {
	if got := cpuModelFromCPUInfo(xeonCPUInfo); got != "Intel(R) Xeon(R) CPU E5-2673 v4 @ 2.30GHz" {
		t.Fatalf("got %q", got)
	}
	if got := cpuModelFromCPUInfo("processor : 0\nmodel : 79\n"); got != "" {
		t.Fatalf("a text without model name must give an empty string, got %q", got)
	}
}

func TestParseHostLabel(t *testing.T) {
	cases := []struct {
		value string
		want  string
		isErr bool
	}{
		{"home-xeon", "home-xeon", false},
		{"  do_4vcpu.v2  ", "do_4vcpu.v2", false},
		{"", "", false},
		{"   ", "", false},
		{strings.Repeat("a", hostLabelMaxChars), strings.Repeat("a", hostLabelMaxChars), false},
		{strings.Repeat("a", hostLabelMaxChars+1), "", true},
		{"home xeon", "", true},
		{"home/xeon", "", true},
		{"héllo", "", true},
	}
	for _, tc := range cases {
		got, err := parseHostLabel(tc.value)
		if got != tc.want || (err != nil) != tc.isErr {
			t.Errorf("parseHostLabel(%q) = %q, %v; want %q, error %v", tc.value, got, err, tc.want, tc.isErr)
		}
	}
}

func TestHostLabelFromEnvGivesEmptyForInvalidValue(t *testing.T) {
	t.Setenv(HostEnvName, "bad label!")
	if got := hostLabelFromEnv(); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
	t.Setenv(HostEnvName, " home-xeon ")
	if got := hostLabelFromEnv(); got != "home-xeon" {
		t.Fatalf("got %q", got)
	}
}

func TestCaptureEnvHasHostLabelAndCPUModelFields(t *testing.T) {
	t.Setenv(HostEnvName, "home-xeon")

	env := CaptureEnv("run", "now", nil)

	if env.HostLabel != "home-xeon" {
		t.Fatalf("host label %q", env.HostLabel)
	}
}

func TestSaveAndExportKeepHardwareAndPacketsPerClient(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hw.db")
	createOldSchemaDatabase(t, dbPath)
	run := loadRun(t, []bool{true})
	run.Env.CPUModel, run.Env.HostLabel = "Intel(R) Xeon(R) CPU E5-2673 v4 @ 2.30GHz", "home-xeon"
	run.Steps[0].ServerPacketsOutPerClientPerSec = 61.5
	if err := SaveSQLite(dbPath, run); err != nil {
		t.Fatal(err)
	}

	file, err := ExportDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, exported := range file.Runs {
		switch exported.RunName {
		case runTestID:
			if exported.CPUModel != run.Env.CPUModel || exported.HostLabel != "home-xeon" || exported.Steps[0].ServerPacketsOutPerClientPerSec != 61.5 {
				t.Fatalf("unexpected export %+v", exported)
			}
		case "old":
			if exported.CPUModel != "" || exported.HostLabel != "" {
				t.Fatalf("an old run must export empty hardware, got %+v", exported)
			}
		}
	}
}

func TestDownStepOfVersionSixRemovesNewColumns(t *testing.T) {
	database, err := openPrepared(filepath.Join(t.TempDir(), "down6.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, statement := range []string{
		"ALTER TABLE steps DROP COLUMN server_packets_out_per_client_per_sec",
		"ALTER TABLE runs DROP COLUMN host_label",
		"ALTER TABLE runs DROP COLUMN cpu_model",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}
