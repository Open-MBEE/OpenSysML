package testgate

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRequireValue(t *testing.T) {
	const env = "OPENSYSML_REQUIRE_TEST_GATE"
	for value, want := range map[string]string{
		"": "", " \t": "", "0": "", " FALSE ": "", "No": "",
		" 1 ": "1", "True": "True", "yes": "yes", "on": "on", "unexpected": "unexpected",
	} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(env, value)
			if got := Value(env); got != want {
				t.Errorf("Value(%q) = %q, want %q", value, got, want)
			}
		})
	}
}

func TestMissingGateAnnouncesSkipOrFails(t *testing.T) {
	const env = "OPENSYSML_REQUIRE_TEST_GATE"
	const reason = "example data absent; download it"
	if os.Getenv("OPENSYSML_TEST_GATE_CHILD") == "1" {
		Missing(t, env, reason)
		t.Fatal("the gate returned")
	}

	for name, tc := range map[string]struct {
		value, want string
		fail        bool
	}{
		"optional": {value: " false ", want: "GATE NOT RUN: TestMissingGateAnnouncesSkipOrFails SKIPPED - " + reason},
		"required": {value: " TRUE ", want: env + "=TRUE but " + reason, fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestMissingGateAnnouncesSkipOrFails$")
			cmd.Env = append(os.Environ(), "OPENSYSML_TEST_GATE_CHILD=1", env+"="+tc.value)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail || !strings.Contains(string(out), tc.want) {
				t.Fatalf("child returned %v with output:\n%s\nwant %q", err, out, tc.want)
			}
		})
	}
}
