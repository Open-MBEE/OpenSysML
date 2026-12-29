package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/corpussubset"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// The model roots a batch is checked against: the fixtures, the shipped examples
// and the four OMG corpora, the latter skipped when absent unless CI requires them.
var batchRoots = []struct {
	dir     string
	require string
	fetch   string
}{
	{dir: "../../../tests/testdata"},
	{dir: "../../../examples"},
	{dir: "../../../examples/sysml-v2-training", require: "OPENSYSML_REQUIRE_TRAINING_CORPUS", fetch: "./scripts/download-training-examples.sh"},
	{dir: "../../../examples/pilot-corpora/kerml-examples", require: "OPENSYSML_REQUIRE_PILOT_CORPORA", fetch: "./scripts/download-pilot-corpora.sh"},
	{dir: "../../../examples/pilot-corpora/sysml-examples", require: "OPENSYSML_REQUIRE_PILOT_CORPORA", fetch: "./scripts/download-pilot-corpora.sh"},
	{dir: "../../../examples/pilot-corpora/sysml-validation", require: "OPENSYSML_REQUIRE_PILOT_CORPORA", fetch: "./scripts/download-pilot-corpora.sh"},
}

// Every directory of models, opened as one batch, reports the same diagnostics in
// the same order on one worker as on many, and as opening its files one by one.
func TestParallelBatchValidationMatchesSerial(t *testing.T) {
	seen := map[string]bool{}
	for _, root := range batchRoots {
		if _, err := os.Stat(root.dir); os.IsNotExist(err) {
			testgate.Partial(t, root.require, fmt.Sprintf("%s is absent (fetch it with %s), so this run proves nothing about it", root.dir, root.fetch))
			continue
		}
		for _, files := range modelDirectories(t, root.dir) {
			dir := filepath.Dir(files[0])
			if seen[dir] {
				continue
			}
			seen[dir] = true
			t.Run(filepath.ToSlash(dir), func(t *testing.T) {
				inputs := readInputs(t, files)
				serial := serialDiagnostics(inputs)
				for _, workers := range []int{1, 2, 8} {
					if got := batchDiagnostics(t, inputs, workers); got != serial {
						t.Errorf("a batch on %d workers reported:\n%s\nwant, as opening the files one by one does:\n%s", workers, got, serial)
					}
				}
			})
		}
	}
}

// A batch analyzes only what is not cached, answers every name asked for in the
// order asked, repeats included, and nil for a name the workspace does not hold.
func TestDiagnosticsAllAnswersInTheOrderAsked(t *testing.T) {
	ws := NewWorkspace()
	ws.OpenAll([]Input{
		{Name: "a.sysml", Content: []byte("package A { part def X; }"), Version: 1},
		{Name: "b.sysml", Content: []byte("package B { part x : A::X; part y : Missing; }"), Version: 1},
	})
	if diags := ws.Diagnostics("a.sysml"); len(diags) != 0 {
		t.Fatalf("a.sysml should analyze cleanly, got %+v", diags)
	}
	got := ws.DiagnosticsAll([]string{"b.sysml", "none.sysml", "a.sysml", "b.sysml"})
	if len(got) != 4 || got[1] != nil || len(got[2]) != 0 {
		t.Fatalf("DiagnosticsAll = %v, want b, nil, none, b", got)
	}
	if len(got[0]) != 1 || got[0][0].Message != "unresolved reference: Missing" || len(got[3]) != 1 {
		t.Fatalf("b.sysml reported %v, want one unresolved reference to Missing", got[0])
	}
	if &got[0][0] != &got[3][0] {
		t.Errorf("the two answers for b.sysml should be the one cached slice")
	}
}

