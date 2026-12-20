package passes

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// inferredTypingDiags splits out the findings the inferred typing of a collection operation
// alone makes (judged) and the ones it alone avoids (relied).
func inferredTypingDiags(diags []diag.Diagnostic) (judged, relied []diag.Diagnostic) {
	for _, d := range diags {
		switch {
		case d.Severity == diag.SeverityWarning && strings.HasSuffix(d.Message, noteInferredTyping):
			judged = append(judged, d)
		case d.Severity == diag.SeverityWarning && strings.HasSuffix(d.Message, noteSpecificationTyping):
			relied = append(relied, d)
		}
	}
	return judged, relied
}

func errorsOf(diags []diag.Diagnostic) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			out = append(out, d)
		}
	}
	return out
}

// wantOnlyInferredReliance wants src to earn n warnings, each for a member read through
// an untyped body parameter.
func wantOnlyInferredReliance(t *testing.T, n int, src string) {
	t.Helper()
	diags := libraryDiags(t, src)
	if _, relied := inferredTypingDiags(diags); len(diags) != n || len(relied) != n {
		t.Fatalf("got %v, want %d warnings of reliance on inferred typing", diags, n)
	}
}

const specificationTypingModel = `package P {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	part def Vehicle { attribute mass : Real; }
	part def Boat;
	part vs : Vehicle[*];
	attribute flags : Boolean[*];
	attribute counts : Integer[*];
	%s
}`

func specificationTypingDiags(t *testing.T, mode diag.ConformanceMode, member string) []diag.Diagnostic {
	t.Helper()
	var out []diag.Diagnostic
	for _, d := range specificationTypingDiagsAll(t, mode, member) {
		if d.Source == "type" || d.Source == "name-resolution" {
			out = append(out, d)
		}
	}
	return out
}

func specificationTypingDiagsAll(t *testing.T, mode diag.ConformanceMode, member string) []diag.Diagnostic {
	t.Helper()
	src := fmt.Sprintf(specificationTypingModel, member)
	root := parser.New(source.New("<t>", []byte(src))).ParseFile()
	idx := newTestIndex()
	idx.AddDocument("<t>", root)
	idx.ExpandWildcardImports()
	return AnalyzeWithOptions("<t>", source.KindSysML, root, nil, idx, Options{Conformance: mode})
}

// What only the inferred element type of a collection operation accepts is a warning, and
// an error under strict conformance, where the specification types the value Anything.
func TestInferredCollectionTypingReliedOnIsNonstandard(t *testing.T) {
	const transition = `state def S { state a; state b; transition first a accept when %s then b; }`
	for member, code := range map[string]string{
		`attribute m = vs.{ in v; v.mass };`:                                                 "unresolved",
		`attribute m = vs->collect { in v; v.mass };`:                                        "unresolved",
		`attribute m = vs.?{ in v; v.mass > 1.0 };`:                                          "unresolved",
		fmt.Sprintf(transition, `flags.{ in f : Boolean; f }`):                               "trigger-when-boolean",
		fmt.Sprintf(transition, `flags->reduce { in f : Boolean; in g : Boolean; f and g }`): "trigger-when-boolean",
	} {
		diags := specificationTypingDiags(t, diag.ConformanceDefault, member)
		if _, relied := inferredTypingDiags(diags); len(diags) != 1 || len(relied) != 1 || diags[0].Code != code {
			t.Errorf("%s: got %v, want one %s warning of reliance on inferred typing", member, diags, code)
		}
		strict := specificationTypingDiags(t, diag.ConformanceStrict, member)
		if len(strict) != 1 || strict[0].Severity != diag.SeverityError || strict[0].Code != code ||
			!strings.HasSuffix(strict[0].Message, noteSpecificationTyping) {
			t.Errorf("%s under strict: got %v, want one %s error", member, strict, code)
		}
	}
}

// What only the inferred element type rejects is a warning in either mode: the declared
// result of collect, reduce, select and a body is Anything, which binds anywhere.
func TestInferredCollectionTypingJudgesAsWarning(t *testing.T) {
	for member, code := range map[string]string{
		`part b : Boat = vs.{ in v : Vehicle; v };`:                         "binding-connector-type-conformance",
		`part b : Boat = vs->reduce { in x : Vehicle; in y : Vehicle; x };`: "binding-connector-type-conformance",
		`attribute s : String = counts.{ in n : Integer; n };`:              "binding-connector-type-conformance",
		`part b : Boat = vs->select { in v : Vehicle; true };`:              "binding-connector-type-conformance",
		`attribute m = flags.{ in f; f > 3 };`:                              "operator-operand-type",
	} {
		for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
			diags := specificationTypingDiags(t, mode, member)
			if judged, _ := inferredTypingDiags(diags); len(diags) != 1 || len(judged) != 1 || diags[0].Code != code {
				t.Errorf("%s (%v): got %v, want one %s warning judged by inferred typing", member, mode, diags, code)
			}
		}
	}
}

