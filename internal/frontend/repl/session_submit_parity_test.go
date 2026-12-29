package repl

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// wholeSessionDiagnostics analyzes the buffer of res from nothing: one document
// in a workspace of its own, the masked submissions blanked and parsed apart.
func wholeSessionDiagnostics(res Result) []diag.Diagnostic {
	text := []byte(res.Source)
	var out []diag.Diagnostic
	for _, m := range res.masked {
		own := res.Source[m.Offset : m.Offset+m.Len]
		p := parser.New(source.New(docName, []byte(own)))
		p.ParseFile()
		for _, d := range parser.AsDiagnostics(p.Diagnostics, p.Warnings) {
			d.Span.Offset += m.Offset
			d.Fixes = rebasedFixes(d.Fixes, m.Offset)
			out = append(out, d)
		}
		copy(text[m.Offset:], maskedText(own))
	}
	ws := model.NewWorkspace()
	ws.OpenAll([]model.Input{{Name: docName, Content: text, Version: 1, Transient: true}})
	out = append(ws.DiagnosticsAll([]string{docName})[0], out...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Span.Offset < out[j].Span.Offset })
	return out
}

// submissionScripts are sessions typed one submission at a time, each chosen
// for a way an earlier submission bears on what a later one is told.
var submissionScripts = []struct {
	name  string
	steps []step
}{
	{name: "clean chain", steps: []step{
		{src: "package Lib { part def Engine { attribute mass : ScalarValues::Real; } }"},
		{src: "part def Car { part e : Lib::Engine; }"},
		{src: "part car : Car;"},
	}},
	{name: "root import reaches later submissions", steps: []step{
		{src: "package Lib { part def Engine; }"},
		{src: "private import Lib::*;"},
		{src: "part e : Engine;"},
	}},
	{name: "name declared after its use", steps: []step{
		{src: "part e : Engine;", codes: []string{"unresolved"}},
		{src: "part def Engine;"},
		{src: "part f : Engine;"},
	}},
	{name: "unresolved name stays reported", steps: []step{
		{src: "part a : Missing;", codes: []string{"unresolved"}},
		{src: "part def Present;", codes: []string{"unresolved"}},
		{src: "part b : Present;", codes: []string{"unresolved"}},
	}},
	{name: "unresolved name gates the deeper checks of later text", steps: []step{
		{src: "part def Holder { attribute n : ScalarValues::Integer; }"},
		{src: "part a : Missing;", codes: []string{"unresolved"}},
		{src: "part h : Holder { attribute redefines n = true; }", codes: []string{"unresolved"}},
	}},
	{name: "deeper checks run over every submission", steps: []step{
		{src: "part def Holder { attribute n : ScalarValues::Integer; }"},
		{src: "part h : Holder { attribute redefines n = true; }", codes: []string{"bound-feature-types"}},
		{src: "part def Other;", codes: []string{"bound-feature-types"}},
		{src: "part i : Holder { attribute redefines n = \"one\"; }", codes: []string{"bound-feature-types", "bound-feature-types"}},
	}},
	{name: "retyped name replaces its declaration", steps: []step{
		{src: "attribute x : ScalarValues::Integer;"},
		{src: "attribute y : ScalarValues::Integer = x;"},
		{src: "attribute x : ScalarValues::Boolean;", codes: []string{"binding-connector-type-conformance"}},
	}},
	{name: "import of a missing package", steps: []step{
		{src: "private import Nowhere::*;", codes: []string{"unresolved"}},
		{src: "part def Still;", codes: []string{"unresolved"}},
	}},
	{name: "submission that does not close its text", steps: []step{
		{src: "part def Before;"},
		{src: "part def Broken {", codes: []string{"syntax"}},
		{src: "part later : Before;", codes: []string{"syntax"}},
	}},
	{name: "syntax error inside a closed submission", steps: []step{
		{src: "part def Before;"},
		{src: "part def Odd { attribute ; : }", codes: []string{"syntax", "syntax"}},
		{src: "part later : Before;", codes: []string{"syntax", "syntax"}},
	}},
	{name: "reopened package that does not parse", steps: []step{
		{src: "package P { part def A; }"},
		{src: "package P { part def B", codes: []string{"syntax", "syntax"}},
		{src: "part b : P::A;", codes: []string{"syntax", "syntax"}},
	}},
	{name: "root name of a library package", steps: []step{
		{src: "part def Base;", codes: []string{"library-root-name"}},
		{src: "part b : Base;", codes: []string{"library-root-name"}},
	}},
}

// step is one submission and the codes it reports, in order.
type step struct {
	src   string
	codes []string
}

// What a submission reports is what analyzing the whole session from nothing
// reports: the same diagnostics, in the same order.
func TestSubmitDiagnosticsMatchWholeSessionAnalysis(t *testing.T) {
	for _, script := range submissionScripts {
		t.Run(script.name, func(t *testing.T) {
			s := NewSession()
			for i, st := range script.steps {
				res := s.Submit(st.src)
				var codes []string
				for _, d := range res.Diagnostics {
					codes = append(codes, d.Code)
				}
				if !slices.Equal(codes, st.codes) {
					t.Fatalf("submission %d %q: codes %q, want %q", i+1, st.src, codes, st.codes)
				}
				want := wholeSessionDiagnostics(res)
				if len(res.Diagnostics) == 0 && len(want) == 0 {
					continue
				}
				if !reflect.DeepEqual(res.Diagnostics, want) {
					t.Fatalf("submission %d %q:\n got %s\nwant %s", i+1, st.src, describe(res.Diagnostics), describe(want))
				}
			}
		})
	}
}

// describe renders diagnostics as their codes, spans and messages, in order.
func describe(ds []diag.Diagnostic) string {
	out := "["
	for i, d := range ds {
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%s@%d+%d %q", d.Code, d.Span.Offset, d.Span.Len, d.Message)
	}
	return out + "]"
}