// A batch whose annotation types are reached through inherited and filtered
// imports, typed usages and another document — the lookups only a model-backed
// resolver answers — reports on many workers what one reports; under the race
// detector this also shows the workers writing nothing into the shared scopes.
func TestParallelBatchLinksAnnotationsFoundThroughTheModel(t *testing.T) {
	inputs := []Input{
		{Name: "meta.sysml", Version: 1, Content: []byte(`package Meta {
	metadata def Tag { attribute n; }
	metadata def Other { attribute m; }
}`)},
		{Name: "model.sysml", Version: 1, Content: []byte(`package P {
	part def Base { public import Meta::*; }
	part def Sub :> Base;
	part def Filtered { public import Meta::*[@Meta::Tag]; }
	part b : Base;
	part def Owned { metadata def Own { attribute n; } }
	part def Derived :> Owned;
	part def C {
		@Meta::Tag { n = 1; }
		@Sub::Tag { n = 2; }
		@Filtered::Tag { n = 3; }
		@b::Tag { n = 4; }
		@Derived::Own { n = 5; }
	}
}`)},
		{Name: "audit.sysml", Version: 1, Content: []byte(`package Audit {
	part def Ground { part c : P::C; }
	part sat : Ground;
}`)},
	}
	serial := serialDiagnostics(inputs)
	for range 8 {
		if got := batchDiagnostics(t, inputs, 8); got != serial {
			t.Fatalf("a batch on 8 workers reported:\n%s\nwant, as opening the files one by one does:\n%s", got, serial)
		}
	}
}

// Asking for some of a batch's documents leaves the others' scopes as they are:
// the workspace-wide passes read them, so the answer is what asking one by one gives.
func TestDiagnosticsAllOverSomeDocumentsMatchesAskingOneByOne(t *testing.T) {
	inputs := []Input{
		{Name: "meta.sysml", Version: 1, Content: []byte(`package Meta {
	metadata def Tag { attribute n; }
	part def Base { public import Meta::*; }
	part def Sub :> Base;
	part def C {
		@Meta::Tag { n = 1; }
		@Sub::Tag { n = 2; }
	}
	part def D;
	metadata Tag about D { n = 3; }
}`)},
		{Name: "a.sysml", Version: 1, Content: []byte(`package A {
	part def Ground { part c : Meta::C; @Meta::Tag { n = 4; } }
}`)},
		{Name: "b.sysml", Version: 1, Content: []byte(`package B {
	part def Station { part c : Meta::C; @Meta::Tag { n = 5; } }
}`)},
	}
	asked := []string{"a.sysml", "b.sysml"}
	serial := NewWorkspace()
	for _, in := range inputs {
		serial.Open(in.Name, in.Content, in.Version)
	}
	var want strings.Builder
	for _, name := range asked {
		renderDiagnostics(&want, name, serial.Diagnostics(name))
	}
	for range 8 {
		ws := NewWorkspace()
		if err := ws.SetWorkers(8); err != nil {
			t.Fatal(err)
		}
		ws.OpenAll(inputs)
		var got strings.Builder
		for i, diags := range ws.DiagnosticsAll(asked) {
			renderDiagnostics(&got, asked[i], diags)
		}
		if got.String() != want.String() {
			t.Fatalf("asking for two of three documents on 8 workers reported:\n%s\nwant, as asking one by one does:\n%s", got.String(), want.String())
		}
	}
}

// A batch of one document prepares the others' annotation bodies too: the
// identity gather files an unlinked body's attribute under its bare name, where
// it would collide with a declared id of the document asked for.
func TestDiagnosticsAllOverOneDocumentPreparesTheOthersBodies(t *testing.T) {
	meta := Input{Name: "meta.sysml", Version: 1, Content: []byte(`package Meta {
	metadata def M { attribute rationale : ScalarValues::String; attribute fallback : ScalarValues::String = "d"; }
	part def X { @M { rationale = fallback; } }
}`)}
	check := Input{Name: "check.sysml", Version: 1, Content: []byte(`package Check {
	part def Y { @IdentityMetadata::ElementId { id = "rationale"; } }
}`)}
	inputs := []Input{meta, check}
	serial := NewWorkspace()
	for _, in := range inputs {
		serial.Open(in.Name, in.Content, in.Version)
	}
	serial.Diagnostics(meta.Name)
	var want strings.Builder
	renderDiagnostics(&want, check.Name, serial.Diagnostics(check.Name))
	if !strings.Contains(want.String(), "identity-unscoped-id") || strings.Contains(want.String(), "identity-duplicate-id") {
		t.Fatalf("check.sysml over resolved documents should report only the unscoped id, got:\n%s", want.String())
	}
	for _, workers := range []int{1, 8} {
		ws := NewWorkspace()
		if err := ws.SetWorkers(workers); err != nil {
			t.Fatal(err)
		}
		ws.OpenAll(inputs)
		var got strings.Builder
		renderDiagnostics(&got, check.Name, ws.DiagnosticsAll([]string{check.Name})[0])
		if got.String() != want.String() {
			t.Errorf("asking for check.sysml alone on %d workers reported:\n%s\nwant:\n%s", workers, got.String(), want.String())
		}
	}
}

