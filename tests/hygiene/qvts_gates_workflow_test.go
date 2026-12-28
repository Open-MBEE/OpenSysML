package hygiene

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestQVTSGatesRunOnDevelopAlone holds qvts-gates.yml to a schedule and a dispatch on develop: QVTS is
// private, so no pull request's or merge queue's code may run beside its checkout or its token.
func TestQVTSGatesRunOnDevelopAlone(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/qvts-gates.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On   map[string]yaml.Node  `yaml:"on"`
		Jobs map[string]actionsJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatalf("parse qvts-gates.yml: %v", err)
	}
	for trigger := range workflow.On {
		if trigger != "schedule" && trigger != "workflow_dispatch" {
			t.Errorf("qvts-gates.yml runs on %s; want a schedule and a dispatch alone", trigger)
		}
	}
	if len(workflow.Jobs) == 0 {
		t.Fatal("qvts-gates.yml has no job")
	}
	for name, job := range workflow.Jobs {
		if job.If != "github.ref == 'refs/heads/develop'" {
			t.Errorf("qvts-gates.yml job %s runs if %q; want develop alone", name, job.If)
		}
	}

	workflows, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range workflows {
		if filepath.Base(path) == "qvts-gates.yml" {
			continue
		}
		other, err := os.ReadFile(path) // #nosec G304 -- a workflow of this repository
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"qvts-gates.yml", "QVTS_READ_TOKEN"} {
			if strings.Contains(string(other), name) {
				t.Errorf("%s names %s: only qvts-gates.yml reads QVTS, and nothing calls it", filepath.Base(path), name)
			}
		}
	}
}

// TestQVTSGatesCompareNoBuilds keeps the nightly from skipping on a build equal to another's: two
// commits built with one Go release are the same bytes across a toolchain bump, which hid the bump.
func TestQVTSGatesCompareNoBuilds(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/qvts-gates.yml")
	if err != nil {
		t.Fatal(err)
	}
	builds := 0
	for _, line := range strings.Split(string(raw), "\n") {
		code, _, _ := strings.Cut(line, " #")
		if strings.HasPrefix(strings.TrimSpace(code), "#") {
			continue
		}
		builds += strings.Count(code, "go build ")
		for _, word := range []string{"cmp ", "git worktree", "base_sha"} {
			if strings.Contains(code, word) {
				t.Errorf("qvts-gates.yml compares its build with another (%s): %s", strings.TrimSpace(word), strings.TrimSpace(line))
			}
		}
	}
	if builds != 1 {
		t.Errorf("qvts-gates.yml builds sysml %d times; want once, with the Go release setup-go reads from go.mod", builds)
	}
}
