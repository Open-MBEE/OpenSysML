package hygiene

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// A merge-queue Go shard whose runner died is run once more before Build and test decides
// (.github/workflows/pr.yml: go-lost-runners names the shards, go-tests-retry runs them). These tests
// hold the three jobs to that: the retry is the first run's steps on the first run's runner, it starts
// only on the shards the reading named, and Build and test takes it in place of a failed go-tests only
// when the reading said every failure was a lost runner and every retried shard passed.

func TestPRWorkflowRetriesTheGoStepsUnchanged(t *testing.T) {
	workflow, raw := loadPRWorkflow(t)
	first, ok := workflow.Jobs["go-tests"]
	if !ok {
		t.Fatal("pr.yml has no go-tests job")
	}
	retry, ok := workflow.Jobs["go-tests-retry"]
	if !ok {
		t.Fatal("pr.yml has no go-tests-retry job")
	}
	if len(first.Steps) == 0 || !reflect.DeepEqual(first.Steps, retry.Steps) {
		t.Error("pr.yml go-tests-retry does not run the steps of go-tests: a retried shard would prove something else")
	}
	if !strings.Contains(raw, "steps: *go_test_steps") {
		t.Error("pr.yml go-tests-retry does not alias the steps of go-tests, so the two can drift")
	}
	if retry.If != "always() && needs.go-lost-runners.outputs.recoverable == 'true'" {
		t.Errorf("pr.yml go-tests-retry if = %q, want it to start only on a recoverable reading", retry.If)
	}
	var needs []string
	if err := retry.Needs.Decode(&needs); err != nil {
		t.Fatalf("decode pr.yml go-tests-retry needs: %v", err)
	}
	if !reflect.DeepEqual(needs, []string{"changes", "go-tests", "go-lost-runners"}) {
		t.Errorf("pr.yml go-tests-retry needs = %v, want changes (the tier), go-tests and go-lost-runners", needs)
	}
	for _, want := range []string{
		"shard: ${{ fromJSON(needs.go-lost-runners.outputs.shards) }}",
		"tests (${{ matrix.shard }}) retry\n",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("pr.yml go-tests-retry lacks %q", want)
		}
	}
	runner := "    runs-on: ${{ github.event_name == 'merge_group' && vars.QUEUE_RUNNER && "
	if strings.Count(raw, runner) != 2 {
		t.Error("pr.yml go-tests and go-tests-retry do not both pick the queue's runner")
	}
}

func TestPRWorkflowReadsLostRunnersOnlyForAFailedQueueBuild(t *testing.T) {
	workflow, _ := loadPRWorkflow(t)
	job, ok := workflow.Jobs["go-lost-runners"]
	if !ok {
		t.Fatal("pr.yml has no go-lost-runners job")
	}
	if job.If != "always() && github.event_name == 'merge_group' && needs.go-tests.result == 'failure'" {
		t.Errorf("pr.yml go-lost-runners if = %q, want a merge-queue build whose Go shards failed", job.If)
	}
	want := map[string]string{"contents": "read", "actions": "read", "checks": "read"}
	if !reflect.DeepEqual(job.Permissions, want) {
		t.Errorf("pr.yml go-lost-runners permissions = %v, want %v (the run's jobs and their annotations)", job.Permissions, want)
	}
	for output, step := range map[string]string{"recoverable": "steps.lost.outputs.recoverable", "shards": "steps.lost.outputs.shards"} {
		if !strings.Contains(job.Outputs[output], step) {
			t.Errorf("pr.yml go-lost-runners output %s = %q, want %s", output, job.Outputs[output], step)
		}
	}
	read := prWorkflowStep(t, workflow, "go-lost-runners", "Name the shards that lost their runner")
	for _, want := range []string{"set -o pipefail", "scripts/ci-lost-runner-shards.py", `--attempt "$RUN_ATTEMPT"`, `tee -a "$GITHUB_OUTPUT"`} {
		if !strings.Contains(read.Run, want) {
			t.Errorf("pr.yml Name the shards that lost their runner = %q lacks %s", read.Run, want)
		}
	}
	if read.ID != "lost" {
		t.Errorf("pr.yml Name the shards that lost their runner id = %q, want lost", read.ID)
	}
}

func TestPRWorkflowBuildAndTestAcceptsOnlyAPassedRetry(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not on PATH")
	}
	workflow, _ := loadPRWorkflow(t)
	var needs []string
	aggregate := workflow.Jobs["build-and-test"]
	if err := aggregate.Needs.Decode(&needs); err != nil {
		t.Fatalf("decode pr.yml build-and-test needs: %v", err)
	}
	for _, want := range []string{"go-tests", "go-lost-runners", "go-tests-retry"} {
		found := false
		for _, need := range needs {
			found = found || need == want
		}
		if !found {
			t.Errorf("pr.yml build-and-test does not need %s, so it can decide before the retry has", want)
		}
	}
	verify := prWorkflowStep(t, workflow, "build-and-test", "Verify required checks")
	for env, want := range map[string]string{
		"GO_TESTS_RESULT":             "needs.go-tests.result",
		"GO_LOST_RUNNERS_RECOVERABLE": "needs.go-lost-runners.outputs.recoverable",
		"GO_TESTS_RETRY_RESULT":       "needs.go-tests-retry.result",
	} {
		if !strings.Contains(verify.Env[env], want) {
			t.Errorf("pr.yml Verify required checks %s = %q, want %s", env, verify.Env[env], want)
		}
	}
	for _, tc := range []struct {
		name                      string
		first, recoverable, retry string
		pass                      bool
	}{
		{"every shard passed", "success", "", "skipped", true},
		{"no Go change", "skipped", "", "skipped", true},
		{"lost runners, retry passed", "failure", "true", "success", true},
		{"lost runners, retry failed", "failure", "true", "failure", false},
		{"lost runners, retry cancelled", "failure", "true", "cancelled", false},
		{"lost runners, retry skipped", "failure", "true", "skipped", false},
		{"real failure", "failure", "false", "skipped", false},
		{"real failure, stray retry pass", "failure", "false", "success", false},
		{"reading failed", "failure", "", "skipped", false},
		{"shards cancelled", "cancelled", "", "skipped", false},
		{"shards cancelled, stray retry pass", "cancelled", "", "success", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := os.Environ()
			for name := range verify.Env {
				env = append(env, name+"=success")
			}
			env = append(env, "GO_TESTS_RESULT="+tc.first, "GO_LOST_RUNNERS_RECOVERABLE="+tc.recoverable, "GO_TESTS_RETRY_RESULT="+tc.retry)
			cmd := exec.Command(bash, "-e", "-o", "pipefail", "-c", verify.Run)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if passed := err == nil; passed != tc.pass {
				t.Errorf("Verify required checks passed = %v, want %v\n%s", passed, tc.pass, out)
			}
		})
	}
}
