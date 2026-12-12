package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// labelsOf renders the conditions collected, with their role, so one comparison
// covers order, negation, grouping and whether each is required.
func labelsOf(conds []Condition) string {
	parts := make([]string, 0, len(conds))
	for _, cond := range conds {
		role := "assumed"
		if cond.Required {
			role = "required"
		}
		parts = append(parts, role+" "+cond.Label())
	}
	return strings.Join(parts, "; ")
}

// ConditionsOf hands out the conditions the evaluator checks, in the evaluator's
// order: inherited first, each with the role its declaration gave it.
func TestConditionsOfInheritedOrderAndRoles(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Base {
				attribute a;
				attribute b;
				assume constraint { a > 0 }
				require constraint { a <= b }
			}
			requirement touchdown : Base {
				attribute :>> a = 1;
				attribute :>> b = 2;
				require constraint { b < 10 }
			}
		}
	`)
	sym := requirementNamed(t, scope, "touchdown")
	got := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope))
	want := "assumed a > 0; required a <= b; required b < 10"
	if got != want {
		t.Errorf("conditions are [%s], want [%s]", got, want)
	}
}

// A negated element's conditions keep the roles they were declared with: the
// negation is the element's assertion, not a property of each condition.
func TestConditionsOfNegatedElementKeepsRoles(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def SafeWindow {
				attribute level;
				assert not constraint { level > 10 }
			}
			part rig {
				attribute level = 4;
				assert constraint safe : SafeWindow { attribute :>> level = 4; }
			}
		}
	`)
	sym := requirementNamed(t, scope, "SafeWindow")
	if got, want := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)), "required not (level > 10)"; got != want {
		t.Errorf("conditions are [%s], want [%s]", got, want)
	}
}

// A negated body states one condition denying the conjunction of its conditions —
// De Morgan — rather than denying each of them.
func TestConditionsOfNegatedBodyIsOneGroup(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def Window {
				attribute level;
				assert not constraint {
					level > 10
					level < 20
				}
			}
		}
	`)
	sym := requirementNamed(t, scope, "Window")
	conds := ctx.ConditionsOf(sym, sym.OwnerScope)
	if len(conds) != 1 {
		t.Fatalf("conditions are [%s], want one group", labelsOf(conds))
	}
	if len(conds[0].Group) != 2 || !conds[0].Negated {
		t.Fatalf("condition is %s, want a negated group of two", conds[0].Label())
	}
	if got, want := labelsOf(conds), "required not { level > 10; level < 20 }"; got != want {
		t.Errorf("conditions are [%s], want [%s]", got, want)
	}
}

// A negated body of one condition is that condition negated, since a conjunction
// of one is that one.
func TestConditionsOfNegatedSingletonBodyIsOneCondition(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def Window {
				attribute level;
				assert not constraint { level > 10 }
			}
		}
	`)
	sym := requirementNamed(t, scope, "Window")
	conds := ctx.ConditionsOf(sym, sym.OwnerScope)
	if len(conds) != 1 || conds[0].Group != nil || !conds[0].Negated {
		t.Fatalf("conditions are [%s], want one negated condition", labelsOf(conds))
	}
}

// A nested body holding documentation alone states no condition, negated or not.
func TestConditionsOfDocumentationOnlyBodyStatesNothing(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Window {
				attribute level;
				require constraint {
					assert not constraint { doc /* no condition */ }
					assert constraint { comment /* no condition */ }
					level > 10
				}
			}
		}
	`)
	sym := requirementNamed(t, scope, "Window")
	if got, want := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)), "required level > 10"; got != want {
		t.Errorf("conditions are [%s], want [%s]", got, want)
	}
}

// Each condition knows the scope its names resolve in and the element declaring
// it, which is what a caller reporting about a condition needs.
func TestConditionsOfCarryScopeAndOwner(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Base {
				attribute a;
				require constraint { a > 0 }
			}
			requirement touchdown : Base { attribute :>> a = 1; }
		}
	`)
	sym := requirementNamed(t, scope, "touchdown")
	conds := ctx.ConditionsOf(sym, sym.OwnerScope)
	if len(conds) != 1 {
		t.Fatalf("conditions are [%s], want one", labelsOf(conds))
	}
	if conds[0].Scope == nil {
		t.Fatal("the condition resolves its names in no scope")
	}
	owner := conds[0].Owner()
	if owner == nil || owner.Name != "Base" {
		t.Fatalf("the condition is declared by %v, want Base", owner)
	}
}

