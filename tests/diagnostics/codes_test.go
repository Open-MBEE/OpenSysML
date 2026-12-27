// Package diagnostics_test sweeps every model in the tree for the diagnostics
// it raises and holds their codes to the registry in internal/syntax/diag/codes.
package diagnostics_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/codes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const repoRoot = "../.."

// emission is where a code was first seen in the sweep: a file and the message.
type emission struct {
	file, message string
	source        string
	severity      diag.Severity
	count         int
	// severities holds the first emission at each severity the code was seen with.
	severities map[diag.Severity]string
}

// trackedModels lists the model files the repository tracks, so the downloaded
// corpora under examples/ (gitignored) are left out of the sweep.
func trackedModels(t *testing.T) []string {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z", "--", "*.sysml", "*.kerml")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v; the census reads the tracked models, so it cannot run without git", err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// swept holds each conformance mode's sweep, which the tests share.
var swept = map[diag.ConformanceMode]map[string]*emission{}

// sweep opens every tracked model, one workspace per directory as `sysml -validate dir/*`
// would, parses the embedded standard library as the conformance gate does, and
// tallies the codes of every diagnostic raised under the conformance mode.
func sweep(t *testing.T, mode diag.ConformanceMode) map[string]*emission {
	t.Helper()
	if seen, ok := swept[mode]; ok {
		return seen
	}
	seen := map[string]*emission{}
	swept[mode] = seen
	note := func(file string, d diag.Diagnostic) {
		e, ok := seen[d.Code]
		if !ok {
			e = &emission{file: file, message: d.Message, source: d.Source, severity: d.Severity, severities: map[diag.Severity]string{}}
			seen[d.Code] = e
		}
		e.count++
		if _, ok := e.severities[d.Severity]; !ok {
			e.severities[d.Severity] = file + ": " + d.Message
		}
	}

	byDir := map[string][]string{}
	for _, f := range trackedModels(t) {
		byDir[filepath.Dir(f)] = append(byDir[filepath.Dir(f)], f)
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		ws := model.NewWorkspace()
		ws.SetConformanceMode(mode)
		var inputs []model.Input
		for _, f := range byDir[dir] {
			content, err := os.ReadFile(filepath.Join(repoRoot, f))
			if err != nil {
				t.Fatalf("read %s: %v", f, err)
			}
			inputs = append(inputs, model.Input{Name: f, Content: content, Version: 1, Kind: source.KindOf(f)})
		}
		ws.OpenAll(inputs)
		names := make([]string, len(inputs))
		for i, in := range inputs {
			names[i] = in.Name
		}
		for i, diags := range ws.DiagnosticsAll(names) {
			for _, d := range diags {
				note(names[i], d)
			}
		}
	}

	_, lib := libs.SharedLibrary()
	for _, name := range lib.List() {
		data, err := lib.Read(name)
		if err != nil {
			t.Fatalf("read library %s: %v", name, err)
		}
		p := parser.New(source.New(name, data))
		_ = p.ParseFile()
		for _, d := range parser.AsDiagnostics(p.Diagnostics, nil) {
			note("stdlib/"+name, d)
		}
	}
	return seen
}

// TestEveryEmittedCodeIsRegistered sweeps the tree's models and the standard
// library: every diagnostic raised carries a code the registry knows, and every
// registered code is raised by some model or, failing that, named by the
// production source that emits it.
func TestEveryEmittedCodeIsRegistered(t *testing.T) {
	seen := sweep(t, diag.ConformanceDefault)
	emitted := make([]string, 0, len(seen))
	for c := range seen {
		emitted = append(emitted, c)
	}
	sort.Strings(emitted)
	for _, c := range emitted {
		e := seen[c]
		t.Logf("%-50s %-18s %-8s %5d  %s: %s", fmt.Sprintf("%q", c), e.source, e.severity, e.count, e.file, e.message)
		if c == "" {
			t.Errorf("a diagnostic carries no code: %s: %s (%s)", e.file, e.message, e.source)
			continue
		}
		if !codes.Known(c) {
			t.Errorf("code %q is emitted (%s: %s) but not registered in internal/check/codes", c, e.file, e.message)
		}
	}
	t.Logf("%d distinct codes emitted", len(emitted))

	literals := productionLiterals(t)
	var unseen []string
	for _, c := range codes.Codes() {
		if _, ok := seen[c]; ok {
			continue
		}
		family, kind, _ := codes.Lookup(c)
		switch {
		case kind != "" && literals[family.Code] && literals[kind]:
			unseen = append(unseen, c)
		case kind == "" && literals[c]:
			unseen = append(unseen, c)
		default:
			t.Errorf("code %q is registered but no model in the tree raises it and no production source names it", c)
		}
	}
	t.Logf("%d registered codes are named by production sources only: %s", len(unseen), strings.Join(unseen, " "))
}

// productionLiterals collects the string literals of the module's production Go
// sources (tests, testdata and the registry itself left out), the evidence that a
// code has an emitter when no model in the tree happens to raise it.
func productionLiterals(t *testing.T) map[string]bool {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z", "--", "*.go", ":!:*_test.go", ":!:*/testdata/*", ":!:tools/*", ":!:internal/check/codes/*")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	literal := regexp.MustCompile(`"([a-z][a-z0-9]*(?:[.-][a-z0-9]+)*)"`)
	found := map[string]bool{}
	for _, f := range strings.Split(string(out), "\x00") {
		if f == "" {
			continue
		}
		src, err := os.ReadFile(filepath.Join(repoRoot, f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for _, m := range literal.FindAllSubmatch(src, -1) {
			found[string(m[1])] = true
		}
	}
	return found
}

// rank orders the registry's severities from least to most severe.
var rank = map[string]int{"hint": 0, "info": 1, "warning": 2, "error": 3}

// milder names the codes also raised below the severity the registry lists,
// which is the more severe of the two, with the case that is the milder one.
var milder = map[string]string{
	"reserved-keyword-name": "a keyword spelling the parser still reads as the name",
	"kerml-notation":        "KerML notation the default mode reads, an error under -strict",
	"invocation-ambiguous":  "a tie the runtime values can settle",
	"unresolved":            "a member lookup an OpenSysML extension accepts",
}

// stricter names the codes -strict raises above the severity the registry lists,
// which is the default mode's; each entry's Meaning says so.
var stricter = map[string]bool{"name-conflict": true, "nonstandard-notation": true}

// TestEmittedSeverityMatchesTheRegistry sweeps the tree in both conformance modes:
// a code is raised at the severity the registry lists, or at one adjudicated above.
func TestEmittedSeverityMatchesTheRegistry(t *testing.T) {
	seenMilder, seenStricter := map[string]bool{}, map[string]bool{}
	for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
		for c, e := range sweep(t, mode) {
			entry, kind, ok := codes.Lookup(c)
			if !ok {
				continue
			}
			want := entry.MemberSeverity(kind)
			for severity, where := range e.severities {
				got := severity.String()
				switch {
				case got == want:
				case rank[got] < rank[want] && milder[c] != "":
					seenMilder[c] = true
				case rank[got] > rank[want] && mode == diag.ConformanceStrict && stricter[c]:
					seenStricter[c] = true
				default:
					t.Errorf("%s mode: %q is raised as %s but registered as %s (%s)", mode, c, got, want, where)
				}
			}
		}
	}
	for c := range milder {
		if !seenMilder[c] {
			t.Errorf("%q is listed as also raised below its registered severity, but no model raises it so", c)
		}
	}
	for c := range stricter {
		entry, _, _ := codes.Lookup(c)
		if !seenStricter[c] {
			t.Errorf("%q is listed as raised above its registered severity under -strict, but no model raises it so", c)
		}
		if !strings.Contains(entry.Meaning, "`-strict`") {
			t.Errorf("%q is more severe under -strict, which its registered meaning does not say", c)
		}
	}
}
