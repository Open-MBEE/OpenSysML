package workspace_test

import (
	"strings"
	"testing"

	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// replaced keeps the library-replaced notices of the findings.
func replaced(findings []checkws.Finding) []checkws.Finding {
	var out []checkws.Finding
	for _, f := range findings {
		if f.Diagnostic.Code == checkws.CodeLibraryReplaced {
			out = append(out, f)
		}
	}
	return out
}

// A workspace package of a library package's name is one notice on its name, saying how the
// file's text compares with the library file's; a package of its own name is none.
func TestReplacedLibrariesReportsAPackageOfALibraryName(t *testing.T) {
	ws := model.NewWorkspace()
	lib := ws.LibraryDocument(scalarValues)
	if lib == nil {
		t.Fatalf("%s not bundled", scalarValues)
	}
	ws.Open("/ws/own.sysml", []byte("package Own { part def ScalarValues; }"), 1)
	if got := ws.WorkspaceFindings(); len(got) != 0 {
		t.Fatalf("a package of its own name: %d findings, want none: %+v", len(got), got)
	}
	for _, tc := range []struct {
		name, path, text, compare string
		offset                    int
	}{
		{"unchanged copy standing in", "/ws/" + scalarValues, string(lib.Content), "is identical to", strings.Index(string(lib.Content), "ScalarValues")},
		{"edited copy standing in", "/ws/" + scalarValues, string(lib.Content) + "// edited\n", "differs from", strings.Index(string(lib.Content), "ScalarValues")},
		{"plain package", "/ws/mine.sysml", "package ScalarValues { attribute def Integer; }", "differs from", len("package ")},
	} {
		ws.Open(tc.path, []byte(tc.text), 1)
		got := replaced(ws.WorkspaceFindings())
		if len(got) != 1 || len(ws.WorkspaceFindings()) != 1 {
			t.Fatalf("%s: findings = %+v, want one notice", tc.name, ws.WorkspaceFindings())
		}
		f, d := got[0], got[0].Diagnostic
		if f.Document != tc.path || f.Library || d.Severity != diag.SeverityInfo || d.Source != checkws.Source {
			t.Errorf("%s: finding = %+v, want information from %s on %s", tc.name, f, checkws.Source, tc.path)
		}
		want := "package ScalarValues replaces the library package ScalarValues of " + scalarValues +
			": names resolve to the loaded package, and the library's is not read; the text of this file " + tc.compare + " that file's"
		if d.Message != want {
			t.Errorf("%s: message = %q, want %q", tc.name, d.Message, want)
		}
		if d.Span.Offset != tc.offset || d.Span.Len != len("ScalarValues") {
			t.Errorf("%s: span = %+v, want the package name at %d", tc.name, d.Span, tc.offset)
		}
		ws.Remove(tc.path)
		if got := ws.WorkspaceFindings(); len(got) != 0 {
			t.Fatalf("%s: after removing the file: %d findings, want none", tc.name, len(got))
		}
	}
}

// Digests compare as identical or different, and as unknown where one is not held.
func TestCompareDigests(t *testing.T) {
	for _, tc := range []struct {
		replacing, library string
		want               checkws.TextComparison
	}{
		{"a", "a", checkws.TextIdentical}, {"a", "b", checkws.TextDiffers},
		{"", "a", checkws.TextUnknown}, {"a", "", checkws.TextUnknown},
	} {
		if got := checkws.CompareDigests(tc.replacing, tc.library); got != tc.want {
			t.Errorf("CompareDigests(%q, %q) = %v, want %v", tc.replacing, tc.library, got, tc.want)
		}
	}
}
