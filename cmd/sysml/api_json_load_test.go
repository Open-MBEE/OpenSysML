package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

func runValidatePath(t *testing.T, binary, path string) runOutcome {
	t.Helper()
	cmd := exec.Command(binary, "-validate", path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := runOutcome{stdout: stdout.String(), stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		result.status = exit.ExitCode()
	default:
		t.Fatalf("running -validate %s: %v\n%s", path, err, result.output())
	}
	return result
}

func apiJSONFixture(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "tests", "export", "testdata", "interchange", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateAPIJSONFiles(t *testing.T) {
	binary := buildCLI(t)

	flowEnds := runValidatePath(t, binary, apiJSONFixture(t, "flow_ends.toolkit.full.json"))
	if flowEnds.status != 0 || !strings.Contains(flowEnds.output(), "no errors") {
		t.Errorf("validating toolkit flow ends exited %d:\n%s", flowEnds.status, flowEnds.output())
	}

	library := runValidatePath(t, binary, apiJSONFixture(t, "library_identity.toolkit.full.json"))
	if library.status != 0 || !strings.Contains(library.output(), "warning: the library element") {
		t.Errorf("validating toolkit library identities exited %d:\n%s", library.status, library.output())
	}
}

func TestValidateUnconvertibleAPIJSONNamesFile(t *testing.T) {
	binary := buildCLI(t)
	path := apiJSONFixture(t, "library_unmatched.toolkit.full.json")

	result := runValidatePath(t, binary, path)
	if result.status == 0 || !strings.Contains(result.output(), path) {
		t.Fatalf("failed conversion did not name %s (exit %d):\n%s", path, result.status, result.output())
	}
}

func TestSessionLoadsAPIJSONFiles(t *testing.T) {
	session := newSession()
	report, err := session.LoadPathsReport([]string{apiJSONFixture(t, "library_identity.toolkit.full.json")})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors || len(report.Declared) == 0 {
		t.Fatalf("converted API JSON did not load cleanly: %+v", report)
	}
	if !strings.Contains(strings.Join(report.Found, "\n"), "warning: the library element") {
		t.Fatalf("load report omitted the conversion warning: %v", report.Found)
	}
}

// A Turtle file loads as the notation of its model, in the grammar the graph records.
func TestSessionLoadsTurtleFiles(t *testing.T) {
	for name, notation := range map[string]string{
		"m.sysml": "package P { part def A; part a : A; }\n",
		"m.kerml": "package P { class C; feature f : C; }\n",
	} {
		turtle, err := convert.Convert(name, []byte(notation), convert.FormatSysML, convert.FormatTurtle)
		if err != nil {
			t.Fatalf("%s to ttl: %v", name, err)
		}
		for _, file := range []string{"model.ttl", "model.turtle"} {
			path := filepath.Join(t.TempDir(), file)
			if err := os.WriteFile(path, turtle, 0o600); err != nil {
				t.Fatal(err)
			}
			report, err := newSession().LoadPathsReport([]string{path})
			if err != nil {
				t.Fatalf("%s as %s: %v", name, file, err)
			}
			if report.Errors || len(report.Declared) == 0 {
				t.Errorf("%s as %s did not load cleanly: %+v", name, file, report)
			}
		}
	}
}
