package resolve_test

import (
	"slices"
	"testing"
)

// wantDiagnostics resolves src and compares the messages it reports.
func wantDiagnostics(t *testing.T, src string, want ...string) {
	t.Helper()
	r, _, _ := resolvedDoc(t, src)
	var got []string
	for _, d := range r.Diagnostics {
		got = append(got, d.Message)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

// forSequenceModel writes loop in an action definition of P beside a part `items` whose type has a feature q.
func forSequenceModel(loop string) string {
	return "package P {\n\tpart def Thing { attribute q[*]; }\n\taction def A {\n\t\tpart items : Thing;\n\t\t" + loop + "\n\t}\n}"
}

// A `for` loop owns its variable beside its sequence (SysML v2 §8.2.2.17.7 ForLoopNode), so the sequence
// names the variable before an outer feature of that name (KerML §8.2.3.5.4): the variable has no q.
func TestForSequenceNamesTheLoopVariableWithABlockBody(t *testing.T) {
	wantDiagnostics(t, forSequenceModel(`for items in items.q { }`), "no scope for member lookup in items")
}

func TestForSequenceNamesTheLoopVariableOnANamedActionWithABlockBody(t *testing.T) {
	wantDiagnostics(t, forSequenceModel(`action each for items in items.q { }`), "no scope for member lookup in items")
}

func TestForSequenceNamesTheLoopVariableWithABodyWrittenAsAnAction(t *testing.T) {
	wantDiagnostics(t, forSequenceModel(`action each for items in items.q action fb { }`), "no scope for member lookup in items")
}

// A variable named apart from the outer feature leaves the sequence reading that feature, and the
// sequence names nothing a `{ … }` body declares.
func TestForSequenceStillNamesOuterFeaturesAndNothingOfABlockBody(t *testing.T) {
	wantDiagnostics(t, forSequenceModel(`for v in items.q { }`))
	wantUnresolved(t, forSequenceModel(`for v in inner { attribute inner; }`), "inner")
	wantUnresolved(t, forSequenceModel(`for w in w { }`))
}

// A `{ … }` body's imports are the body's and not the loop's, so the sequence does not read them:
// `items` stays the part outside the loop, which has q, and not the imported one, which has none.
func TestForSequenceNamesNothingABlockBodyImports(t *testing.T) {
	wantDiagnostics(t, "package Q { part def Other; part items : Other; }\n"+forSequenceModel(`for v in items.q { private import Q::*; }`))
}

// A body expression written in the sequence names the variable as the sequence does, with its own
// parameters and locals beside it.
func TestForSequenceBodyExpressionNamesTheLoopVariable(t *testing.T) {
	for _, body := range []string{`{ }`, `action fb { }`} {
		wantDiagnostics(t, forSequenceModel(`for items in (1, 2).{ in y; attribute k = y; items.q } `+body),
			"no scope for member lookup in items")
		wantDiagnostics(t, forSequenceModel(`for v in items.q.{ in y; attribute k = y; items.q.{ in z; k } } `+body))
	}
}