// `xs.?{…}` and `xs#(i)` keep the type of xs by the specification itself, and a typed
// body parameter is read by its declared type: neither rests on inference.
func TestSpecifiedCollectionTypingIsUnchanged(t *testing.T) {
	for _, member := range []string{
		`part b : Boat = vs.?{ in v : Vehicle; true };`,
		`part b : Boat = vs#(1);`,
	} {
		for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
			diags := specificationTypingDiags(t, mode, member)
			if len(diags) != 1 || diags[0].Severity != diag.SeverityError ||
				diags[0].Message != "cannot bind a value of type Vehicle to a feature typed by Boat" {
				t.Errorf("%s (%v): got %v, want the binding error unmarked", member, mode, diags)
			}
		}
	}
	for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
		if diags := specificationTypingDiags(t, mode, `attribute m = vs.{ in v : Vehicle; v.mass };
			part one : Vehicle = vs.?{ in v : Vehicle; v.mass > 1.0 }#(1);`); len(diags) != 0 {
			t.Errorf("typed body parameters (%v): got %v, want none", mode, diags)
		}
	}
}

// An error unrelated to a collection operation stays one beside a reliance warning.
func TestInferredCollectionTypingLeavesOtherErrors(t *testing.T) {
	diags := specificationTypingDiags(t, diag.ConformanceDefault,
		`attribute m = vs.{ in v; v.mass }; attribute s : String = 1;`)
	errs := errorsOf(diags)
	if _, relied := inferredTypingDiags(diags); len(diags) != 2 || len(relied) != 1 || len(errs) != 1 || errs[0].Source != "type" {
		t.Errorf("got %v, want the binding error beside one reliance warning", diags)
	}
}

// The reliance warning offers to write the inferred type on the untyped parameter.
func TestInferredBodyParameterTypeQuickFix(t *testing.T) {
	const member = `attribute m = vs.{ in v; v.mass };`
	diags := specificationTypingDiags(t, diag.ConformanceDefault, member)
	if len(diags) != 1 || len(diags[0].Fixes) != 1 || len(diags[0].Fixes[0].Edits) != 1 {
		t.Fatalf("got %v, want one diagnostic with one fix", diags)
	}
	src := fmt.Sprintf(specificationTypingModel, member)
	edit := diags[0].Fixes[0].Edits[0]
	fixed := src[:edit.Span.Offset] + edit.NewText + src[edit.Span.Offset+edit.Span.Len:]
	if !strings.Contains(fixed, `vs.{ in v : Vehicle; v.mass }`) {
		t.Fatalf("fix wrote %q", fixed)
	}
	for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
		if after := specificationTypingDiags(t, mode, `attribute m = vs.{ in v : Vehicle; v.mass };`); len(after) != 0 {
			t.Errorf("after the fix (%v): got %v, want none", mode, after)
		}
	}
}

// fixedBy is src after every fix of diags is applied.
func fixedBy(src string, diags []diag.Diagnostic) string {
	var edits []diag.Edit
	for _, d := range diags {
		for _, fix := range d.Fixes {
			edits = append(edits, fix.Edits...)
		}
	}
	slices.SortFunc(edits, func(a, b diag.Edit) int { return b.Span.Offset - a.Span.Offset })
	for _, edit := range edits {
		src = src[:edit.Span.Offset] + edit.NewText + src[edit.Span.Offset+edit.Span.Len:]
	}
	return src
}

// wantFixedClean wants the fixes of member's one reliance warning to write declared in
// its place and to leave nothing to report under either conformance mode.
func wantFixedClean(t *testing.T, member, declared string) {
	t.Helper()
	diags := specificationTypingDiags(t, diag.ConformanceDefault, member)
	if _, relied := inferredTypingDiags(diags); len(diags) != 1 || len(relied) != 1 {
		t.Fatalf("got %v, want one reliance warning", diags)
	}
	if fixed := fixedBy(member, rebased(diags, -strings.Index(specificationTypingModel, "%s"))); fixed != declared {
		t.Fatalf("fixes wrote %q, want %q", fixed, declared)
	}
	for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
		if after := specificationTypingDiags(t, mode, declared); len(after) != 0 {
			t.Errorf("after the fixes (%v): got %v, want none", mode, after)
		}
	}
}

