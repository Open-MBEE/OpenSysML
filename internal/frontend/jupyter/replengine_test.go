package jupyter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	_ "github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext/all" // the kernel links every REPL extension
)

// recorder is an Output that keeps what a cell produced.
type recorder struct {
	streams  []string
	displays []MIMEBundle
	results  []MIMEBundle
	errors   []string
}

func (r *recorder) Stream(name, text string)                  { r.streams = append(r.streams, name+": "+text) }
func (r *recorder) Display(data MIMEBundle, _ map[string]any) { r.displays = append(r.displays, data) }
func (r *recorder) Result(data MIMEBundle)                    { r.results = append(r.results, data) }
func (r *recorder) Error(name, value string, _ []string) {
	r.errors = append(r.errors, name+": "+value)
}

func (r *recorder) text() string { return strings.Join(r.streams, "") }

func newEngine(t *testing.T) *REPLEngine {
	t.Helper()
	return NewREPLEngine(repl.NewSession())
}

func mustRun(t *testing.T, e *REPLEngine, code string) *recorder {
	t.Helper()
	out := &recorder{}
	if err := e.Execute(code, out); err != nil {
		t.Fatalf("Execute(%q) = %v", code, err)
	}
	return out
}

func mustFail(t *testing.T, e *REPLEngine, code string) *ExecError {
	t.Helper()
	err := e.Execute(code, &recorder{})
	var failure *ExecError
	if !errors.As(err, &failure) {
		t.Fatalf("Execute(%q) = %v, want an ExecError", code, err)
	}
	return failure
}

func TestCellsAccumulateIntoOneSession(t *testing.T) {
	e := newEngine(t)
	out := mustRun(t, e, "private import ScalarValues::*;\npackage Demo {\n  part def Wheel { attribute diameter : Real = 16.0; }\n}")
	if !strings.Contains(out.text(), "✓ package Demo") {
		t.Errorf("declaration output = %q", out.text())
	}
	out = mustRun(t, e, "Demo::Wheel::diameter + 1")
	if len(out.results) != 1 || !strings.Contains(out.results[0][mimeText].(string), "= 17.0") {
		t.Errorf("expression result = %v", out.results)
	}
	out = mustRun(t, e, "%eval Demo::Wheel::diameter")
	if !strings.Contains(out.text(), "= 16.0") {
		t.Errorf("%%eval output = %q", out.text())
	}
}

func TestACellMayMixDeclarationsAndExpressions(t *testing.T) {
	e := newEngine(t)
	out := mustRun(t, e, "private import ScalarValues::*;\npackage Demo {\n  part def Wheel { attribute diameter : Real = 16.0; }\n}\n1 + 2\nDemo::Wheel::diameter + 1")
	if !strings.Contains(out.text(), "✓ package Demo") {
		t.Errorf("declaration output = %q", out.text())
	}
	if len(out.results) != 2 {
		t.Fatalf("results = %v, want one per expression", out.results)
	}
	if first := out.results[0][mimeText].(string); !strings.Contains(first, "= 3") {
		t.Errorf("first result = %q", first)
	}
	if second := out.results[1][mimeText].(string); !strings.Contains(second, "= 17.0") {
		t.Errorf("second result = %q", second)
	}
}

func TestACellRunsItsStatementsInOrderAndStopsAtTheFirstFailure(t *testing.T) {
	e := newEngine(t)
	out := &recorder{}
	err := e.Execute("part def A;\n%print A\n%print Nope\n%print A", out)
	var failure *ExecError
	if !errors.As(err, &failure) || failure.Name != "CommandError" {
		t.Fatalf("Execute = %v, want a CommandError for the missing name", err)
	}
	if got := out.text(); strings.Count(got, "part def A") != 2 {
		t.Errorf("output before the failure = %q, want the declaration and one %%print", got)
	}
}

func TestFailuresAreNamedByWhatFailed(t *testing.T) {
	cases := map[string]string{
		"part def B { attribute x : Nope; }": "SubmissionError",
		"%nosuchcommand":                     "UnknownCommand",
		"%print Nope":                        "CommandError",
		"%render nothing":                    "RenderError",
		"%render":                            "UsageError",
		"%viz":                               "UsageError",
		"%viz --view nope Demo":              "UsageError",
		"%viz --style nosuch Demo":           "UsageError",
		"%viz nothing":                       "RenderError",
		"%render-document":                   "UsageError",
		"1 +":                                "SubmissionError",
	}
	for code, want := range cases {
		// Each in its own session, so a failure is judged on its own.
		e := newEngine(t)
		if got := mustFail(t, e, code); got.Name != want {
			t.Errorf("Execute(%q) failed as %s (%s), want %s", code, got.Name, got.Value, want)
		} else if got.Value == "" || len(got.Traceback) == 0 {
			t.Errorf("Execute(%q) failed without a value or traceback: %+v", code, got)
		}
	}
}

