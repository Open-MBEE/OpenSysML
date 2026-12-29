package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWholeRunModesRefuseAnotherOperation pins that a mode which is the whole run
// refuses a second operation rather than doing its own and dropping the other.
func TestWholeRunModesRefuseAnotherOperation(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	const ownRun = "ask for it in its own run"
	const onTheirOwn = "run them on their own"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-html-default-css", "-bundle", dir}, ownRun},
		{[]string{"-html-default-css", "-unbundle", "p.kpar"}, ownRun},
		{[]string{"-html-default-css", "-compile", "P::F"}, ownRun},
		{[]string{"-html-default-css", "-import-diagram", "/nonexistent.drawio"}, ownRun},
		{[]string{"-html-default-css", "-import", "data.csv"}, ownRun},
		{[]string{"-html-default-css", "-fix"}, ownRun},
		{[]string{"-metamodel-table", "-compile", "P::F"}, ownRun},
		{[]string{"-metamodel-table", "-bundle", dir}, ownRun},
		{[]string{"-metaclass-graph", "-bundle", dir}, ownRun},
		{[]string{"-metaclass-graph", "-import-diagram", "view.drawio"}, ownRun},
		{[]string{"-bundle", dir, "-list", "views"}, onTheirOwn},
		{[]string{"-bundle", dir, "-compile", "P::F"}, onTheirOwn},
		{[]string{"-bundle", dir, "-render-all", "out"}, onTheirOwn},
		{[]string{"-bundle", dir, "-query", "P"}, onTheirOwn},
		{[]string{"-bundle", dir, "-graphs", "P"}, onTheirOwn},
		{[]string{"-unbundle", "p.kpar", "-import-diagram", "view.drawio"}, onTheirOwn},
		{[]string{"-unbundle", "p.kpar", "-render-documents", "out"}, onTheirOwn},
	} {
		if leftOut(tc.args...) {
			continue
		}
		cmd := exec.Command(binary, tc.args...)
		cmd.Dir = dir
		wantReport(t, runCommand(t, cmd), 2, tc.want)
	}
	// A boolean mode switched off asks for nothing, so it is no second operation.
	for _, args := range [][]string{
		{"-metamodel-table", "-html-default-css=false"},
		{"-metamodel-table", "-metaclass-graph=false", "-fix=false"},
		{"-html-default-css", "-metamodel-table=false"},
		{"-metaclass-graph", "-html-default-css=false"},
	} {
		if leftOut(args...) {
			continue
		}
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if run := runCommand(t, cmd); run.status != 0 || run.stdout == "" {
			t.Errorf("sysml %v = status %d, %d bytes: %s", args, run.status, len(run.stdout), run.stderr)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("a refused run wrote %v into %s (%v)", left, filepath.Base(dir), err)
	}
}