// rebased moves the fixes of diags by delta, from the model's offsets to the member's.
func rebased(diags []diag.Diagnostic, delta int) []diag.Diagnostic {
	out := make([]diag.Diagnostic, len(diags))
	for i, d := range diags {
		out[i] = d
		out[i].Fixes = nil
		for _, fix := range d.Fixes {
			moved := diag.Fix{Title: fix.Title}
			for _, edit := range fix.Edits {
				edit.Span.Offset += delta
				moved.Edits = append(moved.Edits, edit)
			}
			out[i].Fixes = append(out[i].Fixes, moved)
		}
	}
	return out
}

// The fix writes a type no bare name reaches by its qualified name, each segment quoted
// as notation needs.
func TestInferredBodyParameterTypeQuickFixQuotesNames(t *testing.T) {
	wantFixedClean(t,
		`package 'My Pkg' { part def 'My Vehicle' { attribute mass : Real; } }
	part ws : 'My Pkg'::'My Vehicle'[*];
	attribute m = ws.{ in w; w.mass };`,
		`package 'My Pkg' { part def 'My Vehicle' { attribute mass : Real; } }
	part ws : 'My Pkg'::'My Vehicle'[*];
	attribute m = ws.{ in w : P::'My Pkg'::'My Vehicle'; w.mass };`)
}

// A member read in a nested body through an outer untyped parameter is fixed on the
// outer body, where that parameter is declared.
func TestInferredBodyParameterTypeQuickFixReachesOuterBody(t *testing.T) {
	wantFixedClean(t,
		`attribute ok = vs->forAll{ in v; flags->exists{ in f; v.mass > 1.0 } };`,
		`attribute ok = vs->forAll{ in v : Vehicle; flags->exists{ in f; v.mass > 1.0 } };`)
}

// A parameter of the nested body that shadows the outer one is the one the read names.
func TestInferredBodyParameterTypeQuickFixTakesInnermostNamed(t *testing.T) {
	wantFixedClean(t,
		`attribute ok = flags->forAll{ in v; vs->exists{ in v; v.mass > 1.0 } };`,
		`attribute ok = flags->forAll{ in v; vs->exists{ in v : Vehicle; v.mass > 1.0 } };`)
}

// An error the specification's typing shares stays one on an expression that also relies
// on the inferred typing: a selection's predicate decides neither its type nor its count.
func TestSpecifiedErrorStaysAroundInferredReliance(t *testing.T) {
	for _, member := range []string{
		`part v1 : Vehicle; part two : Vehicle[2] = v1.?{ in v; v.mass > 1.0 };`,
		`part b : Boat = vs.?{ in v; v.mass > 1.0 };`,
	} {
		diags := specificationTypingDiags(t, diag.ConformanceDefault, member)
		errs := errorsOf(diags)
		if _, relied := inferredTypingDiags(diags); len(diags) != 2 || len(relied) != 1 || len(errs) != 1 || errs[0].Source != "type" {
			t.Errorf("%s: got %v, want the binding error beside one reliance warning", member, diags)
		}
	}
}

// countedPass counts the times a document is judged after the type passes.
type countedPass struct{ runs *int }

func (countedPass) Level() PassLevel { return LevelConstraint }

func (p countedPass) Run(*Context, string, *ast.RootNamespace) []diag.Diagnostic {
	*p.runs++
	return nil
}

func judgings(t *testing.T, member string) int {
	t.Helper()
	src := fmt.Sprintf(specificationTypingModel, member)
	root := parser.New(source.New("<t>", []byte(src))).ParseFile()
	idx := newTestIndex()
	idx.AddDocument("<t>", root)
	idx.ExpandWildcardImports()
	runs := 0
	reg := NewRegistry()
	reg.Register(NameResolutionPass{})
	reg.Register(TypeCheckPass{})
	reg.Register(countedPass{&runs})
	reg.Run(NewContextWithOptions("<t>", source.KindSysML, idx, nil, Options{}), "<t>", root)
	return runs
}