// A batch's contexts read comment bodies from the documents as the editor's
// model does, so an import filtered on Comment::body hides the same names on
// both paths instead of keeping every candidate as an unevaluable filter would.
func TestDiagnosticsAllReadsCommentBodiesAsAnEditorDoes(t *testing.T) {
	inputs := []Input{
		{Name: "p.sysml", Version: 1, Content: []byte(`package P {
	comment Shown /* public */
	comment Hidden /* private */
}`)},
		{Name: "a.sysml", Version: 1, Content: []byte(`package A {
	private import KerML::*;
	private import P::*[Comment::body == "public "];
	comment about Shown /* seen */
	comment about Hidden /* filtered out */
	private import Q::Hidden;
}
package Q {
	private import KerML::*;
	public import P::*;
	filter Comment::body == "public ";
}`)},
	}
	serial := NewWorkspace()
	for _, in := range inputs {
		serial.Open(in.Name, in.Content, in.Version)
	}
	var want strings.Builder
	renderDiagnostics(&want, "a.sysml", serial.Diagnostics("a.sysml"))
	if strings.Count(want.String(), "unresolved reference") != 2 {
		t.Fatalf("an editor should report Hidden and Q::Hidden unresolved, got:\n%s", want.String())
	}
	for _, workers := range []int{1, 8} {
		ws := NewWorkspace()
		if err := ws.SetWorkers(workers); err != nil {
			t.Fatal(err)
		}
		ws.OpenAll(inputs)
		var got strings.Builder
		renderDiagnostics(&got, "a.sysml", ws.DiagnosticsAll([]string{"a.sysml"})[0])
		if got.String() != want.String() {
			t.Errorf("a batch on %d workers reported:\n%s\nwant, as the editor does:\n%s", workers, got.String(), want.String())
		}
	}
}

// A batch opened over documents already there replaces them as Open does, so
// the index holds each name once.
func TestOpenAllReplacesEarlierDocuments(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte("package A { part def Old; }"), 1)
	ws.OpenAll([]Input{{Name: "a.sysml", Content: []byte("package A { part def New; }"), Version: 2}})
	if syms := ws.LookupQualified("A::Old"); len(syms) != 0 {
		t.Errorf("A::Old should be gone, found %d", len(syms))
	}
	if syms := ws.LookupQualified("A::New"); len(syms) != 1 {
		t.Errorf("A::New should be indexed once, found %d", len(syms))
	}
	if doc := ws.Document("a.sysml"); doc == nil || doc.Version != 2 || !ws.IsOpen("a.sysml") {
		t.Errorf("a.sysml should be the open version 2 document, got %+v", doc)
	}
}

