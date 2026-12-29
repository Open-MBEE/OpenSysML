package main

import (
	"fmt"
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
	// An operation switched off or given empty asks for nothing, so it is no second one.
	for _, args := range [][]string{
		{"-metamodel-table", "-bundle="},
		{"-metamodel-table", "-unbundle=", "-compile=", "-import="},
		{"-metaclass-graph", "-list=", "-list-kind=", "-list-form="},
		{"-html-default-css", "-sync-diff=", "-sync-apply="},
		{"-html-default-css", "-convert=", "-migrate=", "-render=", "-render-all="},
		{"-metamodel-table", "-render-document=", "-render-documents=", "-compare-results="},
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
	project := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".project.json": `{"name": "p", "version": "1.0.0", "usage": []}`,
		".meta.json":    `{"index": {}, "created": "2026-01-01T00:00:00Z"}`,
	} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, args := range [][]string{
		{"-fix=false", "-html-default-css=false", "-metaclass-graph=false", "-metamodel-table=false"},
		{"-list=", "-list-kind=", "-list-form=", "-sync-diff=", "-sync-apply="},
		{"-compile=", "-import=", "-unbundle="},
		{"-convert=", "-migrate=", "-render=", "-render-all=", "-render-document=", "-render-documents="},
	} {
		archive := filepath.Join(t.TempDir(), fmt.Sprintf("p%d.kpar", i))
		cmd := exec.Command(binary, append([]string{"-bundle", project, "-o", archive}, args...)...)
		cmd.Dir = dir
		run := runCommand(t, cmd)
		if _, err := os.Stat(archive); run.status != 0 || err != nil {
			t.Errorf("sysml -bundle %v = status %d, archive %v: %s", args, run.status, err, run.stderr)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("a refused run wrote %v into %s (%v)", left, filepath.Base(dir), err)
	}
}
