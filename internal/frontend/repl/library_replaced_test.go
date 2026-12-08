package repl

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

const bundledQVTSView = "OpenSysML Libraries/QVTSView.sysml"

// developmentCopy is the bundled library file's text with one more definition, DevOnly.
func developmentCopy(t *testing.T, s *Session, library string) string {
	t.Helper()
	doc := s.ws.LibraryDocument(library)
	if doc == nil {
		t.Fatalf("the library holds no %s", library)
	}
	text := string(doc.Content)
	end := strings.LastIndex(text, "}")
	return text[:end] + "    part def DevOnly;\n" + text[end:]
}

// replacedNotices keeps the library-replaced notices of the session's diagnostics.
func replacedNotices(s *Session) []Diagnostic {
	var out []Diagnostic
	for _, d := range s.LocatedDiagnostics() {
		if d.Code == checkws.CodeLibraryReplaced {
			out = append(out, d)
		}
	}
	return out
}

// A loaded root package of a bundled library package's name is the one a query names, as it
// is the one an import resolves to: a development copy, an unchanged copy and a plain package.
func TestQueryNamesTheLoadedPackageOfABundledLibraryName(t *testing.T) {
	for _, tc := range []struct {
		name    string
		loaded  func(t *testing.T, s *Session) string
		model   string
		one     []string // the names a query answers one row for
		none    []string // the names the loaded package brings no element under
		compare string
	}{
		{"development copy",
			func(t *testing.T, s *Session) string { return developmentCopy(t, s, bundledQVTSView) },
			"package M { private import QVTSView::*; part d : DevOnly; }",
			[]string{"QVTSView", "QVTSView::Outcome", "QVTSView::QueryResult", "QVTSView::DevOnly"}, nil,
			"differs from"},
		{"unchanged copy",
			func(t *testing.T, s *Session) string { return string(s.ws.LibraryDocument(bundledQVTSView).Content) },
			"package M { private import QVTSView::*; }",
			[]string{"QVTSView", "QVTSView::Outcome", "QVTSView::QueryResult"}, []string{"QVTSView::DevOnly"},
			"is identical to"},
		{"plain package",
			func(*testing.T, *Session) string { return "package ScalarValues { attribute def Integer; }\n" },
			"package M { attribute n : ScalarValues::Integer; }",
			[]string{"ScalarValues", "ScalarValues::Integer"}, []string{"ScalarValues::Real"},
			"differs from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			dir := t.TempDir()
			loaded := writeFile(t, filepath.Join(dir, "loaded.sysml"), tc.loaded(t, s))
			for _, path := range []string{loaded, writeFile(t, filepath.Join(dir, "m.sysml"), tc.model)} {
				if _, err := s.LoadFile(path); err != nil {
					t.Fatal(err)
				}
			}
			if s.HasErrors() {
				t.Fatalf("the model does not validate:\n%s", strings.Join(s.DiagnosticLines(), "\n"))
			}
			for _, name := range tc.one {
				got := run(t, s, `%run-query inline Named(qualifiedName = "`+name+`")`)
				wants(t, got, "returned 1 row", "Row 1: "+name)
			}
			for _, name := range tc.none {
				out, _, err := s.RunMeta(`%run-query inline Named(qualifiedName = "` + name + `")`)
				got := strings.Join(out, "\n")
				if err != nil {
					got += "\n" + err.Error()
				}
				if !strings.Contains(got, "names no element") {
					t.Errorf("%s: want the query to name no element, got:\n%s", name, got)
				}
			}
			notices := replacedNotices(s)
			if len(notices) != 1 {
				t.Fatalf("%d library-replaced notices, want 1: %+v", len(notices), notices)
			}
			d := notices[0]
			if d.File != loaded || d.Line != 1 || d.Severity != diag.SeverityInfo.String() || d.Pass != checkws.Source {
				t.Errorf("notice = %+v, want workspace information on line 1 of %s", d, loaded)
			}
			if !strings.Contains(d.Message, "the text of this file "+tc.compare+" that file's") {
				t.Errorf("message = %q, want the text %s the library file's", d.Message, tc.compare)
			}
			if lines := strings.Join(s.DiagnosticLines(), "\n"); strings.Count(lines, "info[library-replaced]") != 1 {
				t.Errorf("diagnostic lines report the notice other than once:\n%s", lines)
			}
		})
	}
}