// A bodiless constraint referencing another (constraint kept ::> c) checks the
// referenced conditions, once even when a diamond reaches the same constraint twice.
func TestConditionsOfReferencedConstraint(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def Pos {
				attribute y : Integer = 3;
				y > 0
			}
			constraint c : Pos;
			constraint kept ::> c;
			requirement def R { require constraint d ::> c; }
			constraint diamond :> kept ::> c;
		}
	`)
	for _, name := range []string{"c", "kept", "diamond"} {
		sym := requirementNamed(t, scope, name)
		if got, want := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)), "required y > 0"; got != want {
			t.Errorf("%s: conditions are [%s], want [%s]", name, got, want)
		}
		holds, err := ctx.EvaluateConstraint(sym, sym.OwnerScope)
		if err != nil || !holds {
			t.Errorf("%s: holds=%v, err=%v; want the inherited condition to hold", name, holds, err)
		}
	}
	req := requirementNamed(t, scope, "R")
	if got, want := labelsOf(ctx.ConditionsOf(req, req.OwnerScope)), "required y > 0"; got != want {
		t.Errorf("R: conditions are [%s], want [%s]", got, want)
	}
}

// A symbol stating no condition, and no symbol at all, collect nothing.
func TestConditionsOfWithoutConditions(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Documented { doc /* prose only */ }
		}
	`)
	sym := requirementNamed(t, scope, "Documented")
	if conds := ctx.ConditionsOf(sym, nil); len(conds) != 0 {
		t.Errorf("conditions are [%s], want none", labelsOf(conds))
	}
	if conds := ctx.ConditionsOf(nil, scope); conds != nil {
		t.Errorf("a nil symbol states [%s], want nothing", labelsOf(conds))
	}
	var missing *symbols.Symbol
	if conds := ctx.ConditionsOf(missing, nil); conds != nil {
		t.Errorf("a nil symbol states [%s], want nothing", labelsOf(conds))
	}
}

// A constraint asserted by name states its body as a condition of the constraint asserting it.
func TestConditionsOfNamedAssertedConstraint(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Window {
				attribute level;
				require constraint {
					assert constraint high { level > 10 }
					assert not constraint low { level < 2 }
					assert not constraint silent { doc /* no condition */ }
				}
			}
		}
	`)
	sym := requirementNamed(t, scope, "Window")
	if got, want := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)), "required level > 10; required not (level < 2)"; got != want {
		t.Errorf("conditions are [%s], want [%s]", got, want)
	}
}

// A named asserted constraint keeps the roles of its body: what the body assumes is assumed.
func TestConditionsOfNamedAssertedConstraintKeepsRoles(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Unnamed {
				attribute level;
				require constraint {
					assert constraint { assume constraint { level > 100 } level > 10 }
				}
			}
			requirement def Named {
				attribute level;
				require constraint {
					assert constraint c { assume constraint { level > 100 } level > 10 }
				}
			}
		}
	`)
	const want = "assumed level > 100; required level > 10"
	for _, name := range []string{"Unnamed", "Named"} {
		sym := requirementNamed(t, scope, name)
		if got := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)); got != want {
			t.Errorf("%s: conditions are [%s], want [%s]", name, got, want)
		}
	}
}