func TestQuitDoesNotEndTheKernel(t *testing.T) {
	e := newEngine(t)
	out := mustRun(t, e, "%quit")
	if !strings.Contains(out.text(), "shutdown") {
		t.Errorf("%%quit printed %q, want a pointer to the notebook's shutdown", out.text())
	}
	mustRun(t, e, "part def A;")
}

const viewModel = `private import ScalarValues::*;
private import Views::*;
package Demo {
  part def Wheel { attribute diameter : Real = 16.0; }
  part w : Wheel;
}
view def Table { render asElementTable; }
view parts : Table { expose Demo::*; }
view def Inter { render asInterconnectionDiagram; }
view diag : Inter { expose Demo::*; }
`

func TestRenderedViewsAreShownInTheirForm(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, viewModel)
	cases := []struct {
		code string
		mime string
		mark string
	}{
		{"%render parts markdown", mimeMarkdown, "| Element |"},
		{"%render parts csv", mimeCSV, "Element,Kind"},
		{"%render parts tsv", mimeTSV, "Element\tKind"},
		{"%render diag mermaid", mimeMermaid, "flowchart"},
		{"%render diag dot", mimeDot, "digraph"},
		{"%render diag", mimeText, "interconnection"},
	}
	for _, tc := range cases {
		out := mustRun(t, e, tc.code)
		if len(out.displays) != 1 {
			t.Errorf("%s produced %d displays, want 1", tc.code, len(out.displays))
			continue
		}
		data := out.displays[0]
		if _, ok := data[mimeText]; !ok {
			t.Errorf("%s has no text/plain fallback", tc.code)
		}
		if got, _ := data[tc.mime].(string); !strings.Contains(got, tc.mark) {
			t.Errorf("%s %s = %q, want it to contain %q", tc.code, tc.mime, got, tc.mark)
		}
	}
}

func TestInstanceFeaturesAsJSONAreShownAsJSON(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, viewModel)
	mustRun(t, e, "%instantiate Demo::w")
	out := mustRun(t, e, "%features Demo::w json")
	if len(out.displays) != 1 {
		t.Fatalf("%d displays, want 1", len(out.displays))
	}
	if _, ok := out.displays[0][mimeJSON].(map[string]any); !ok {
		t.Errorf("application/json = %T, want a decoded object", out.displays[0][mimeJSON])
	}
}

func TestDocumentsRenderAsMarkdown(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, `package Hello {
  private import DocumentQueries::*;
  private import ScalarValues::*;
  part def HelloReport :> Document {
    attribute redefines title = "Wheels";
    part greeting : Paragraph { attribute redefines text = "Every wheel."; }
  }
}`)
	out := mustRun(t, e, "%render-document Hello::HelloReport")
	if len(out.displays) != 1 {
		t.Fatalf("%d displays, want 1: %q", len(out.displays), out.text())
	}
	if got, _ := out.displays[0][mimeMarkdown].(string); !strings.Contains(got, "Wheels") {
		t.Errorf("text/markdown = %q", got)
	}
}

func TestDocumentsRenderAsHTMLOnRequest(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, `package Hello {
  private import DocumentQueries::*;
  private import ScalarValues::*;
  part def HelloReport :> Document {
    attribute redefines title = "Wheels";
    part greeting : Paragraph { attribute redefines text = "Every wheel."; }
  }
}`)
	out := mustRun(t, e, "%render-document Hello::HelloReport html")
	if len(out.displays) != 1 {
		t.Fatalf("%d displays, want 1: %q", len(out.displays), out.text())
	}
	got, _ := out.displays[0][mimeHTML].(string)
	if !strings.Contains(got, "Wheels") || !strings.Contains(got, "<p") {
		t.Errorf("text/html = %q", got)
	}
	if strings.Contains(got, "<html") {
		t.Error("text/html is a whole page, not a fragment for the notebook's page")
	}
	if _, markdown := out.displays[0][mimeMarkdown]; markdown {
		t.Error("the HTML display also carries text/markdown")
	}
	// The form words still read before it.
	out = mustRun(t, e, "%render-document Hello::HelloReport mermaid html")
	if got, _ := out.displays[0][mimeHTML].(string); !strings.Contains(got, "Wheels") {
		t.Errorf("text/html with a form = %q", got)
	}
}