func TestOpenAllUsesExplicitSourceKind(t *testing.T) {
	text := []byte("package P { part all; }")
	ws := NewWorkspace()
	ws.OpenAll([]Input{{Name: "m.json", Content: text, Kind: source.KindSysML}})

	doc := ws.Document("m.json")
	if doc == nil {
		t.Fatal("m.json was not opened")
	}
	if doc.Kind() != source.KindSysML || ws.index.DocumentKind("m.json") != source.KindSysML {
		t.Fatalf("document/index kinds = %v/%v, want SysML", doc.Kind(), ws.index.DocumentKind("m.json"))
	}
	if len(doc.ParseDiagnostics) != 0 {
		t.Fatalf("explicit SysML input has parse diagnostics: %v", doc.ParseDiagnostics)
	}
	if len(doc.AST.Members) != 1 {
		t.Fatalf("explicit SysML AST has %d root members, want one", len(doc.AST.Members))
	}
	rootMember, ok := doc.AST.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("explicit SysML root member = %T, want membership", doc.AST.Members[0])
	}
	pkg, ok := rootMember.Member.(*ast.Package)
	if !ok || len(pkg.Members) != 1 {
		t.Fatalf("explicit SysML AST has package members %v, want one package member", doc.AST.Members)
	}
	pkgMember, ok := pkg.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("explicit SysML package member = %T, want membership", pkg.Members[0])
	}
	usage, ok := pkgMember.Member.(*ast.Usage)
	if !ok || usage.Ident.Name != "all" || usage.IsAll {
		t.Fatalf("explicit SysML part = %#v, want named `all` without the all modifier", pkg.Members[0])
	}
	if syms := ws.LookupQualified("P::all"); len(syms) != 1 {
		t.Fatalf("P::all = %d symbols, want 1", len(syms))
	}

	inferred := NewWorkspace()
	inferred.OpenAll([]Input{{Name: "m.json", Content: text}})
	control := inferred.Document("m.json")
	if control == nil {
		t.Fatal("input without an explicit kind was not opened")
	}
	if control.Kind() != source.KindUnknown {
		t.Fatalf("control document kind = %v, want unknown", control.Kind())
	}
	if len(control.AST.Members) != 1 {
		t.Fatalf("unknown-kind AST has %d root members, want one", len(control.AST.Members))
	}
	controlRootMember, ok := control.AST.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("unknown-kind root member = %T, want membership", control.AST.Members[0])
	}
	controlPkg, ok := controlRootMember.Member.(*ast.Package)
	if !ok || len(controlPkg.Members) != 1 {
		t.Fatalf("unknown-kind AST has package members %v, want one package member", control.AST.Members)
	}
	controlPkgMember, ok := controlPkg.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("unknown-kind package member = %T, want membership", controlPkg.Members[0])
	}
	controlUsage, ok := controlPkgMember.Member.(*ast.Usage)
	if !ok || controlUsage.Ident.Name == "all" || !controlUsage.IsAll {
		t.Fatalf("unknown-kind part = %#v, want an unnamed usage with the all modifier", controlPkg.Members[0])
	}
	if syms := inferred.LookupQualified("P::all"); len(syms) != 0 {
		t.Fatalf("P::all = %d symbols for unknown kind, want none", len(syms))
	}
}

func TestOpenAllPreservesExplicitSourceKindAcrossUpdate(t *testing.T) {
	text := []byte("package P { part all; }")
	ws := NewWorkspace()
	ws.OpenAll([]Input{{Name: "m.json", Content: text, Kind: source.KindSysML}})

	ws.Update("m.json", text, 2)

	doc := ws.Document("m.json")
	if doc == nil {
		t.Fatal("m.json was not opened")
	}
	if doc.Kind() != source.KindSysML {
		t.Fatalf("document kind = %v, want SysML", doc.Kind())
	}
	if doc.Version != 2 {
		t.Fatalf("document version = %d, want 2", doc.Version)
	}
	if syms := ws.LookupQualified("P::all"); len(syms) != 1 {
		t.Fatalf("P::all = %d symbols after update, want 1", len(syms))
	}
}

func TestSetOnDiskPreservesHeldExplicitSourceKind(t *testing.T) {
	initial := []byte("package P { part all; }")
	updated := []byte("package P { part all; part def B; }")
	ws := NewWorkspace()
	ws.OpenAll([]Input{{Name: "m.json", Content: initial, Kind: source.KindSysML}})
	ws.SetOnDisk("m.json", initial)
	ws.Close("m.json")

	doc := ws.Document("m.json")
	if doc == nil || doc.Kind() != source.KindSysML {
		if doc == nil {
			t.Fatal("m.json was not held after closing")
		}
		t.Fatalf("document kind after close = %v, want SysML", doc.Kind())
	}
	if syms := ws.LookupQualified("P::all"); len(syms) != 1 {
		t.Fatalf("P::all = %d symbols after close, want 1", len(syms))
	}

	ws.SetOnDisk("m.json", updated)

	doc = ws.Document("m.json")
	if doc == nil || doc.Kind() != source.KindSysML {
		if doc == nil {
			t.Fatal("m.json was not held after disk update")
		}
		t.Fatalf("document kind after disk update = %v, want SysML", doc.Kind())
	}
	if syms := ws.LookupQualified("P::all"); len(syms) != 1 {
		t.Fatalf("P::all = %d symbols after disk update, want 1", len(syms))
	}
	if syms := ws.LookupQualified("P::B"); len(syms) != 1 {
		t.Fatalf("P::B = %d symbols after disk update, want 1", len(syms))
	}
}

