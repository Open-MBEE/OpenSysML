package runtime

import (
	"bytes"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The model reads a `for` sequence in the loop's scope and the run reads it where the loop is
// declared (KerML §8.2.3.5.4), so the form is the same whichever of them reads it first.
func TestClosedFormIsTheSameWhicheverScopeReadsAForSequenceFirst(t *testing.T) {
	const conformanceDir, caseName = "testdata/conformance", "for_sequence_body_reads_package_collection"
	form := func(runFirst bool) []byte {
		model, root := closedCase(t, conformanceDir, caseName)
		if runFirst {
			action := namedOrFoundSymbol(t, model.resolver.Index(), "test::a", root, ast.DefAction, ast.UsageAction)
			outcome, err := NewContext(model, DefaultMaxSteps).ActionOutcomePerformedBy(action, nil, nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := outcome.String(); got != "total = 18" {
				t.Fatalf("the run gave %q, want total = 18", got)
			}
		}
		return encodeClosedModel(t, NewContext(model, DefaultMaxSteps), root).form
	}
	loopScopeFirst, declaringScopeFirst := form(false), form(true)
	if !bytes.Equal(loopScopeFirst, declaringScopeFirst) {
		t.Errorf("the form is %d bytes written before a run and %d bytes written after one", len(loopScopeFirst), len(declaringScopeFirst))
	}
	model, root := closedCase(t, conformanceDir, caseName)
	_, elements, err := NewContext(model, DefaultMaxSteps).closedModel([]*symbols.Scope{root})
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	for _, element := range elements {
		if element.Name == "y" && len(model.semantics.FeatureTypes(element)) != 0 {
			t.Errorf("%s is typed by the collection outside the loop, which its sequence does not name", symbols.FQNOf(element))
		}
	}
}