func TestCompletionSpansTheWordAtTheCursorInRuneOffsets(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "package Demo { part def Wheel; }")
	c := e.Complete("%ev", 3)
	if !contains(c.Matches, "%eval") || c.CursorStart != 0 || c.CursorEnd != 3 {
		t.Errorf("Complete(%%ev) = %+v", c)
	}
	// Completion is of the cursor's line, and the span is spelled in rune offsets
	// of the whole cell: the first line holds two-byte runes.
	code := "// äöü\n%eval Demo::Wh"
	cursor := len([]rune(code))
	c = e.Complete(code, cursor)
	if !contains(c.Matches, "Demo::Wheel") {
		t.Errorf("Complete(%q) = %+v", code, c)
	}
	if c.CursorEnd != cursor || c.CursorStart != cursor-len("Demo::Wh") {
		t.Errorf("Complete(%q) spans %d..%d, want %d..%d", code, c.CursorStart, c.CursorEnd, cursor-len("Demo::Wh"), cursor)
	}
	if c := e.Complete("%eval", 99); c.CursorEnd != 5 {
		t.Errorf("a cursor past the end is clamped: %+v", c)
	}
}

func TestIsCompleteFollowsTheContinuationRule(t *testing.T) {
	e := newEngine(t)
	cases := map[string]IsCompleteStatus{
		"":                    Complete,
		"package P {":         Incomplete,
		"package P {\n  part": Incomplete,
		"package P {}":        Complete,
		"%eval 1 +":           Complete,
		"part def A;\n%help":  Complete,
	}
	for code, want := range cases {
		status, indent := e.IsComplete(code)
		if status != want {
			t.Errorf("IsComplete(%q) = %s, want %s", code, status, want)
		}
		if (indent != "") != (want == Incomplete) {
			t.Errorf("IsComplete(%q) indent = %q", code, indent)
		}
	}
}

func TestInspectionPrintsTheNameUnderTheCursor(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "private import ScalarValues::*;\npackage Demo { part def Wheel { attribute diameter : Real = 16.0; } }")
	in := e.Inspect("%eval Demo::Wheel::diameter + 1", 12, 0)
	if !in.Found || !strings.Contains(in.Data[mimeText].(string), "attribute diameter") {
		t.Errorf("Inspect = %+v", in)
	}
	if in := e.Inspect("zzz", 1, 0); in.Found {
		t.Errorf("an unknown name was found: %+v", in)
	}
	if in := e.Inspect("   ", 1, 0); in.Found {
		t.Errorf("whitespace was found: %+v", in)
	}
}

func TestNameAtReadsTheQualifiedNameAroundTheOffset(t *testing.T) {
	for code, want := range map[string]string{
		"%eval A::B::c + 1": "A::B::c",
		"x = Demo::w;":      "Demo::w",
		"ä::b":              "ä::b",
	} {
		at := strings.Index(code, "::") + 1
		if got := nameAt(code, at); got != want {
			t.Errorf("nameAt(%q, %d) = %q, want %q", code, at, got, want)
		}
	}
}