// A document another caller changes while a batch parses keeps that change: the
// batch installs only over what it reserved, so an edit, a buffer opened, a
// removal and an open-then-remove made meanwhile all stand, and only the
// untouched name is opened.
func TestOpenAllKeepsAChangeMadeWhileItParsed(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte("package A { part def Old; }"), 1)
	ws.Open("d.sysml", []byte("package D { part def Old; }"), 1)
	inputs := []Input{
		{Name: "a.sysml", Content: []byte("package A { part def Batch; }"), Version: 2},
		{Name: "b.sysml", Content: []byte("package B { part def Batch; }"), Version: 1},
		{Name: "c.sysml", Content: []byte("package C { part def Batch; }"), Version: 1},
		{Name: "d.sysml", Content: []byte("package D { part def Batch; }"), Version: 2},
		{Name: "e.sysml", Content: []byte("package E { part def Batch; }"), Version: 1},
	}
	was := ws.reserveBatch(inputs)
	docs := make([]batchDoc, len(inputs))
	for i, in := range inputs {
		docs[i] = batchDoc{doc: newDocument(in.Name, in.Content, in.Version, in.Kind)}
	}
	ws.Update("a.sysml", []byte("package A { part def Edited; }"), 3)
	ws.Open("b.sysml", []byte("package B { part def Opened; }"), 1)
	ws.Remove("d.sysml")
	ws.Open("e.sysml", []byte("package E { part def Opened; }"), 1)
	ws.Remove("e.sysml")
	ws.commitBatch(context.Background(), was, docs, true)

	if doc := ws.Document("a.sysml"); doc == nil || doc.Version != 3 {
		t.Errorf("a.sysml should keep the edit made while the batch parsed, got %+v", doc)
	}
	if syms := ws.LookupQualified("A::Edited"); len(syms) != 1 {
		t.Errorf("A::Edited should be indexed once, found %d", len(syms))
	}
	if syms := ws.LookupQualified("A::Batch"); len(syms) != 0 {
		t.Errorf("the batch's stale a.sysml should not be indexed, found A::Batch %d times", len(syms))
	}
	if syms := ws.LookupQualified("B::Opened"); len(syms) != 1 || len(ws.LookupQualified("B::Batch")) != 0 {
		t.Error("b.sysml was opened while the batch parsed and should keep that buffer")
	}
	if ws.Document("d.sysml") != nil || len(ws.LookupQualified("D::Batch")) != 0 {
		t.Error("d.sysml was removed while the batch parsed and should stay removed")
	}
	if ws.Document("e.sysml") != nil || len(ws.LookupQualified("E::Batch")) != 0 {
		t.Error("e.sysml was opened and removed while the batch parsed and should stay removed")
	}
	if doc := ws.Document("c.sysml"); doc == nil || !ws.IsOpen("c.sysml") {
		t.Errorf("c.sysml, untouched meanwhile, should be opened by the batch, got %+v", doc)
	}
	if syms := ws.LookupQualified("C::Batch"); len(syms) != 1 {
		t.Errorf("C::Batch should be indexed once, found %d", len(syms))
	}
}

func TestWorkersSetting(t *testing.T) {
	ws := NewWorkspace()
	if ws.Workers() != DefaultWorkers() || DefaultWorkers() < 1 {
		t.Fatalf("Workers() = %d, want the default %d", ws.Workers(), DefaultWorkers())
	}
	if err := ws.SetWorkers(0); !errors.Is(err, ErrWorkers) {
		t.Errorf("SetWorkers(0) = %v, want ErrWorkers", err)
	}
	if err := ws.SetWorkers(3); err != nil || ws.Workers() != 3 {
		t.Errorf("SetWorkers(3) = %v, Workers() = %d", err, ws.Workers())
	}
}

// modelDirectories walks root and returns the model files of every directory
// holding one or more, each directory's files sorted.
func modelDirectories(t *testing.T, root string) [][]string {
	t.Helper()
	subset := corpussubset.Must(t, "../../..")
	byDir := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || source.KindOf(path) == source.KindUnknown {
			return nil
		}
		byDir[filepath.Dir(path)] = append(byDir[filepath.Dir(path)], path)
		return nil
	})
	if err != nil {
		t.Fatalf("scan %s: %v", root, err)
	}
	dirs := make([]string, 0, len(byDir))
	for dir, files := range byDir {
		if subset.WantsAny("../../../examples", files) {
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	out := make([][]string, 0, len(dirs))
	for _, dir := range dirs {
		files := byDir[dir]
		sort.Strings(files)
		out = append(out, files)
	}
	return out
}

func readInputs(t *testing.T, paths []string) []Input {
	t.Helper()
	inputs := make([]Input, 0, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, Input{Name: path, Content: content, Version: 1})
	}
	return inputs
}

