//go:build !sysml_re && !sysml_nosync

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// hiddenMembers is a model of n definitions with two private members each, and
// a clause for every element an annotation can name.
func hiddenMembers(tb testing.TB, n int) (*rdf.Graph, []byte, []mintedClause) {
	tb.Helper()
	var model strings.Builder
	model.WriteString("package P {\n")
	for i := range n {
		fmt.Fprintf(&model, "\tpart def D%d {\n\t\tprivate attribute a;\n\t\tprivate attribute b;\n\t}\n", i)
	}
	model.WriteString("}\n")
	data := []byte(model.String())
	graph, err := convert.SysMLToRDF("model.sysml", data)
	if err != nil {
		tb.Fatal(err)
	}
	var clauses []mintedClause
	for _, subject := range graph.Subjects() {
		if !graph.HasProperty(subject, rdf.OpenSysML+"sourceLine") {
			continue
		}
		if place, ok := aboutPlaceOf(graph, subject.Value); ok {
			clauses = append(clauses, mintedClause{change: reposync.Change{Subject: subject.Value, MintedID: "id"}, place: place})
		}
	}
	return graph, data, clauses
}

// Each declaration stands in the annotated text where the edits' shifts say. No edit is
// left to scan the model for its line ending again.
func TestAnnotationShiftsFindEachDeclaration(t *testing.T) {
	t.Parallel()
	graph, data, clauses := hiddenMembers(t, 20)
	if len(clauses) != 61 {
		t.Fatalf("%d clauses, want one for the package, each definition and each member: %v", len(clauses), clauses)
	}
	lines := source.NewLineIndex(data)
	edits := annotationEdits(data, bodiesOf(graph, lines, data, clauses), clauses)
	for _, edit := range edits {
		if edit.OwnLine {
			t.Fatalf("the edit at %d is not rendered", edit.Span.Offset)
		}
	}
	annotated := diag.Resolve(data, []diag.Resolution{{Fix: diag.Fix{Edits: edits}}})
	moved := newShifts(edits)
	for _, clause := range clauses {
		span := sourceSpan(graph, lines, clause.change.Subject)
		head, _, _ := bytes.Cut(data[span.Offset:span.End()], []byte{'\n'})
		if at := moved.at(span.Offset); span.Len == 0 || !bytes.HasPrefix(annotated[at:], head) {
			t.Errorf("%s is not at %d in the annotated text", head, at)
		}
	}
}

func BenchmarkAnnotationPlacement(b *testing.B) {
	for _, n := range []int{250, 500, 1000, 2000} {
		b.Run(fmt.Sprintf("definitions=%d", n), func(b *testing.B) {
			graph, data, clauses := hiddenMembers(b, n)
			lines := source.NewLineIndex(data)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				edits := annotationEdits(data, bodiesOf(graph, lines, data, clauses), clauses)
				moved := newShifts(edits)
				for _, clause := range clauses {
					moved.at(sourceSpan(graph, lines, clause.change.Subject).Offset)
				}
			}
		})
	}
}
