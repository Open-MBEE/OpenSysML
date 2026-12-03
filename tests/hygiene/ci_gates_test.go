package hygiene

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The profile workload must not run a binary the committed profile optimized,
// or each regeneration is biased toward the paths the last one found hot.
func TestPGOProfileBuildsItsWorkloadWithoutTheProfile(t *testing.T) {
	const path = "scripts/pgo-profile.sh"
	builds := regexp.MustCompile(`(?m)^\s*go build\b.*$`).FindAllString(readRepoFile(t, path), -1)
	if len(builds) == 0 {
		t.Fatalf("%s builds nothing, so the check would pass over nothing", path)
	}
	for _, build := range builds {
		if !strings.Contains(build, "-pgo=off") {
			t.Errorf("%s builds a profiled binary with the committed profile applied: %s", path, strings.TrimSpace(build))
		}
	}
}

// go.sum is checked when a module is downloaded, not when a cache restores it,
// so the static job rehashes both modules' dependencies.
func TestPRWorkflowVerifiesTheGoModules(t *testing.T) {
	workflow, _ := loadPRWorkflow(t)
	step := prWorkflowStep(t, workflow, "static-and-integrity", "Verify the Go modules against go.sum")
	for _, command := range []string{"go mod verify\n", "go mod download -C tools\n", "go mod verify -C tools"} {
		if !strings.Contains(step.Run, command) {
			t.Errorf("pr.yml module verification does not run %q: %s", strings.TrimSpace(command), step.Run)
		}
	}
}

// README.md and docs/internals/architecture.md carry generated figure blocks and
// run the docs job alone, so that job makes the freshness check itself.
func TestPRWorkflowChecksTheCommittedDocumentationCounts(t *testing.T) {
	workflow, _ := loadPRWorkflow(t)
	step := prWorkflowStep(t, workflow, "docs", "Check the committed documentation counts are current")
	if strings.TrimSpace(step.Run) != "go run -C tools ./cmd/doc-counts -check" {
		t.Errorf("pr.yml docs job checks the documentation counts with %q", step.Run)
	}
}

// A pipeline on an integration branch that cannot cancel the ones it supersedes
// fails instead of reporting success, so a missing token is seen.
func TestCircleCICancellationFailsWithoutItsToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the step is a POSIX shell script")
	}
	var config struct {
		Jobs struct {
			CancelSuperseded struct {
				Steps []struct {
					Run struct {
						Command string `yaml:"command"`
					} `yaml:"run"`
				} `yaml:"steps"`
			} `yaml:"cancel-superseded"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".circleci/config.yml")), &config); err != nil {
		t.Fatalf("parse .circleci/config.yml: %v", err)
	}
	steps := config.Jobs.CancelSuperseded.Steps
	if len(steps) != 1 || steps[0].Run.Command == "" {
		t.Fatal(".circleci/config.yml has no one-step cancel-superseded job, so the check would pass over nothing")
	}
	command := steps[0].Run.Command
	if !regexp.MustCompile(`err\.code in \(401, 403\):(?s:.*?)sys\.exit\(1\)`).MatchString(command) {
		t.Error("cancel-superseded does not fail when the CircleCI API rejects its token")
	}
	run := func(env ...string) (int, string) {
		cmd := exec.Command("sh", "-c", command)
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode(), stderr.String()
		} else if err != nil {
			t.Fatalf("run the cancel-superseded step: %v", err)
		}
		return 0, stderr.String()
	}
	if code, stderr := run("CIRCLE_BRANCH=develop"); code != 1 || !strings.Contains(stderr, "CIRCLECI_API_TOKEN is not set") {
		t.Errorf("on develop without a token the step exits %d, want 1 naming the variable; stderr: %s", code, stderr)
	}
	// Branches and tags the job has nothing to cancel on need no token.
	if code, stderr := run("CIRCLE_BRANCH=fix/something"); code != 0 {
		t.Errorf("on a topic branch the step exits %d, want 0; stderr: %s", code, stderr)
	}
	if code, stderr := run("CIRCLE_TAG=v1.0.0"); code != 0 {
		t.Errorf("on a tag the step exits %d, want 0; stderr: %s", code, stderr)
	}
}