// serialDiagnostics opens the inputs one by one and diagnoses each in turn, the
// path the editor takes, and renders the result for comparison.
func serialDiagnostics(inputs []Input) string {
	ws := NewWorkspace()
	for _, in := range inputs {
		ws.Open(in.Name, in.Content, in.Version)
	}
	var b strings.Builder
	for _, in := range inputs {
		renderDiagnostics(&b, in.Name, ws.Diagnostics(in.Name))
	}
	return b.String()
}

// batchDiagnostics opens the inputs as one batch on the given workers and
// diagnoses them as one batch, rendering the result as serialDiagnostics does.
func batchDiagnostics(t *testing.T, inputs []Input, workers int) string {
	t.Helper()
	ws := NewWorkspace()
	if err := ws.SetWorkers(workers); err != nil {
		t.Fatal(err)
	}
	ws.OpenAll(inputs)
	names := make([]string, len(inputs))
	for i, in := range inputs {
		names[i] = in.Name
	}
	var b strings.Builder
	for i, diags := range ws.DiagnosticsAll(names) {
		renderDiagnostics(&b, names[i], diags)
	}
	return b.String()
}

// renderDiagnostics writes every field of each diagnostic, in the order given,
// so a comparison sees content and order alike.
func renderDiagnostics(b *strings.Builder, name string, diags []diag.Diagnostic) {
	for _, d := range diags {
		fmt.Fprintf(b, "%s: %+v\n", filepath.Base(name), d)
	}
}

// A batch that reloads a metadata definition's document leaves the annotating
// documents in place; the next batch reports them over the definition now
// indexed, on any number of workers, as a fresh workspace does.
func TestOpenAllReloadedMetadataDefinitionReownsAnnotationBodies(t *testing.T) {
	use := Input{Name: "use.sysml", Version: 1, Content: []byte("package Use { private import Meta::*; part def C { @M { a = b; } } }")}
	first := Input{Name: "meta.sysml", Version: 1, Content: []byte("package Meta { metadata def M { attribute a; attribute b; } }")}
	edited := Input{Name: "meta.sysml", Version: 2, Content: []byte("package Meta { metadata def M { attribute a; attribute c; } }")}
	names := []string{"meta.sysml", "use.sysml"}
	fresh := NewWorkspace()
	fresh.OpenAll([]Input{edited, use})
	var want strings.Builder
	for i, diags := range fresh.DiagnosticsAll(names) {
		renderDiagnostics(&want, names[i], diags)
	}
	if !strings.Contains(want.String(), "unresolved reference: b") {
		t.Fatalf("a fresh workspace should report b, which M no longer declares, got:\n%s", want.String())
	}
	for _, workers := range []int{1, 8} {
		ws := NewWorkspace()
		if err := ws.SetWorkers(workers); err != nil {
			t.Fatal(err)
		}
		ws.OpenAll([]Input{first, use})
		for i, diags := range ws.DiagnosticsAll(names) {
			if len(diags) != 0 {
				t.Fatalf("%d workers, before the reload, %s: %v", workers, names[i], diags)
			}
		}
		ws.OpenAll([]Input{edited})
		var got strings.Builder
		for i, diags := range ws.DiagnosticsAll(names) {
			renderDiagnostics(&got, names[i], diags)
		}
		if got.String() != want.String() {
			t.Errorf("%d workers, after reloading M:\n%s\nwant, as a fresh workspace reports:\n%s", workers, got.String(), want.String())
		}
	}
}

func TestBatchRecordsReadsOnlyForARecordCache(t *testing.T) {
	inputs := hydrateInputs()
	plain := NewWorkspace()
	plain.OpenAll(inputs)
	want := messagesOf(plain.DiagnosticsAll([]string{"user.sysml"})[0])
	if reads, ok := plain.batched["user.sysml"]; !ok || reads != nil {
		t.Fatalf("a batch without a record cache kept reads %v, want none", reads)
	}
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	recording := NewWorkspace(WithRecordCache(cache))
	recording.OpenAll(inputs)
	got := messagesOf(recording.DiagnosticsAll([]string{"user.sysml"})[0])
	if reads := recording.batched["user.sysml"]; reads == nil || len(reads.Names)+len(reads.Namespaces)+len(reads.Segments)+len(reads.Docs) == 0 {
		t.Fatalf("a batch writing records kept reads %v, want what user.sysml read", reads)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recording batch reports %v, plain %v", got, want)
	}
	later, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plain.SetRecordCache(later)
	if err := plain.WriteRecord("user.sysml"); err != nil {
		t.Fatalf("WriteRecord after a batch that recorded nothing: %v", err)
	}
	reopened := NewWorkspace(WithRecordCache(later))
	reopened.OpenAll(inputs)
	if !reopened.Recorded("user.sysml") {
		t.Fatal("user.sysml is not recorded from the record written after the batch")
	}
	if got := messagesOf(reopened.Diagnostics("user.sysml")); !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded user.sysml reports %v, loaded %v", got, want)
	}
}

