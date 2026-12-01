package model

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// extensionModel uses notation the pinned grammars do not admit, in the two
// codes strict mode escalates.
const extensionModel = "package P { state def S { state idle; state on; choice evaluate; transition first idle then evaluate; transition first evaluate then on; } }"

func TestWorkspaceDefaultsToTheDefaultMode(t *testing.T) {
	ws := NewWorkspace()
	if ws.ConformanceMode() != diag.ConformanceDefault {
		t.Fatalf("mode = %v, want default", ws.ConformanceMode())
	}
	ws.Open("a.sysml", []byte(extensionModel), 1)
	for _, d := range ws.Diagnostics("a.sysml") {
		if d.Severity == diag.SeverityError {
			t.Fatalf("default mode must accept our notation, got %+v", d)
		}
	}
}

func TestWorkspaceStrictModeRejectsExtensionNotation(t *testing.T) {
	ws := NewWorkspace(WithConformanceMode(diag.ConformanceStrict))
	ws.Open("a.sysml", []byte(extensionModel), 1)
	var errs int
	for _, d := range ws.Diagnostics("a.sysml") {
		if d.Severity == diag.SeverityError && d.Code == passes.CodeNonstandardNotation {
			errs++
		}
	}
	if errs == 0 {
		t.Fatalf("strict mode reported no nonstandard-notation error: %+v", ws.Diagnostics("a.sysml"))
	}
}

// Changing the mode after diagnostics were served must re-analyse: a cached
// warning would answer the strict question with the default one's verdict.
func TestSetConformanceModeReanalyses(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(extensionModel), 1)
	if severities := conformanceSeverities(ws, "a.sysml"); severities[diag.SeverityError] != 0 {
		t.Fatalf("default mode errored: %+v", ws.Diagnostics("a.sysml"))
	}
	ws.SetConformanceMode(diag.ConformanceStrict)
	if conformanceSeverities(ws, "a.sysml")[diag.SeverityError] == 0 {
		t.Fatalf("after switching to strict: %+v", ws.Diagnostics("a.sysml"))
	}
	ws.SetConformanceMode(diag.ConformanceDefault)
	if conformanceSeverities(ws, "a.sysml")[diag.SeverityError] != 0 {
		t.Fatalf("after switching back to default: %+v", ws.Diagnostics("a.sysml"))
	}
}

func conformanceSeverities(ws *Workspace, name string) map[diag.Severity]int {
	out := map[diag.Severity]int{}
	for _, d := range ws.Diagnostics(name) {
		out[d.Severity]++
	}
	return out
}

// The strongest available guarantee that the option is additive: over every
// example the repository ships, a workspace told to use the default mode and one
// told nothing report identical diagnostics.
func TestDefaultModeIsUnchangedOverTheExamples(t *testing.T) {
	files := exampleFiles(t)
	if len(files) == 0 {
		t.Fatalf("no examples found under %s", examplesDir)
	}
	for _, rel := range files {
		content, err := os.ReadFile(filepath.Join(examplesDir, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		implicit := NewWorkspace()
		implicit.Open(rel, content, 1)
		named := NewWorkspace(WithConformanceMode(diag.ConformanceDefault))
		named.Open(rel, content, 1)
		want, got := implicit.Diagnostics(rel), named.Diagnostics(rel)
		if len(want) != len(got) {
			t.Fatalf("%s: %d diagnostic(s) with the option, %d without", rel, len(got), len(want))
		}
		for i := range want {
			if fmt.Sprintf("%+v", want[i]) != fmt.Sprintf("%+v", got[i]) {
				t.Errorf("%s: diagnostic %d differs: %+v vs %+v", rel, i, want[i], got[i])
			}
		}
	}
}

// A document held as its record stores one mode's diagnostics; switching the
// mode hydrates it, so the new mode is answered from its tree both ways.
func TestSetConformanceModeHydratesRecordedDocuments(t *testing.T) {
	for _, from := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
		to := diag.ConformanceModeOf(!from.IsStrict())
		t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
			cache, err := libs.NewCacheIn(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			inputs := []Input{{Name: "a.sysml", Content: []byte(extensionModel), Version: 1}}
			cold := NewWorkspace(WithRecordCache(cache), WithConformanceMode(from))
			cold.OpenAll(inputs)
			cold.DiagnosticsAll([]string{"a.sysml"})

			ws := NewWorkspace(WithRecordCache(cache), WithConformanceMode(from))
			ws.OpenAll(inputs)
			if !ws.Recorded("a.sysml") {
				t.Fatal("a.sysml is not recorded on a warm cache: the fixture is vacuous")
			}
			ws.SetConformanceMode(to)
			if ws.ConformanceMode() != to || ws.Recorded("a.sysml") {
				t.Fatalf("mode = %v, recorded = %v", ws.ConformanceMode(), ws.Recorded("a.sysml"))
			}
			fresh := NewWorkspace(WithConformanceMode(to))
			fresh.OpenAll(inputs)
			got, want := messagesOf(ws.Diagnostics("a.sysml")), messagesOf(fresh.Diagnostics("a.sysml"))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("diagnostics after the switch %v, a fresh %v workspace %v", got, to, want)
			}
			if errs := conformanceSeverities(ws, "a.sysml")[diag.SeverityError]; (errs != 0) != to.IsStrict() {
				t.Fatalf("%d errors under %v", errs, to)
			}
		})
	}
}
