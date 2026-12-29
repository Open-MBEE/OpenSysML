package model

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// editSteps are documents opened step by step, DiagnosticsAll read after each.
type editSteps struct {
	name  string
	steps [][]Input
}

func editInput(name, content string) Input {
	return Input{Name: name, Content: []byte(content)}
}

// After edits to other documents DiagnosticsAll answers as a workspace opened
// on the final documents does, with and without the record cache.
func TestDiagnosticsAllAfterEditsMatchesAFreshWorkspace(t *testing.T) {
	lib2 := editInput("/lib2.sysml", "package Lib2 { part def X; }")
	aliasB := editInput("/b.sysml", "package B { alias E for A::Motor; part def Engine; }")
	aliasC := editInput("/c.sysml", "package C { private import B::*; part c : Engine; part d : E; }")
	cycleA := editInput("/a.sysml", "package A { alias X for B::Y; }")
	cycleB := editInput("/b.sysml", "package B { alias Y for A::X; }")
	cycleC := editInput("/c.sysml", "package C { part c : A::X; part d : B::Y; }")
	cycleD := editInput("/d.sysml", "package D { private import A::*; private import B::*; part c : X; part d : Y; }")
	cases := []editSteps{
		// A record written for the document resolved its failure before its analysis did.
		{"unresolved kept when another is reopened", [][]Input{
			{editInput("/lib.sysml", "package Lib { part def Motor; }"), editInput("/u2.sysml", "package U2 { part def Sub :> Lib::Engine; }"), lib2},
			{lib2},
		}},
		// Another document's analysis resolved the failure through an import cycle first.
		{"unresolved kept through an import cycle", [][]Input{
			{
				editInput("/a.sysml", "package A { public import D::*; }"),
				editInput("/b.sysml", "package B { public import A::**; }"),
				editInput("/c.sysml", "package C { public import B::*; part z : Engine; }"),
				editInput("/f.sysml", "package F { calc def Q { in x : ScalarValues::Real; x * 2 } attribute v : ScalarValues::Boolean = Q(B::e.mass); }"),
			},
			{editInput("/d.sysml", "package D { part def Root { attribute mass : ScalarValues::Integer; } part def Engine :> Root; }")},
			{editInput("/d.sysml", "package D { part def Root :> A::Engine; }")},
		}},
		// A name bound by an alias naming nothing is unresolved, whichever document is analyzed first.
		{"dangling alias, alias first", [][]Input{{aliasB}, {aliasC}}},
		{"dangling alias, alias last", [][]Input{{aliasC}, {aliasB}}},
		// Aliases of different documents naming each other end the read instead of repeating it.
		{"alias cycle across documents, aliases first", [][]Input{{cycleA}, {cycleB}, {cycleC}}},
		{"alias cycle across documents, aliases last", [][]Input{{cycleC}, {cycleB}, {cycleA}}},
		{"alias cycle across documents, imported", [][]Input{{cycleA, cycleB}, {cycleD}}},
		{"alias naming itself, read from another document", [][]Input{
			{editInput("/a.sysml", "package A { alias X for A::X; }")},
			{editInput("/c.sysml", "package C { part c : A::X; }")},
		}},
		// The analysis of the alias's document restarted its frame, which the readers of the alias still hold.
		{"alias target replaced after its document was analyzed again", [][]Input{
			{editInput("/a.sysml", "package A { part def Engine; }"), editInput("/b.sysml", "package B { public import A::Engine; alias E for A::Engine; }")},
			{editInput("/e.sysml", "private import A::*; part top : Engine;"), aliasC},
			{editInput("/a.sysml", "package A { attribute def Engine; }")},
		}},
	}
	for _, tc := range cases {
		for _, cached := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/cache=%v", tc.name, cached), func(t *testing.T) {
				var opts []Option
				if cached {
					cache, err := libs.NewCacheIn(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					opts = append(opts, WithRecordCache(cache))
				}
				ws := NewWorkspace(opts...)
				var names []string
				final := map[string]Input{}
				for _, step := range tc.steps {
					ws.OpenAll(step)
					for _, in := range step {
						if _, known := final[in.Name]; !known {
							names = append(names, in.Name)
						}
						final[in.Name] = in
					}
					ws.DiagnosticsAll(names)
				}
				fresh := NewWorkspace()
				var all []Input
				for _, name := range names {
					all = append(all, final[name])
				}
				fresh.OpenAll(all)
				got, want := ws.DiagnosticsAll(names), fresh.DiagnosticsAll(names)
				total := 0
				for i, name := range names {
					total += len(want[i])
					if !sameDiagnostics(got[i], want[i]) {
						t.Errorf("%s after the edits: %v\nopened fresh: %v", name, got[i], want[i])
					}
				}
				if total == 0 {
					t.Fatal("the fresh workspace reports nothing, so the case pins nothing")
				}
			})
		}
	}
}