// A subtype that redefines or shadows an inherited asserted constraint states the
// replacement only, as it does for a `require constraint` it redefines.
func TestConditionsOfRedefinedAssertedConstraint(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def RA { attribute level; require constraint c { level > 100 } }
			requirement def RB :> RA { require constraint c2 :>> RA::c { level > 10 } }
			constraint def A { attribute level; assert constraint c { level > 100 } }
			constraint def B :> A { assert constraint c2 :>> A::c { level > 10 } }
			constraint def S :> A { assert constraint c { level > 10 } }
		}
	`)
	required := requirementNamed(t, scope, "RB")
	redefined := requirementNamed(t, scope, "B")
	want := labelsOf(ctx.ConditionsOf(required, required.OwnerScope))
	if got := labelsOf(ctx.ConditionsOf(redefined, redefined.OwnerScope)); got != want {
		t.Errorf("redefined assertion states [%s], want [%s] as the redefined requirement does", got, want)
	}
	shadowed := requirementNamed(t, scope, "S")
	if got, want := labelsOf(ctx.ConditionsOf(shadowed, shadowed.OwnerScope)), "required level > 10"; got != want {
		t.Errorf("shadowed assertion states [%s], want [%s]", got, want)
	}
}

// `assert not constraint { … }` is the negation of the plain form on the same body. The plain
// form reads the body as its assumptions implying what it requires, so the negation holds only
// when every assumption holds and a required condition fails; a false assumption, or a body
// that only assumes, leaves it violated. Named or not, with or without steps, and negated twice.
func TestNegatedAssertedConstraintNegatesThePlainVerdict(t *testing.T) {
	// level 0 fails the assumption and the required condition, 5 the required one only, 50 neither.
	levels := []int{0, 5, 50}
	plain := func(level int) bool { return level != 5 }
	forms := []struct {
		name, open, close string
		assumesOnly       bool
		satisfied         func(level int) bool
	}{
		{name: "Plain", open: "assert constraint %[1]s {", close: "}", satisfied: plain},
		{name: "Not", open: "assert not constraint %[1]s {", close: "}", satisfied: func(level int) bool { return !plain(level) }},
		{name: "NotNot", open: "assert not constraint %[1]s { assert not constraint %[2]s {", close: "} }", satisfied: plain},
		{name: "NotAssumesOnly", open: "assert not constraint %[1]s {", close: "}", assumesOnly: true, satisfied: func(int) bool { return false }},
		{name: "NotNotAssumesOnly", open: "assert not constraint %[1]s { assert not constraint %[2]s {", close: "} }", assumesOnly: true, satisfied: func(int) bool { return true }},
	}
	type testCase struct {
		name      string
		satisfied bool
	}
	var cases []testCase
	var model strings.Builder
	model.WriteString("package test {\n")
	for _, form := range forms {
		for _, outer := range []string{"", "o"} {
			for _, inner := range []string{"", "i"} {
				if inner != "" && !strings.Contains(form.open, "%[2]s") {
					continue
				}
				for _, steps := range []bool{false, true} {
					for _, level := range levels {
						name := fmt.Sprintf("%s_%s_%s_%t_%d", form.name, outer, inner, steps, level)
						read, prelude := "level", ""
						if steps {
							read, prelude = "x", "attribute x = 0; assign x := level; "
						}
						body := prelude + "assume constraint { " + read + " > 1 }"
						if !form.assumesOnly {
							body += " " + read + " > 10"
						}
						fmt.Fprintf(&model, "requirement def %[3]s { attribute level = %[4]d; require constraint { "+form.open+" %[5]s "+form.close+" } }\n",
							outer, inner, name, level, body)
						// A requirement stating only assumptions is vacuous, so the plain form is not read through one.
						cases = append(cases, testCase{name, form.satisfied(level)})
					}
				}
			}
		}
	}
	// A false assumption beside two required conditions of which one fails, and around an inner
	// negation that fails: the plain form holds vacuously, so its negation is violated.
	for _, outer := range []string{"", "o"} {
		for row, body := range map[string]string{
			"TwoRequired": "assume constraint { level > 100 } assert constraint { level > 10 } assert constraint { level < 40 }",
			"InnerNot":    "assume constraint { level > 100 } assert not constraint { level > 10 }",
		} {
			for negation, satisfied := range map[string]bool{"": true, "not": false} {
				name := fmt.Sprintf("%s_%s_%s", row, outer, negation)
				fmt.Fprintf(&model, "requirement def %s { attribute level = 50; require constraint { assert %s constraint %s { %s } } }\n",
					name, negation, outer, body)
				cases = append(cases, testCase{name, satisfied})
			}
		}
	}
	model.WriteString(`constraint def Label { attribute level = 50; assert not constraint { assume constraint { level > 100 } level > 10 } }
		constraint def LabelAssumesOnly { attribute level = 50; assert not constraint c { assume constraint { level > 100 } } }
	}`)
	ctx, scope := conditionFixture(t, model.String())
	for _, tc := range cases {
		req := requirementNamed(t, scope, tc.name)
		satisfied, err := ctx.EvaluateRequirement(req, req.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", tc.name, err)
		} else if satisfied != tc.satisfied {
			t.Errorf("%s: satisfied=%v, want %v", tc.name, satisfied, tc.satisfied)
		}
	}
	for name, want := range map[string]string{
		"Label":            "required { level > 100; not (level > 10) }",
		"LabelAssumesOnly": "required not a body that requires nothing",
	} {
		sym := requirementNamed(t, scope, name)
		if got := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)); got != want {
			t.Errorf("%s: conditions are [%s], want [%s]", name, got, want)
		}
	}
}