// Two loaded files declaring the package stay two declarations a query is ambiguous between.
func TestQueryStaysAmbiguousBetweenTwoLoadedPackagesOfALibraryName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second func(t *testing.T, s *Session) string
		ambiguous     []string
	}{
		{"two copies of the bundled file",
			func(t *testing.T, s *Session) string { return developmentCopy(t, s, bundledQVTSView) },
			func(t *testing.T, s *Session) string { return string(s.ws.LibraryDocument(bundledQVTSView).Content) },
			[]string{"QVTSView", "QVTSView::Outcome"}},
		{"two plain packages",
			func(*testing.T, *Session) string { return "package ScalarValues { attribute def Integer; }\n" },
			func(*testing.T, *Session) string { return "package ScalarValues { attribute def Integer; }\n" },
			[]string{"ScalarValues", "ScalarValues::Integer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			dir := t.TempDir()
			for name, text := range map[string]string{"a.sysml": tc.first(t, s), "b.sysml": tc.second(t, s)} {
				if _, err := s.LoadFile(writeFile(t, filepath.Join(dir, name), text)); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range tc.ambiguous {
				out, _, err := s.RunMeta(`%run-query inline Named(qualifiedName = "` + name + `")`)
				got := strings.Join(out, "\n")
				if err != nil {
					got += "\n" + err.Error()
				}
				if !strings.Contains(got, "names 2 elements") {
					t.Errorf("%s is not ambiguous:\n%s", name, got)
				}
			}
		})
	}
}

// The notice is information: it fails nothing in either conformance mode, and -quiet leaves it out.
func TestLibraryReplacedNoticeFailsNothingAndIsQuietable(t *testing.T) {
	for _, strict := range []bool{false, true} {
		s := NewSession()
		if strict {
			meta(t, s, "%strict on")
		}
		path := writeFile(t, filepath.Join(t.TempDir(), "QVTSView.sysml"), developmentCopy(t, s, bundledQVTSView))
		if _, err := s.LoadFile(path); err != nil {
			t.Fatal(err)
		}
		if s.HasErrors() || len(replacedNotices(s)) != 1 {
			t.Errorf("strict=%v: errors=%v, notices=%+v, want one notice and no error", strict, s.HasErrors(), replacedNotices(s))
		}
		s.SetVerbosity(VerbosityQuiet)
		if lines := strings.Join(s.DiagnosticLines(), "\n"); strings.Contains(lines, "library-replaced") {
			t.Errorf("strict=%v: a quiet session reports the notice:\n%s", strict, lines)
		}
	}
}

// A dependency of a project a pattern matches is exempt as one of a named project is; the
// project's own file of a library package's name is still reported.
func TestReplacementByADependencyOfAProjectAPatternMatchesIsNotReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		path func(dir string) string
	}{
		{"named", func(dir string) string { return filepath.Join(dir, "app") }},
		{"pattern", func(dir string) string { return filepath.Join(dir, "a*") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			dir := t.TempDir()
			app := filepath.Join(dir, "app")
			writeFile(t, filepath.Join(app, ".project.json"), `{"name": "App", "version": "1.0.0", "usage": [{"resource": "pkg:sysand/acme/views"}]}`)
			own := writeFile(t, filepath.Join(app, "scalars.sysml"), "package ScalarValues { attribute def Integer; }\n")
			writeFile(t, filepath.Join(app, ".sysand", "lib", "views", ".project.json"), `{"name": "Views", "publisher": "acme", "version": "1.0.0"}`)
			used := writeFile(t, filepath.Join(app, ".sysand", "lib", "views", "QVTSView.sysml"), string(s.ws.LibraryDocument(bundledQVTSView).Content))
			if _, err := s.LoadPaths([]string{tc.path(dir)}); err != nil {
				t.Fatal(err)
			}
			if files := s.Files(); !slices.Contains(files, used) || !slices.Contains(files, own) {
				t.Fatalf("files = %v, want the project's and its dependency's", files)
			}
			notices := replacedNotices(s)
			if len(notices) != 1 || notices[0].File != own {
				t.Errorf("library-replaced notices = %+v, want one, on %s", notices, own)
			}
		})
	}
}