func TestInterruptStopsARunningCommandAndTheNextCellRuns(t *testing.T) {
	e := newEngine(t)
	if err := e.Session().SetBudgets(hugeBudgets(t, e)); err != nil {
		t.Fatal(err)
	}
	mustRun(t, e, "action spin {\n  first start;\n  merge m;\n  action a;\n  succession first start then m;\n  succession first m then a;\n  succession first a then m;\n}")
	mustRun(t, e, "%action spin")
	done := make(chan error, 1)
	go func() { done <- e.Execute("%continue", &recorder{}) }()
	time.Sleep(200 * time.Millisecond)
	e.Interrupt()
	select {
	case err := <-done:
		var failure *ExecError
		if !errors.As(err, &failure) || failure.Name != "KeyboardInterrupt" {
			t.Fatalf("interrupted %%continue = %v, want KeyboardInterrupt", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the continue command did not stop within ten seconds of the interrupt")
	}
	mustRun(t, e, "1 + 1")
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// hugeBudgets are the session's budgets with the action step budget raised so
// far that only an interrupt ends a spinning action.
func hugeBudgets(t *testing.T, e *REPLEngine) runtime.Budgets {
	t.Helper()
	b := e.Session().Budgets()
	b.MaxActionSteps = 1 << 40
	return b
}

const vizKernelModel = `package P {
  part def Wheel;
  part def Car { part fl : Wheel; part fr : Wheel; connect fl to fr; }
  part car : Car { part a : Wheel; part b : Wheel; connect a to b; }
  state def Lamp { state off; state on; transition off then on; }
  action def Start { action a; action b; first a then b; }
}
`

// %viz with no form shows a diagram: Mermaid, and the DOT the kind is drawn in,
// as SVG where Graphviz draws it; a form asked for is shown as %render shows it.
func TestVizShowsADiagram(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, vizKernelModel)
	cases := []struct {
		code string
		mark string
	}{
		{"%viz P::Car", "flowchart"},
		{"%viz P::car", "flowchart LR"},
		{"%viz --view STATE P::Lamp", "stateDiagram-v2"},
		{"%viz P::Lamp", "stateDiagram-v2"},
		{"%viz P::Start", "flowchart"},
		{"%viz --style LR --style ortholine P::Car P::Lamp", "flowchart LR"},
	}
	for _, c := range cases {
		out := mustRun(t, e, c.code)
		if len(out.displays) != 1 {
			t.Fatalf("%s displayed %d bundles, want 1", c.code, len(out.displays))
		}
		bundle := out.displays[0]
		mermaid, ok := bundle[mimeMermaid].(string)
		if !ok || !strings.Contains(mermaid, c.mark) {
			t.Errorf("%s: %s = %q, want a diagram holding %q", c.code, mimeMermaid, bundle[mimeMermaid], c.mark)
		}
		dot, ok := bundle[mimeDot].(string)
		if !ok || !strings.Contains(dot, "digraph") {
			t.Errorf("%s: %s = %q, want the DOT source beside the Mermaid", c.code, mimeDot, bundle[mimeDot])
		}
		if text, ok := bundle[mimeText].(string); !ok || text != mermaid {
			t.Errorf("%s: %s = %q, want the Mermaid source as the plain text", c.code, mimeText, bundle[mimeText])
		}
		if svg, ok := bundle[mimeSVG].(string); ok != dotDrawn() || ok && !strings.Contains(svg, "<svg") {
			t.Errorf("%s: %s present = %t, want %t (Graphviz drawn)", c.code, mimeSVG, ok, dotDrawn())
		}
	}
	out := mustRun(t, e, "%viz --style showinherited P::Car")
	if mermaid, _ := out.displays[0][mimeMermaid].(string); !strings.Contains(mermaid, "%% not represented: style SHOWINHERITED (show inherited members) is not drawn") {
		t.Errorf("a pilot style not drawn was not noted in the diagram:\n%s", mermaid)
	}
	out = mustRun(t, e, "%viz --style compmost P::Car")
	if mermaid, _ := out.displays[0][mimeMermaid].(string); !strings.Contains(mermaid, "fl : Wheel") || strings.Contains(mermaid, "not represented: style") {
		t.Errorf("the pilot's COMPMOST style did not fold Car's parts into compartment rows:\n%s", mermaid)
	}
	out = mustRun(t, e, "%viz --style ortholine P::Car")
	if dot, _ := out.displays[0][mimeDot].(string); !strings.Contains(dot, "splines=ortho") {
		t.Errorf("the pilot's ORTHOLINE style did not route the DOT edges orthogonally:\n%s", dot)
	}
	out = mustRun(t, e, "%viz --view SEQUENCE P::Car")
	if bundle := out.displays[0]; bundle[mimeMermaid] == nil || bundle[mimeDot] != nil {
		t.Errorf("a sequence diagram, which DOT does not draw, was shown as %v", bundle)
	}
	out = mustRun(t, e, "%viz text P::Car")
	if bundle := out.displays[0]; bundle[mimeMermaid] != nil || !strings.Contains(bundle[mimeText].(string), "tree rendering") {
		t.Errorf("the text form asked for was shown as %v", bundle)
	}
	out = mustRun(t, e, "%viz P::Car dot")
	if bundle := out.displays[0]; bundle[mimeDot] == nil || bundle[mimeMermaid] != nil {
		t.Errorf("the dot form asked for was shown as %v", bundle)
	}
	failure := mustFail(t, e, "%viz --view nope P::Car")
	if failure.Name != "UsageError" || !strings.Contains(failure.Value, `unknown view "nope"`) || !slices.ContainsFunc(failure.Traceback, func(line string) bool { return strings.HasPrefix(line, "usage: %viz") }) {
		t.Errorf("a usage problem failed as %+v", failure)
	}
	failure = mustFail(t, e, "%viz P::Car P::Nope")
	if failure.Name != "RenderError" || !strings.Contains(failure.Value, "P::Nope") {
		t.Errorf("an unresolved name failed as %+v", failure)
	}
}

// dotDrawn reports whether the kernel can draw DOT as SVG here.
func dotDrawn() bool {
	_, ok := drawDot("digraph { a -> b }")
	return ok
}

func TestACellMayLoadAnotherNotebookAndUseItsNames(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other.ipynb")
	data, err := json.Marshal(map[string]any{
		"cells": []map[string]any{
			{"cell_type": "markdown", "metadata": map[string]any{}, "source": "# A wheel"},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": []string{
				"%verbosity quiet\n",
				"private import ScalarValues::*;\n",
				"package Demo {\n",
				"  part def Wheel { attribute diameter : Real = 16.0; }\n",
				"}\n",
				"Demo::Wheel::diameter + 1\n",
			}},
			{"cell_type": "code", "metadata": map[string]any{}, "outputs": []any{}, "source": "%instantiate Demo::Wheel\n"},
		},
		"metadata": map[string]any{"kernelspec": map[string]any{"language": "sysml", "name": "sysml"}},
		"nbformat": 4, "nbformat_minor": 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, data, 0o600); err != nil {
		t.Fatal(err)
	}

	e := newEngine(t)
	out := mustRun(t, e, "%load "+other)
	for _, want := range []string{
		"loaded " + other + ": 2 of 2 code cells, 1 declaration",
		"skipped 2 % command lines and 1 expression line",
		"✓ package Demo",
	} {
		if !strings.Contains(out.text(), want) {
			t.Errorf("want %q in the load report:\n%s", want, out.text())
		}
	}
	if len(out.results) != 0 {
		t.Errorf("the other notebook's expression was evaluated: %v", out.results)
	}
	out = mustRun(t, e, "Demo::Wheel::diameter + 1")
	if len(out.results) != 1 || !strings.Contains(out.results[0][mimeText].(string), "= 17.0") {
		t.Errorf("the loaded names are not usable: %v", out.results)
	}
	// The other notebook's %verbosity did not run: a declaration is still echoed.
	out = mustRun(t, e, "package Spare { part def Rim; }")
	if !strings.Contains(out.text(), "✓ package Spare") {
		t.Errorf("declaration output = %q", out.text())
	}
}

func TestLoadingAPythonNotebookIsACommandError(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "analysis.ipynb")
	nb := `{"cells": [{"cell_type": "code", "metadata": {}, "outputs": [], "source": "print(1)"}], "metadata": {"kernelspec": {"language": "python", "name": "python3"}}, "nbformat": 4, "nbformat_minor": 5}`
	if err := os.WriteFile(other, []byte(nb), 0o600); err != nil {
		t.Fatal(err)
	}
	failure := mustFail(t, newEngine(t), "%load "+other)
	if failure.Name != "CommandError" || !strings.Contains(failure.Value, "a python notebook") {
		t.Errorf("failure = %+v, want a CommandError naming the python notebook", failure)
	}
}

