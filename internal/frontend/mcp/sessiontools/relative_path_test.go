package sessiontools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// A command's relative path is the workspace root's file, whatever directory the server was started in.
func TestCommandsTakeRelativePathsFromTheWorkspaceRoot(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	t.Chdir(elsewhere)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "model.sysml"), "package InRoot { part def P; }")
	write(filepath.Join(elsewhere, "model.sysml"), "package Elsewhere { part def P; }")

	m := mustManager(t, root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	err := m.Use(context.Background(), local, "default", func(s *repl.Session) error {
		run := func(line string) string {
			t.Helper()
			lines, _, err := s.RunCommand(line)
			if err != nil {
				t.Errorf("%s: %v", line, err)
			}
			return strings.Join(lines, "\n")
		}
		run("%load model.sysml")
		if _, written, err := s.Save("out.sysml"); !written || err != nil {
			t.Errorf("save out.sysml: written %v, %v", written, err)
		}
		saved, err := os.ReadFile(filepath.Join(root, "out.sysml")) // #nosec G304 -- a file of this test
		if err != nil || !strings.Contains(string(saved), "InRoot") {
			t.Errorf("out.sysml under the root = %q, %v; want the root's model", saved, err)
		}
		if out := run("%check-witness witness"); strings.Contains(out, "error:") || !strings.Contains(out, filepath.Join(root, "witness")) {
			t.Errorf("%%check-witness witness = %q, want the root's directory", out)
		}
		if got := s.Complete("%load mod", len("%load mod")).Candidates; len(got) != 1 || got[0] != "model.sysml" {
			t.Errorf("completions of mod = %v, want the root's model.sysml", got)
		}
		if out := run("%check-witness ../witness"); !strings.Contains(out, "error:") {
			t.Errorf("%%check-witness ../witness = %q, want it refused", out)
		}
		if _, written, _ := s.Save("../out.sysml"); written {
			t.Error("save ../out.sysml left the workspace root")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(elsewhere)
	if err != nil || len(left) != 1 {
		t.Errorf("the working directory holds %v, %v; want it untouched", left, err)
	}
}

// A `..` after a link leaves the link's target, not the directory the link is in, so it is refused.
func TestARelativePathThroughALinkOutOfTheRootIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	inner := filepath.Join(outside, "inner")
	if err := os.Mkdir(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{outside, root} {
		if err := os.WriteFile(filepath.Join(dir, "model.sysml"), []byte("package M;"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(inner, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	m := mustManager(t, root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	if err := m.Guard("link/../model.sysml", nil); err == nil {
		t.Error("Guard passed a path that opens outside the root")
	}
	if err := m.Guard("model.sysml", nil); err != nil {
		t.Errorf("Guard refused the root's own file: %v", err)
	}
}

// A replay file or a witness directory called - is the root's, standard input being neither.
func TestADashIsAFileOfTheWorkspaceRootToAReplay(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	t.Chdir(elsewhere)
	if err := os.WriteFile(filepath.Join(elsewhere, "-"), []byte("secret of the working directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := mustManager(t, root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	err := m.Use(context.Background(), local, "default", func(s *repl.Session) error {
		if _, err := s.ParseSchedule("replay:-"); err == nil || !strings.Contains(err.Error(), filepath.Join(root, "-")) {
			t.Errorf("replay:- = %v, want the root's missing file named", err)
		}
		lines, _, err := s.RunCommand("%check-witness -")
		if out := strings.Join(lines, "\n"); err != nil || !strings.Contains(out, filepath.Join(root, "-")) {
			t.Errorf("%%check-witness - = %q, %v; want the root's directory", out, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Wildcards in the workspace root's own name are not a pattern; those below it still are.
func TestAGlobIsTakenBelowARootNamedLikeAPattern(t *testing.T) {
	root := filepath.Join(t.TempDir(), "[demo]")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package InRoot;"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := mustManager(t, root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	err := m.Use(context.Background(), local, "default", func(s *repl.Session) error {
		if files, err := s.ExpandPaths([]string{"*.sysml"}); err != nil || len(files) != 1 || files[0] != filepath.Join(root, "model.sysml") {
			t.Errorf("*.sysml = %v, %v; want the root's model.sysml", files, err)
		}
		if files, err := s.ExpandPaths([]string{"absent.sysml"}); err != nil || len(files) != 1 {
			t.Errorf("absent.sysml = %v, %v; want it kept for the load to report", files, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
