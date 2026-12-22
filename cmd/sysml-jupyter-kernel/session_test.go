package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/privatedir"
)

// The kernel resolves a cell's unresolved imports against its working
// directory, which Jupyter sets to the notebook's directory when it starts the
// kernel.
func TestTheSessionIsRootedAtTheWorkingDirectory(t *testing.T) {
	sess, err := newSession(build())
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.WorkspaceRoot(); got != cwd {
		t.Errorf("WorkspaceRoot() = %q, want the working directory %q", got, cwd)
	}
}

// External tool manifests named by OPENSYSML_TOOLS join the kernel's engine
// registry, and an unreadable manifest fails session startup, matching sysml.
func TestTheSessionLoadsEnginesFromEnv(t *testing.T) {
	dir := privatedir.New(t)
	entry := analysis.ToolEntry{
		ToolName:   "JupyterTool",
		Version:    "1",
		Executable: filepath.Join(dir, "tool"),
		Variables:  []string{"x"},
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tool"+analysis.ManifestExt), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(analysis.ToolsEnv, dir)

	sess, err := newSession(build())
	if err != nil {
		t.Fatal(err)
	}
	lines, _, err := sess.RunMeta("%engines")
	if err != nil {
		t.Fatal(err)
	}
	want := analysis.ToolEngineName("JupyterTool")
	if !strings.Contains(strings.Join(lines, "\n"), want) {
		t.Errorf("%%engines = %q, want %q from %s", lines, want, analysis.ToolsEnv)
	}

	t.Setenv(analysis.ToolsEnv, filepath.Join(dir, "missing"))
	if _, err := newSession(build()); !errors.Is(err, analysis.ErrManifest) {
		t.Errorf("newSession over a missing manifest = %v, want %v", err, analysis.ErrManifest)
	}
}