// A cell the session rejects leaves nothing behind: the corrected expression
// of the next cell evaluates as it did before the rejected one.
func TestARejectedCellDoesNotHoldBackTheNextOne(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "calc add { in x; in y; x + y }")
	mustRun(t, e, "private import SI::*;")
	answer := func(cell string) {
		t.Helper()
		out := mustRun(t, e, cell)
		if len(out.results) != 1 || !strings.Contains(out.results[0][mimeText].(string), "10.02 [m]") {
			t.Fatalf("Execute(%q) results = %v, want 10.02 [m]", cell, out.results)
		}
	}
	answer("add(10 [m], 20 [mm])")
	if got := mustFail(t, e, "add(10 [m], 20 [mm]);"); got.Name != "SubmissionError" {
		t.Fatalf("the trailing semicolon failed as %s (%s), want SubmissionError", got.Name, got.Value)
	}
	answer("add(10 [m], 20 [mm])")
}

// %viz of a calculation shows its parameters in the Mermaid diagram the kernel
// bundles first: pins no edge reaches are listed in a parameters compartment.
func TestVizListsACalculationsParameters(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "package A {\n  private import ScalarValues::*;\n  calc add {\n    in x : Integer;\n    in y : Integer;\n    return : Integer;\n    x + y\n  }\n}\n")
	out := mustRun(t, e, "%viz A::add")
	if len(out.displays) != 1 {
		t.Fatalf("%%viz displayed %d bundles, want 1", len(out.displays))
	}
	mermaid, _ := out.displays[0][mimeMermaid].(string)
	for _, want := range []string{"flowchart", "parameters\nin x\nin y\nout result"} {
		if !strings.Contains(mermaid, want) {
			t.Errorf("%%viz A::add Mermaid lacks %q:\n%s", want, mermaid)
		}
	}
	if strings.Contains(mermaid, "pin(s) not drawn") {
		t.Errorf("%%viz A::add Mermaid notices pins it lists:\n%s", mermaid)
	}
}

