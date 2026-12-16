package repl

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAFileGuardIsAskedAboutEveryFileLoadedOrSaved(t *testing.T) {
	dir := t.TempDir()
	model := filepath.Join(dir, "model.sysml")
	if err := os.WriteFile(model, []byte("package M { part def P; }"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused by the guard")
	var asked []string
	s := NewSession()
	s.SetFileGuard(func(path string, exempt []string) error {
		asked = append(asked, path)
		if len(exempt) != 0 {
			t.Errorf("the guard was handed exempt directories %v for %s with no library roots set", exempt, path)
		}
		if strings.HasSuffix(path, "model.sysml") || strings.HasSuffix(path, "out.sysml") {
			return refused
		}
		return nil
	})
	if _, err := s.LoadPathsReport([]string{dir}); !errors.Is(err, refused) {
		t.Errorf("loading a directory holding a refused file = %v; want the guard's refusal", err)
	}
	if _, err := s.LoadFile(model); !errors.Is(err, refused) {
		t.Errorf("loading a refused file = %v; want the guard's refusal", err)
	}
	s.Submit("package S { part def Q; }")
	lines, written, _ := s.Save(filepath.Join(dir, "out.sysml"))
	if written || len(lines) == 0 || !strings.Contains(lines[0], "refused by the guard") {
		t.Errorf("saving to a refused path = %v, %v; want the refusal and no write", lines, written)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.sysml")); !os.IsNotExist(err) {
		t.Errorf("a refused save wrote the file: %v", err)
	}
	if len(asked) < 3 {
		t.Errorf("the guard was asked %d times (%v); want every file", len(asked), asked)
	}
	s.SetFileGuard(nil)
	if _, err := s.LoadFile(model); err != nil {
		t.Errorf("with the guard lifted the load failed: %v", err)
	}
}

func TestTheFileGuardCoversImportsDependenciesAndLibraries(t *testing.T) {
	dir, lib := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "main.sysml"), "package Main { import Beside::*; part def P; }")
	write(filepath.Join(dir, "beside.sysml"), "package Beside { part def B; }")
	write(filepath.Join(lib, "lib.sysml"), "package Lib { part def L; }")
	write(filepath.Join(dir, "rows.csv"), "name\nx\n")

	type question struct {
		path   string
		exempt []string
	}
	var asked []question
	guard := func(path string, exempt []string) error {
		asked = append(asked, question{path, exempt})
		if strings.HasSuffix(path, "beside.sysml") || strings.HasSuffix(path, "rows.csv") {
			return errors.New("refused by the guard")
		}
		return nil
	}
	s := NewSession()
	s.SetLibraryRoots([]string{lib})
	s.SetFileGuard(guard)

	// The dependency found beside the named file is asked about before it is read, and left out when refused.
	if _, err := s.LoadPathsReport([]string{filepath.Join(dir, "main.sysml")}); err != nil {
		t.Fatalf("loading main.sysml = %v", err)
	}
	if !slices.ContainsFunc(asked, func(q question) bool { return strings.HasSuffix(q.path, "beside.sysml") }) {
		t.Errorf("the guard was not asked about the dependency; asked %v", asked)
	}
	if _, err := s.EvalExpr("Beside::B"); err == nil {
		t.Error("the refused dependency was loaded")
	}

	// A load hands the guard the library roots as exempt, so an installed
	// project outside the workspace can be read; a save hands it none.
	asked = nil
	if _, err := s.LoadPathsReport([]string{filepath.Join(lib, "lib.sysml")}); err != nil {
		t.Errorf("loading a library file = %v", err)
	}
	if len(asked) == 0 || !slices.Equal(asked[0].exempt, []string{lib}) {
		t.Errorf("the guard was asked %v about a library file; want the library root passed as exempt", asked)
	}
	asked = nil
	s.Save(filepath.Join(dir, "saved.sysml"))
	if len(asked) != 1 || asked[0].exempt != nil {
		t.Errorf("the guard was asked %v about a save; want the one file with nothing exempt", asked)
	}

	// %import reads its data and mapping files through the guard too.
	if v := s.importData(filepath.Join(dir, "rows.csv"), ImportOptions{}); v.Status != VerdictFails || len(v.Lines) == 0 || !strings.Contains(v.Lines[0], "refused by the guard") {
		t.Errorf("%%import of a refused file = %+v; want the guard's refusal", v)
	}
}

// A replay schedule's witness file is put to the guard before it is read, so a
// refused one is neither followed nor quoted in the error.
func TestTheFileGuardCoversAReplaySchedulesWitness(t *testing.T) {
	witness := filepath.Join(t.TempDir(), "witness.txt")
	if err := os.WriteFile(witness, []byte("not a choice line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var asked []string
	s := NewSession()
	was := s.Schedule()
	s.SetFileGuard(func(path string, _ []string) error {
		asked = append(asked, path)
		return errors.New("refused by the guard")
	})
	for _, line := range []string{"%replay " + witness, "%schedule replay:" + witness} {
		out := run(t, s, line)
		if !strings.Contains(out, "refused by the guard") || strings.Contains(out, "not a choice line") {
			t.Errorf("%s = %s; want the guard's refusal and nothing of the file", line, out)
		}
	}
	if _, err := s.ParseSchedule("replay:" + witness); err == nil || !strings.Contains(err.Error(), "refused by the guard") {
		t.Errorf("ParseSchedule of a refused witness = %v; want the guard's refusal", err)
	}
	if !slices.Equal(asked, []string{witness, witness, witness}) {
		t.Errorf("the guard was asked about %v; want the witness each time", asked)
	}
	if s.Schedule() != was {
		t.Errorf("a refused replay left the schedule %s; want %s", s.Schedule(), was)
	}
	if _, err := s.ParseSchedule("seed:7"); err != nil || len(asked) != 3 {
		t.Errorf("a schedule naming no file = %v, guard asked %d times; want it parsed unasked", err, len(asked))
	}
}