// The exemption follows the files a load reads, not the entry point that read them: the files
// `sysml -validate` loads once expanded, and a dependency's file named with none of its user's.
func TestReplacementByADependencyIsNotReportedHoweverItIsLoaded(t *testing.T) {
	for _, tc := range []struct {
		name string
		load func(s *Session, own, used string) error
		want int
	}{
		{"expanded files", func(s *Session, own, used string) error {
			paths, err := s.ExpandPaths([]string{filepath.Dir(own)})
			if err != nil {
				return err
			}
			_, err = s.LoadFilesSummary(paths)
			return err
		}, 1},
		{"one file", func(s *Session, own, used string) error {
			_, err := s.LoadFile(own)
			if err == nil {
				_, err = s.LoadFile(used)
			}
			return err
		}, 1},
		{"the dependency alone", func(s *Session, own, used string) error {
			_, err := s.LoadFilesSummary([]string{used})
			return err
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			app := filepath.Join(t.TempDir(), "app")
			writeFile(t, filepath.Join(app, ".project.json"), `{"name": "App", "version": "1.0.0", "usage": [{"resource": "pkg:sysand/acme/views"}]}`)
			own := writeFile(t, filepath.Join(app, "scalars.sysml"), "package ScalarValues { attribute def Integer; }\n")
			writeFile(t, filepath.Join(app, ".sysand", "lib", "views", ".project.json"), `{"name": "Views", "publisher": "acme", "version": "1.0.0"}`)
			used := writeFile(t, filepath.Join(app, ".sysand", "lib", "views", "QVTSView.sysml"), string(s.ws.LibraryDocument(bundledQVTSView).Content))
			if err := tc.load(s, own, used); err != nil {
				t.Fatal(err)
			}
			if files := s.Files(); !slices.Contains(files, used) {
				t.Fatalf("files = %v, want the dependency's", files)
			}
			notices := replacedNotices(s)
			if len(notices) != tc.want || (tc.want == 1 && notices[0].File != own) {
				t.Errorf("library-replaced notices = %+v, want %d, none on %s", notices, tc.want, used)
			}
		})
	}
}

// A member of a loaded copy of a bundled library file is read by the name a public import
// of the package gives it in another package, by a query and by %print alike.
func TestNameImportedFromTheLoadedPackageOfABundledLibraryNameIsRead(t *testing.T) {
	s := NewSession()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"QVTSView.sysml": developmentCopy(t, s, bundledQVTSView),
		"u.sysml":        "package U { public import QVTSView::*; part d : DevOnly; }",
		"ctl.sysml":      "package Ctl { part def Thing; } package V { public import Ctl::*; part t : Thing; }",
	} {
		if _, err := s.LoadFile(writeFile(t, filepath.Join(dir, name), text)); err != nil {
			t.Fatal(err)
		}
	}
	if s.HasErrors() {
		t.Fatalf("the model does not validate:\n%s", strings.Join(s.DiagnosticLines(), "\n"))
	}
	for name, declared := range map[string]string{"U::DevOnly": "QVTSView::DevOnly", "U::Outcome": "QVTSView::Outcome", "V::Thing": "Ctl::Thing"} {
		wants(t, run(t, s, `%run-query inline Named(qualifiedName = "`+name+`")`), "returned 1 row", "Row 1: "+declared)
	}
	wants(t, run(t, s, "%print U::DevOnly"), "part def DevOnly")
	wants(t, run(t, s, "%print V::Thing"), "part def Thing")
}