func TestRenderRunEmitsRichForms(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "package RunDemo {\n  state def Lamp {\n    entry; then off;\n    state off;\n    state on;\n    transition first off then on;\n  }\n}\n")

	// Without a recorded trace, %render-run fails with RenderError.
	if failure := mustFail(t, e, "%render-run timeline mermaid"); failure.Name != "RenderError" {
		t.Fatalf("%%render-run without trace = %+v, want RenderError", failure)
	}
	// Usage error returns UsageError.
	if failure := mustFail(t, e, "%render-run"); failure.Name != "UsageError" {
		t.Fatalf("bare %%render-run = %+v, want UsageError", failure)
	}

	mustRun(t, e, "%trace record")
	mustRun(t, e, "%state RunDemo::Lamp")
	mustRun(t, e, "%step")

	cases := []struct {
		form string
		mime string
		mark string
	}{
		{"mermaid", mimeMermaid, "gantt"},
		{"svg", mimeSVG, "<svg"},
		{"svg-animated", mimeSVG, "<svg"},
		{"text", mimeText, ""},
	}
	for _, c := range cases {
		out := mustRun(t, e, "%render-run timeline "+c.form)
		if len(out.displays) != 1 {
			t.Fatalf("%%render-run timeline %s displayed %d bundles, want 1", c.form, len(out.displays))
		}
		bundle := out.displays[0]
		got, ok := bundle[c.mime].(string)
		if !ok || (c.mark != "" && !strings.Contains(got, c.mark)) {
			t.Errorf("%%render-run timeline %s: %s = %q, want substring %q", c.form, c.mime, bundle[c.mime], c.mark)
		}
		if _, ok := bundle[mimeText].(string); !ok {
			t.Errorf("%%render-run timeline %s lacks %s", c.form, mimeText)
		}
	}
	if failure := mustFail(t, e, "%render-run timeline markdown"); failure.Name != "RenderError" {
		t.Errorf("unsupported form = %+v, want RenderError", failure)
	}
}

func TestRenderDocumentAsciiDoc(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, `package Hello {
  private import DocumentQueries::*;
  private import ScalarValues::*;
  part def HelloReport :> Document {
    attribute redefines title = "Wheels";
    part greeting : Paragraph { attribute redefines text = "Every wheel."; }
  }
}`)
	out := mustRun(t, e, "%render-document Hello::HelloReport asciidoc")
	if len(out.displays) != 1 {
		t.Fatalf("%d displays, want 1: %q", len(out.displays), out.text())
	}
	got, _ := out.displays[0][mimeAsciiDoc].(string)
	if !strings.Contains(got, "= Wheels") || !strings.Contains(got, "Every wheel.") {
		t.Errorf("text/asciidoc = %q", got)
	}
	if _, markdown := out.displays[0][mimeMarkdown]; markdown {
		t.Error("the AsciiDoc display also carries text/markdown")
	}
	// Diagram form words still read before asciidoc.
	out = mustRun(t, e, "%render-document Hello::HelloReport mermaid asciidoc")
	if got, _ := out.displays[0][mimeAsciiDoc].(string); !strings.Contains(got, "= Wheels") {
		t.Errorf("text/asciidoc with a form = %q", got)
	}
}

