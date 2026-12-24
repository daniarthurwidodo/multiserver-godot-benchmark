package report

import "testing"

func TestVCPUOf(t *testing.T) {
	cases := []struct {
		name    string
		command []string
		want    int
	}{
		{"cpus flag", []string{"docker", "run", "--cpus", "4", "image"}, 4},
		{"cpuset range", []string{"docker", "run", "--cpuset-cpus", "0-3", "image"}, 4},
		{"cpuset list", []string{"docker", "run", "--cpuset-cpus", "0,2,4-5", "image"}, 4},
		{"bad cpuset", []string{"--cpuset-cpus", "3-1"}, 0},
		{"flag without value", []string{"docker", "--cpus"}, 0},
		{"no flag", []string{"docker", "run", "image"}, 0},
	}
	for _, testCase := range cases {
		if got := VCPUOf(testCase.command); got != testCase.want {
			t.Errorf("%s: VCPUOf = %d, want %d", testCase.name, got, testCase.want)
		}
	}
}
