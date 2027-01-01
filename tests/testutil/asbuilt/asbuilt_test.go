package asbuilt

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The as-built package is one text whatever the host builds for: a different
// operating system, architecture or tag set in the environment must not move it.
func TestListIsTheSameUnderAnyAmbientBuild(t *testing.T) {
	want, err := List("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range [][2]string{
		{"GOOS", "windows"},
		{"GOOS", "darwin"},
		{"GOARCH", "arm64"},
		{"CGO_ENABLED", "1"},
		{"GOFLAGS", "-tags=sysml_re,sysml_nosync,sysml_norewrite"},
	} {
		t.Run(env[0]+"="+env[1], func(t *testing.T) {
			t.Setenv(env[0], env[1])
			got, err := List("../../..")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(Render(got), Render(want)) {
				t.Errorf("the as-built package differs under %s=%s", env[0], env[1])
			}
		})
	}
}

// Flags saved with `go env -w` are read when GOFLAGS is empty, so emptying the
// variable does not keep saved tags out of the graph.
func TestListIgnoresSavedBuildTags(t *testing.T) {
	want, err := List("../../..")
	if err != nil {
		t.Fatal(err)
	}

	// The saved settings of this host stay, so the module cache is still found.
	out, err := exec.Command("go", "env", "GOENV").Output()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(strings.TrimSpace(string(out))) // #nosec G304 -- the Go environment file of this host
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(saved), "\n") {
		if line != "" && !strings.HasPrefix(line, "GOFLAGS=") {
			kept = append(kept, line)
		}
	}
	kept = append(kept, "GOFLAGS=-tags=sysml_re,sysml_nosync,sysml_norewrite", "")
	file := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(file, []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", file)
	t.Setenv("GOFLAGS", "")

	flags, err := exec.Command("go", "env", "GOFLAGS").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(flags), "sysml_nosync") {
		t.Fatalf("the saved flags were not read: GOFLAGS is %q", strings.TrimSpace(string(flags)))
	}

	got, err := List("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Render(got), Render(want)) {
		t.Error("the as-built package differs under build tags saved with `go env -w`")
	}
}
