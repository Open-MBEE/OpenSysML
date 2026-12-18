package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBucketExample runs the bucket demo's commands: the model validates, the
// capacity assertion is violated as the volume is integrated past it, the plain
// run stops at that sample, and the lower-inflow control holds throughout.
func TestBucketExample(t *testing.T) {
	binary := buildCLI(t)
	source := filepath.Join("..", "..", "examples", "bucket-demo", "bucket.sysml")
	search := func(bucket string) []string {
		return []string{"-engine", "check", "-action", "BucketDemo::Bucket::fill BucketDemo::" + bucket,
			"-check-property", "BucketDemo::Bucket::fill::neverOverflows", source}
	}

	run := func(t *testing.T, wantExit int, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil {
			t.Fatalf("%v: %v", args, err)
		}
		if got := cmd.ProcessState.ExitCode(); got != wantExit {
			t.Fatalf("%v: exit %d, want %d\n%s", args, got, wantExit, output)
		}
		return string(output)
	}
	wantLines := func(t *testing.T, output string, lines ...string) {
		t.Helper()
		for _, want := range lines {
			if !strings.Contains(output, want) {
				t.Errorf("output is missing %q:\n%s", want, output)
			}
		}
	}

	t.Run("ValidatesAsDeclared", func(t *testing.T) {
		output := run(t, 0, "-validate", source)
		wantLines(t, output, "bucket.sysml: no errors")
	})

	t.Run("ViolatedPastTheCrossing", func(t *testing.T) {
		output := run(t, 1, search("bucket")...)
		wantLines(t, output,
			"✗ Action BucketDemo::Bucket::fill: violation (41 states, 40 moves, depth 40)",
			"violation: BucketDemo::Bucket::fill::neverOverflows is false after 15 moves (probability 1)",
			"stateSpace = ⟨11.919143723063272⟩ [L]",
			"standing: violated (witnessed: 41 states, 40 moves searched, checking assert constraint neverOverflows)")
	})

	t.Run("RunStopsAtTheViolatingSample", func(t *testing.T) {
		output := run(t, 2, "-instantiate", "BucketDemo::bucket",
			"-action", "BucketDemo::Bucket::fill BucketDemo::bucket", "-trace", source)
		wantLines(t, output,
			"[trace] state: fill t=7.0 x=⟨9.91470443779384⟩ [L]",
			"[trace] state: fill t=7.5 x=⟨10.15973260591562⟩ [L]",
			"execution failed: constraint neverOverflows: assertion evaluated to false")
		if strings.Contains(output, "t=8.0") {
			t.Errorf("the run went on past the violating sample:\n%s", output)
		}
	})

	t.Run("HoldsWithTheTapTurnedDown", func(t *testing.T) {
		output := run(t, 0, search("gentleBucket")...)
		wantLines(t, output,
			"✓ Action BucketDemo::Bucket::fill: no violation, exhaustive (41 states, 40 moves, depth 40)",
			"stateSpace = ⟨7.946095815375514⟩ [L]",
			"standing: holds (bounded over schedules: 41 states, 40 moves searched, checking assert constraint neverOverflows)")
	})
}