func sameDiagnostics(a, b []diag.Diagnostic) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}

// An edit to one document takes the diagnostics a batch computed for another, with the resolver in
// use too: the batch kept nothing of what it read, so they are analyzed again whatever the edit was.
func TestDiagnosticsAllDropsBatchDiagnosticsOnAnEditToAnother(t *testing.T) {
	doc := func(name string, version int) Input {
		return Input{Name: name, Content: fmt.Appendf(nil, "part def D%c_%d;", name[len(name)-7], version), Version: version}
	}
	names := []string{"/v1.sysml", "/v2.sysml", "/v3.sysml", "/v4.sysml", "/extra.sysml"}
	ws := NewWorkspace()
	ws.OpenAll([]Input{doc(names[0], 1), doc(names[1], 1), doc(names[2], 1), doc(names[3], 1)})
	ws.DiagnosticsAll(names)
	ws.OpenAll([]Input{doc("/extra.sysml", 1)})
	ws.DiagnosticsAll(names)
	ws.OpenAll([]Input{doc(names[0], 2), doc(names[1], 2)})
	ws.DiagnosticsAll(names)
	if len(ws.batched) != 2 {
		t.Fatalf("a batch holds %d documents, want the 2 replaced together", len(ws.batched))
	}
	before := []uint64{ws.AnalysisStamp(names[0]), ws.AnalysisStamp(names[1]), ws.AnalysisStamp(names[2])}
	ws.OpenAll([]Input{doc("/extra.sysml", 2)})
	ws.DiagnosticsAll(names)
	for i, stamp := range before {
		if again := ws.AnalysisStamp(names[i]) != stamp; again != (i < 2) {
			t.Errorf("%s analyzed again after the edit: %v, want %v", names[i], again, i < 2)
		}
	}
}

// After an edit moved the documents to the resolver, a reload of them all is
// analyzed as one batch on the workers, the one it left untouched included.
func TestDiagnosticsAllBatchesAReloadAfterAnEdit(t *testing.T) {
	var names []string
	load := func(version int) []Input {
		var in []Input
		for i := range 6 {
			in = append(in, Input{Name: fmt.Sprintf("/v%d.sysml", i), Content: fmt.Appendf(nil, "part def V%d_%d;", i, version), Version: version})
		}
		return in
	}
	for _, in := range load(1) {
		names = append(names, in.Name)
	}
	ws := NewWorkspace()
	ws.OpenAll(load(1))
	ws.DiagnosticsAll(names)
	names = append(names, "/extra.sysml")
	for version := 1; version <= 2; version++ {
		ws.OpenAll([]Input{{Name: "/extra.sysml", Content: fmt.Appendf(nil, "part def Extra%d;", version), Version: version}})
		ws.DiagnosticsAll(names)
	}
	if len(ws.batched) != 0 || len(ws.alone) != len(names)-1 {
		t.Fatalf("after the edits a batch holds %d and %d are analyzed alone, want 0 and %d", len(ws.batched), len(ws.alone), len(names)-1)
	}
	for reload := 2; reload <= 3; reload++ {
		ws.OpenAll(load(reload))
		ws.DiagnosticsAll(names)
		var held []string
		for _, name := range names {
			if _, ok := ws.batched[name]; ok {
				held = append(held, name)
			}
		}
		if !slices.Equal(held, names) || len(ws.alone) != 0 {
			t.Fatalf("reload %d: batched %v with %d analyzed alone, want %v and none", reload, held, len(ws.alone), names)
		}
	}
}