// An edit takes every batch-computed diagnostic; analyzed over the resolver
// after it, a document keeps its analysis until an edit moves what it read.
func TestDiagnosticsAllKeepsAnAnalysisAnEditDidNotMove(t *testing.T) {
	doc := func(i int) Input {
		return Input{Name: fmt.Sprintf("/v%d.sysml", i), Content: fmt.Appendf(nil, "part def V%d { part e : Lib::Engine; }", i)}
	}
	ws := NewWorkspace()
	ws.OpenAll([]Input{{Name: "/lib.sysml", Content: []byte("package Lib { part def Engine; }")}, doc(1), doc(2)})
	names := []string{"/lib.sysml", "/v1.sysml", "/v2.sysml"}
	clean := func(when string) {
		t.Helper()
		for i, diags := range ws.DiagnosticsAll(names) {
			if len(diags) != 0 {
				t.Fatalf("%s, %s: %v", when, names[i], diags)
			}
		}
	}
	clean("opened together")
	for i := 3; i <= 6; i++ {
		before := map[string]uint64{}
		for _, name := range names {
			before[name] = ws.AnalysisStamp(name)
		}
		ws.OpenAll([]Input{doc(i)})
		names = append(names, fmt.Sprintf("/v%d.sysml", i))
		clean(fmt.Sprintf("with /v%d.sysml", i))
		again := 0
		for name, stamp := range before {
			if ws.AnalysisStamp(name) != stamp {
				again++
			}
		}
		// The first edit moves the three the batch analyzed to the resolver.
		if want := map[bool]int{true: 3, false: 0}[i == 3]; again != want {
			t.Fatalf("opening /v%d.sysml analyzed %d earlier documents again, want %d", i, again, want)
		}
	}
	// An edit that moves what the others read is still seen by them.
	ws.OpenAll([]Input{{Name: "/lib.sysml", Content: []byte("package Lib { part def Motor; }"), Version: 2}})
	for i, diags := range ws.DiagnosticsAll(names) {
		if (len(diags) == 0) != (names[i] == "/lib.sysml") {
			t.Fatalf("after Engine was renamed, %s: %v", names[i], diags)
		}
	}
}

// Documents replaced together are analyzed by a batch again, on the workers,
// though an earlier edit had moved them to the resolver; the others stay there.
func TestDiagnosticsAllBatchesDocumentsReplacedTogether(t *testing.T) {
	doc := func(i, version int) Input {
		return Input{Name: fmt.Sprintf("/v%d.sysml", i), Content: fmt.Appendf(nil, "part def V%d_%d;", i, version), Version: version}
	}
	names := []string{"/v1.sysml", "/v2.sysml", "/v3.sysml", "/v4.sysml", "/v5.sysml"}
	batched := func(ws *Workspace) []string {
		var held []string
		for _, name := range names {
			if _, ok := ws.batched[name]; ok {
				held = append(held, name)
			}
		}
		return held
	}
	ws := NewWorkspace()
	ws.OpenAll([]Input{doc(1, 1), doc(2, 1), doc(3, 1), doc(4, 1)})
	ws.DiagnosticsAll(names[:4])
	ws.OpenAll([]Input{doc(5, 1)})
	ws.DiagnosticsAll(names)
	if held := batched(ws); len(held) != 0 {
		t.Fatalf("after an edit to another, a batch still holds %v", held)
	}
	ws.OpenAll([]Input{doc(1, 2), doc(2, 2)})
	ws.DiagnosticsAll(names)
	if held := batched(ws); !slices.Equal(held, names[:2]) {
		t.Fatalf("the two replaced together are batched as %v, want %v", held, names[:2])
	}
}