// A document is judged a second time only once an inferred collection type has answered
// and, past a reliance on it, only by a pass with an error to confirm.
func TestSpecificationTypingJudgesOnlyInferredAnswers(t *testing.T) {
	for member, want := range map[string]int{
		"attribute n : Integer = SequenceFunctions::size(vs);":                 1,
		"attribute n : Integer = counts#(1);":                                  1,
		"attribute ok : Boolean = vs->exists{ in v : Vehicle; v.mass > 1.0 };": 1,
		"attribute m = vs.{ in v; v.mass };":                                   1,
		"attribute ds : Real[*] = vs.{ in v : Vehicle; v.mass };":              2,
		"attribute ds : Real[*] = vs->collect{ in v : Vehicle; v.mass };":      2,
	} {
		if got := judgings(t, member); got != want {
			t.Errorf("%s: judged %d times, want %d", member, got, want)
		}
	}
}

// sharedJudgings analyzes the documents in turn over one resolver and model, as a
// workspace does, and returns each one's judgings after the type passes and its findings.
func sharedJudgings(t *testing.T, srcs ...string) (runs []int, found [][]diag.Diagnostic) {
	t.Helper()
	idx := newTestIndex()
	roots := make([]*ast.RootNamespace, len(srcs))
	for i, src := range srcs {
		name := fmt.Sprintf("<t%d>", i)
		roots[i] = parser.New(source.New(name, []byte(src))).ParseFile()
		idx.AddDocument(name, roots[i])
	}
	idx.ExpandWildcardImports()
	resolver := resolve.New(idx)
	model := NewTypedModel(resolver)
	resolver.SetModel(model)
	for i, root := range roots {
		name := fmt.Sprintf("<t%d>", i)
		n := 0
		reg := NewRegistry()
		reg.Register(NameResolutionPass{})
		reg.Register(TypeCheckPass{})
		reg.Register(countedPass{&n})
		ctx := NewContextWithOptions(name, source.KindSysML, idx, nil, Options{})
		Shared{Resolver: resolver, Model: model}.Share(ctx)
		var diags []diag.Diagnostic
		resolver.InDocument(name, func() { diags = reg.Run(ctx, name, root) })
		runs, found = append(runs, n), append(found, diags)
	}
	return runs, found
}

// Over a model kept across analyses, an inferred answer given for one document does not
// have the documents after it judged a second time.
func TestSpecificationTypingJudgesPerDocumentOverSharedModel(t *testing.T) {
	inferring := fmt.Sprintf(specificationTypingModel, "attribute m = vs.{ in v : Vehicle; v.mass };")
	const plain = `package Q { part def W { attribute n : ScalarValues::Integer = 1; } part w : W; }`
	// A document reading a value another one types by inference is judged twice itself.
	const reading = `package R { private import P::*; attribute k : ScalarValues::String = m; }`
	runs, _ := sharedJudgings(t, plain, inferring, strings.Replace(plain, "Q", "Q2", 1), reading)
	if want := []int{1, 2, 1, 2}; !slices.Equal(runs, want) {
		t.Errorf("judged %v times, want %v", runs, want)
	}
}

// A document applying a collection operation is judged a second time though the model
// answers from what an earlier query memoized, which it does not count again.
func TestSpecificationTypingJudgesOverMemoizedAnswer(t *testing.T) {
	for _, member := range []string{"attribute m = vs.{ in v; v.mass };", "attribute m = vs.?{ in v; v.mass > 1.0 };"} {
		src := fmt.Sprintf(specificationTypingModel, member)
		root := parser.New(source.New("<t>", []byte(src))).ParseFile()
		idx := newTestIndex()
		idx.AddDocument("<t>", root)
		idx.ExpandWildcardImports()
		opts := Options{Conformance: diag.ConformanceStrict}
		want := AnalyzeWithOptions("<t>", source.KindSysML, root, nil, idx, opts)
		if len(errorsOf(want)) != 1 {
			t.Fatalf("%s: got %v, want one error under strict conformance", member, want)
		}
		resolver := resolve.New(idx)
		model := NewTypedModel(resolver)
		resolver.SetModel(model)
		shared := Shared{Resolver: resolver, Model: model}
		// The first analysis stands for a query outside any document's, an editor request.
		ctx := NewContextWithOptions("<t>", source.KindSysML, idx, nil, opts)
		shared.Share(ctx)
		DefaultRegistry().Run(ctx, "<t>", root)
		got, _ := AnalyzeShared("<t>", source.KindSysML, root, nil, opts, shared)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v over the memoized answer, want %v", member, got, want)
		}
	}
}
