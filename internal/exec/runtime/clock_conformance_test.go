package runtime

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// The conformance a time trigger's argument is asked by id is the one its syntax gets from
// the semantic model, for a literal and a feature that conform and ones that do not.
func TestExprEntryConformsToLibraryAsItsSyntaxDoes(t *testing.T) {
	for _, tc := range []struct {
		name, decl, trigger string
		known, holds        bool
	}{
		{"duration after", "", "after 5 [s]", true, true},
		{"bare number after", "", "after 5", true, false},
		{"mass after", "", "after 5 [kg]", true, false},
		{"duration at", "", "at 2 [min]", true, false},
		{"typed feature after", "attribute delay : ISQBase::DurationValue = 3 [s];", "after delay", true, true},
		{"untyped feature after", "attribute delay;", "after delay", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := libStateExecutor(t, "Machine", `package test {
				private import SI::*;
				state Machine {
					`+tc.decl+`
					entry; then start;
					state start;
					state waiting;
					accept `+tc.trigger+` then done;
					state done;
					succession first start then waiting;
				}
			}`)
			model, asked := exec.ctx.model.semantics, 0
			for _, trans := range exec.graph.TransitionList() {
				if trans.TriggerExprID == 0 {
					continue
				}
				asked++
				fqn := semantics.TimeEventType(trans.Awaits.Kind == lower.TriggerAt)
				entry := exec.graph.Exprs.Entry(trans.TriggerExprID)
				got := entry.ConformsToLibrary(model, trans.Scope, fqn)
				if want := model.ExprConformsToLibrary(trans.Scope, entry.Tree, fqn); got != want {
					t.Errorf("ConformsToLibrary = %+v; its syntax gets %+v", got, want)
				}
				if got.Known != tc.known || got.Holds != tc.holds {
					t.Errorf("ConformsToLibrary = %+v; want known %v, holds %v", got, tc.known, tc.holds)
				}
			}
			if asked != 1 {
				t.Fatalf("%d time triggers asked; want 1", asked)
			}
		})
	}
	var none *lower.ExprEntry
	if got := none.ConformsToLibrary(nil, nil, "ISQBase::DurationValue"); got != (semantics.Conformance{}) {
		t.Errorf("no expression: ConformsToLibrary = %+v; want unknown", got)
	}
}
