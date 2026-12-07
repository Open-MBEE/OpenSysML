package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A loaded copy of a bundled library file with one more definition is the package imports and
// queries read alike, and is reported as replacing the bundled one, its text differing.
func TestRunQueryNamesALoadedPackageOfABundledLibraryName(t *testing.T) {
	binary := buildCLI(t)
	bundled, err := os.ReadFile(filepath.Join("..", "..", "internal", "workspace", "libs", "stdlib", "OpenSysML Libraries", "QVTSView.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(bundled)
	end := strings.LastIndex(text, "}")
	model := "package M {\n    private import DocumentQueries::*;\n    private import QVTSView::*;\n    part d : DevOnly;\n"
	names := map[string]string{"Root": "QVTSView", "Shared": "QVTSView::Outcome", "Result": "QVTSView::QueryResult", "Added": "QVTSView::DevOnly"}
	for query, name := range names {
		model += "    calc def " + query + " :> Query { Named(qualifiedName = \"" + name + "\") }\n"
	}
	files := map[string]string{"QVTSView.sysml": text[:end] + "    part def DevOnly;\n" + text[end:], "m.sysml": model + "}\n"}
	const notice = "info[library-replaced]: package QVTSView replaces the library package QVTSView of OpenSysML Libraries/QVTSView.sysml"
	for query, name := range names {
		got := checkFiles(t, binary, files, "-run-query", "M::"+query)
		wantReport(t, got, 0, "Query M::"+query+" returned 1 row", "Row 1: "+name, notice, "the text of this file differs from that file's")
		if n := strings.Count(got.output(), "library-replaced"); n != 1 {
			t.Errorf("%s: the notice is reported %d times, want once:\n%s", query, n, got.output())
		}
	}
	// The notice is information: no mode fails on it, and -quiet leaves it out.
	for _, args := range [][]string{{"-validate"}, {"-strict", "-validate"}, {"-warnings-as-errors", "-validate"}} {
		wantReport(t, checkFiles(t, binary, files, args...), 0, notice, "no errors")
	}
	wantReport(t, checkFiles(t, binary, files, "-validate", "-json"), 0, `"code": "library-replaced"`, `"severity": "info"`, `"pass": "workspace"`)
	if got := checkFiles(t, binary, files, "-quiet", "-run-query", "M::Root"); got.status != 0 || strings.Contains(got.output(), "library-replaced") {
		t.Errorf("-quiet: exit status %d, want 0 and no notice:\n%s", got.status, got.output())
	}

	// The bundled text unchanged is reported identical, and brings no DevOnly.
	files = map[string]string{"QVTSView.sysml": text, "m.sysml": strings.Replace(model, "    part d : DevOnly;\n", "", 1) + "}\n"}
	wantReport(t, checkFiles(t, binary, files, "-run-query", "M::Shared"), 0, "Row 1: QVTSView::Outcome", notice, "the text of this file is identical to that file's")
	if got := checkFiles(t, binary, files, "-run-query", "M::Added"); got.status == 0 || !strings.Contains(got.output(), "names no element QVTSView::DevOnly") {
		t.Errorf("DevOnly of an unchanged copy: exit status %d, want a name no element carries:\n%s", got.status, got.output())
	}

	// A second loaded copy makes the name two declarations again.
	files["other.sysml"] = text
	if got := checkFiles(t, binary, files, "-run-query", "M::Shared"); got.status == 0 || !strings.Contains(got.output(), "names 2 elements QVTSView::Outcome") {
		t.Errorf("two loaded copies: exit status %d, want an ambiguous name:\n%s", got.status, got.output())
	}
}
