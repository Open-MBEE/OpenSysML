package grpc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
)

// TestVerifyQuestionsWithoutABackendAreUndecided: with no solver a solver question
// is undecided naming why, never false; `evaluate` needs no solver and still answers.
func TestVerifyQuestionsWithoutABackendAreUndecided(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(solve.SolverEnv, "")
	srv := mustNewService(t, 10)
	hash := mustSymbolicModel(t, srv)
	for _, question := range []string{"holds", "satisfiable"} {
		resp := verifyQuestion(t, srv, hash, "P::lemma", question, "", "")
		v := resp.Verdict
		if v.Status != statusUndecided || v.Holds || v.Error == "" || len(v.Witness) != 0 {
			t.Errorf("%s without a backend is status=%q holds=%v error=%q witness=%v, want undecided with a reason", question, v.Status, v.Holds, v.Error, v.Witness)
		}
		if !strings.Contains(v.Error, "no SMT solver found") {
			t.Errorf("%s without a backend says %q, want the absent solver named", question, v.Error)
		}
	}
	evaluated := mustVerifyModel(t, srv, verifyModelSource, "verify-evaluate-no-backend")
	if resp := verifyQuestion(t, srv, evaluated, "Demo::Vehicle::massPositive", "", "Demo::sedan", ""); !resp.Verdict.Holds {
		t.Errorf("evaluate without a backend is %q, want holds", resp.Verdict.Status)
	}
}

// TestVerifyQuestionsUnknownIsUndecided: a backend answering `unknown` proves
// nothing and refutes nothing, so both questions stay undecided.
func TestVerifyQuestionsUnknownIsUndecided(t *testing.T) {
	script := filepath.Join(t.TempDir(), "undecided")
	fake := "#!/bin/sh\nprintf 'unknown\\n(:reason-unknown \"incomplete\")\\n'\nwhile read -r line; do :; done\n"
	if err := os.WriteFile(script, []byte(fake), 0o700); err != nil { // #nosec G306 -- a test's own executable
		t.Fatalf("write fake solver: %v", err)
	}
	t.Setenv(solve.SolverEnv, script)
	srv := mustNewService(t, 10)
	hash := mustSymbolicModel(t, srv)
	for _, question := range []string{"holds", "satisfiable"} {
		v := verifyQuestion(t, srv, hash, "P::lemma", question, "", "").Verdict
		if v.Status != statusUndecided || v.Holds || len(v.Witness) != 0 {
			t.Errorf("%s over an undecided backend is status=%q holds=%v witness=%v, want undecided", question, v.Status, v.Holds, v.Witness)
		}
		if !strings.Contains(v.Error, "incomplete") {
			t.Errorf("%s over an undecided backend says %q, want the solver's reason", question, v.Error)
		}
	}
}