func TestRichJSONCommands(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "package G {\n  action def Drive {\n    first start;\n    action go;\n    succession first start then go;\n  }\n}\n")
	out := mustRun(t, e, "%graphs G::Drive")
	if len(out.displays) != 1 {
		t.Fatalf("%%graphs displayed %d bundles, want 1", len(out.displays))
	}
	if _, ok := out.displays[0][mimeJSON]; !ok {
		t.Errorf("%%graphs bundle lacks %s: %v", mimeJSON, out.displays[0])
	}
	if !returnsJSON("%optimize", []string{"P::M", "-json"}) {
		t.Errorf("returnsJSON(%q, -json) = false, want true", "%optimize")
	}
	if returnsJSON("%optimize", []string{"P::M"}) {
		t.Errorf("returnsJSON(%q) = true, want false", "%optimize")
	}
	if !returnsJSON("%configure", []string{"P::M", "-json"}) {
		t.Errorf("returnsJSON(%q, -json) = false, want true", "%configure")
	}
}

func TestInspectFindsQuotedNames(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "package 'My Pkg' {\n  part def 'SA-506';\n  part def Car;\n}\n")

	for _, tc := range []struct {
		code   string
		cursor int
		want   string
	}{
		{"'My Pkg'::Car", 3, "part def Car"},
		{"'My Pkg'::Car", len("'My Pkg'::Car"), "part def Car"},
		{"'My Pkg'::'SA-506'", 12, "part def 'SA-506'"},
		{"part x : 'My Pkg'::'SA-506';", 22, "part def 'SA-506'"},
		{`attribute s = "it's"; part x : 'My Pkg'::Car;`, len(`attribute s = "it's"; part x : 'My Pkg'::Ca`), "part def Car"},
		{`/* don't */ part x : 'My Pkg'::'SA-506';`, len(`/* don't */ part x : 'My Pkg'::'SA`), "part def 'SA-506'"},
		{`//* don't */ part x : 'My Pkg'::Car;`, len(`//* don't */ part x : 'My Pkg'::Ca`), "part def Car"},
		{"attribute s = \"unclosed\npart x : 'My Pkg'::Car;", len("attribute s = \"unclosed\npart x : 'My Pkg'::Ca"), "part def Car"},
		{"attribute s = \"x\n'\"; part x : 'My Pkg'::Car;", len("attribute s = \"x\n'\"; part x : 'My Pkg'::Ca"), "part def Car"},
		{"part p :> 'My Pkg'::", len("part p :> 'My Pkg':"), "package 'My Pkg'"},
		{"part p :> 'My Pkg'::", len("part p :> 'My Pkg'::"), "package 'My Pkg'"},
	} {
		ins := e.Inspect(tc.code, tc.cursor, 0)
		if !ins.Found {
			t.Errorf("Inspect(%q, %d) Found = false, want true", tc.code, tc.cursor)
			continue
		}
		if text, _ := ins.Data[mimeText].(string); !strings.Contains(text, tc.want) {
			t.Errorf("Inspect(%q, %d) = %q, want %q", tc.code, tc.cursor, text, tc.want)
		}
	}
	if ins := e.Inspect("part x : Car;", 7, 0); ins.Found {
		t.Errorf("Inspect on bare ':' found %+v, want not found", ins)
	}
	if got := nameAt("'My\nPkg'::Car", 4); got != "'My\nPkg'::Car" {
		t.Errorf("nameAt multi-line quoted name = %q, want %q", got, "'My\nPkg'::Car")
	}
}

func TestUnitSystemInNotebook(t *testing.T) {
	e := newEngine(t)
	mustRun(t, e, "private import SI::*;\nprivate import USCustomaryUnits::*;")
	out := mustRun(t, e, "%unit-system si")
	if !strings.Contains(out.text(), "unit system: si") {
		t.Fatalf("%%unit-system si = %q", out.text())
	}
	out = mustRun(t, e, "1 [ft] + 1 [ft]")
	if len(out.results) != 1 || !strings.Contains(out.results[0][mimeText].(string), "SI::m") {
		t.Errorf("bare expression under si = %v, want SI::m", out.results)
	}
	mustRun(t, e, "%unit-system off")
	out = mustRun(t, e, "1 [ft] + 1 [ft]")
	if len(out.results) != 1 || !strings.Contains(out.results[0][mimeText].(string), "[ft]") {
		t.Errorf("bare expression under off = %v, want [ft]", out.results)
	}
}
