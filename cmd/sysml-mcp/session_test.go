package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/privatedir"
)

// External tool manifests named by OPENSYSML_TOOLS join a session's engine registry, one inside the
// served workspace is refused, and an unreadable one fails the session, matching sysml.
func TestASessionLoadsEnginesFromEnv(t *testing.T) {
	dir := privatedir.New(t)
	data, err := json.Marshal(analysis.ToolEntry{
		ToolName:   "ServedTool",
		Version:    "1",
		Executable: filepath.Join(dir, "tool"),
		Variables:  []string{"x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tool"+analysis.ManifestExt), data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(analysis.ToolsEnv, dir)

	cache, err := libs.OpenRecordCache(true)
	if err != nil {
		t.Fatal(err)
	}
	open := func(root string) (string, error) {
		sess, err := sessionFactory(root, build(), cache, io.Discard)()
		if err != nil {
			return "", err
		}
		lines, _, err := sess.RunMeta("%engines")
		return strings.Join(lines, "\n"), err
	}
	engines, err := open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if want := analysis.ToolEngineName("ServedTool"); !strings.Contains(engines, want) {
		t.Errorf("%%engines = %q, want %q from %s", engines, want, analysis.ToolsEnv)
	}
	if _, err := open(dir); !errors.Is(err, analysis.ErrManifest) {
		t.Errorf("a session over the manifests' own directory = %v, want %v", err, analysis.ErrManifest)
	}
	t.Setenv(analysis.ToolsEnv, filepath.Join(dir, "missing"))
	if _, err := open(t.TempDir()); !errors.Is(err, analysis.ErrManifest) {
		t.Errorf("a session over a missing manifest = %v, want %v", err, analysis.ErrManifest)
	}
}
