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

// `assert not constraint { … }` is the negation of the plain form on the same body, wherever it
// is read. A requirement reads a body as its assumptions implying what it requires, so there the
// negation holds only when every assumption holds and a required condition fails; a constraint's
// assumption binds no result, so there the negation holds when a required condition fails. Named
// or not, with or without steps, and negated twice; the plain rows pin what is negated.
func TestNegatedAssertedConstraintNegatesThePlainVerdict(t *testing.T) {
	// level 0 fails the assumption and the required condition, 5 the required one only, 50 neither.
	levels := []int{0, 5, 50}
	implied := func(level int) bool { return level != 5 }
	required := func(level int) bool { return level == 50 }
	always := func(int) bool { return true }
	forms := []struct {
		name, open, close string
		assumesOnly       bool
		// satisfied is the verdict read by a requirement, holds the one read by a constraint.
		satisfied, holds func(level int) bool
		negated          bool
	}{
		{name: "Plain", open: "assert constraint %[1]s {", close: "}", satisfied: implied, holds: required},
		{name: "Not", open: "assert not constraint %[1]s {", close: "}", satisfied: implied, holds: required, negated: true},
		{name: "NotNot", open: "assert not constraint %[1]s { assert not constraint %[2]s {", close: "} }", satisfied: implied, holds: required},
		{name: "NotAssumesOnly", open: "assert not constraint %[1]s {", close: "}", assumesOnly: true, satisfied: always, holds: always, negated: true},
		{name: "NotNotAssumesOnly", open: "assert not constraint %[1]s { assert not constraint %[2]s {", close: "} }", assumesOnly: true, satisfied: always, holds: always},
	}
	type testCase struct {
		name string
		want bool
	}
	var cases []testCase
	var model strings.Builder
	model.WriteString("package test {\n")
	declare := func(name string, level int, assertion string, satisfied, holds bool) {
		fmt.Fprintf(&model, "requirement def R_%s { attribute level = %d; require constraint { %s } }\n", name, level, assertion)
		fmt.Fprintf(&model, "constraint def C_%s { attribute level = %d; %s }\n", name, level, assertion)
		cases = append(cases, testCase{"R_" + name, satisfied}, testCase{"C_" + name, holds})
	}
	for _, form := range forms {
		for _, outer := range []string{"", "o"} {
			for _, inner := range []string{"", "i"} {
				if inner != "" && !strings.Contains(form.open, "%[2]s") {
					continue
				}
				for _, steps := range []bool{false, true} {
					for _, level := range levels {
						read, prelude := "level", ""
						if steps {
							read, prelude = "x", "attribute x = 0; assign x := level; "
						}
						body := prelude + "assume constraint { " + read + " > 1 }"
						if !form.assumesOnly {
							body += " " + read + " > 10"
						}
						declare(fmt.Sprintf("%s_%s_%s_%t_%d", form.name, outer, inner, steps, level), level,
							fmt.Sprintf(form.open+" %[3]s "+form.close, outer, inner, body),
							form.satisfied(level) != form.negated, form.holds(level) != form.negated)
					}
				}
			}
		}
	}
	// A false assumption beside two required conditions of which one fails, and around an inner
	// negation that fails: a requirement holds vacuously and a constraint is violated.
	for _, outer := range []string{"", "o"} {
		for row, body := range map[string]string{
			"TwoRequired": "assume constraint { level > 100 } assert constraint { level > 10 } assert constraint { level < 40 }",
			"InnerNot":    "assume constraint { level > 100 } assert not constraint { level > 10 }",
		} {
			for negation, negated := range map[string]bool{"": false, "not": true} {
				declare(fmt.Sprintf("%s_%s_%s", row, outer, negation), 50,
					fmt.Sprintf("assert %s constraint %s { %s }", negation, outer, body), !negated, negated)
			}
		}
	}
	model.WriteString(`constraint def Label { attribute level = 50; assert not constraint { assume constraint { level > 100 } level > 10 } }
		constraint def LabelAssumesOnly { attribute level = 50; assert not constraint c { assume constraint { level > 100 } } }
		constraint def LabelOne { attribute level = 50; assert not constraint c { level > 10 } }
	}`)
	ctx, scope := conditionFixture(t, model.String())
	for _, tc := range cases {
		sym := requirementNamed(t, scope, tc.name)
		evaluate := ctx.EvaluateConstraint
		if strings.HasPrefix(tc.name, "R_") {
			evaluate = ctx.EvaluateRequirement
		}
		got, err := evaluate(sym, sym.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", tc.name, err)
		} else if got != tc.want {
			t.Errorf("%s: holds=%v, want %v", tc.name, got, tc.want)
		}
	}
	for name, want := range map[string]string{
		"Label":            "required not { level > 100; level > 10 }",
		"LabelAssumesOnly": "required not { level > 100 }",
		"LabelOne":         "required not (level > 10)",
	} {
		sym := requirementNamed(t, scope, name)
		if got := labelsOf(ctx.ConditionsOf(sym, sym.OwnerScope)); got != want {
			t.Errorf("%s: conditions are [%s], want [%s]", name, got, want)
		}
	}
}

// A negated body whose steps leave no condition has no result to negate, named or not: it
// reports that, as the plain form does, rather than a violation.
func TestNegatedStepsBodyWithoutAConditionHasNoResult(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def Plain { attribute level = 5; assert constraint { attribute x = 0; assign x := level; } }
			constraint def Unnamed { attribute level = 5; assert not constraint { attribute x = 0; assign x := level; } }
			constraint def Named { attribute level = 5; assert not constraint c { attribute x = 0; assign x := level; } }
		}
	`)
	for _, name := range []string{"Plain", "Unnamed", "Named"} {
		sym := requirementNamed(t, scope, name)
		if _, err := ctx.EvaluateConstraint(sym, sym.OwnerScope); !errors.Is(err, ErrNoValue) {
			t.Errorf("%s: err=%v, want ErrNoValue", name, err)
		}
	}
}

// A plain body with steps nested in another body with steps is judged whole, as it is at the top
// of a check: under a requirement its false assumption excuses it, under a constraint it binds no
// result, and either way a required condition that fails still fails it.
func TestNestedStepsBodyKeepsItsAssumptionsRole(t *testing.T) {
	const outer = "attribute y = 0; assign y := level; "
	inner := func(name, assumed, required string) string {
		return "assert constraint " + name + " { attribute x = 0; assign x := y; assume constraint { x > " + assumed + " } x > " + required + " }"
	}
	var model strings.Builder
	model.WriteString("package test {\n")
	want := map[string]bool{}
	for _, name := range []string{"", "g"} {
		for row, tc := range map[string]struct {
			assumed, required string
			satisfied, holds  bool
		}{
			"AssumptionFalse": {"100", "1", true, true},
			"BothFalse":       {"100", "100", true, false},
			"RequiredFalse":   {"10", "100", false, false},
			"NeitherFalse":    {"10", "1", true, true},
		} {
			body := outer + inner(name, tc.assumed, tc.required)
			fmt.Fprintf(&model, "requirement def R_%s_%s { attribute level = 50; require constraint { %s } }\n", row, name, body)
			fmt.Fprintf(&model, "constraint def C_%s_%s { attribute level = 50; assert constraint { %s } }\n", row, name, body)
			want["R_"+row+"_"+name], want["C_"+row+"_"+name] = tc.satisfied, tc.holds
		}
	}
	model.WriteString("}")
	ctx, scope := conditionFixture(t, model.String())
	for name, holds := range want {
		sym := requirementNamed(t, scope, name)
		evaluate := ctx.EvaluateConstraint
		if strings.HasPrefix(name, "R_") {
			evaluate = ctx.EvaluateRequirement
		}
		got, err := evaluate(sym, sym.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", name, err)
		} else if got != holds {
			t.Errorf("%s: holds=%v, want %v", name, got, holds)
		}
	}
}

// A body with steps that is only assumed, nested in another body with steps, is one assumption:
// its result failing excuses the requirement rather than leaving what it requires to fail.
func TestNestedAssumedStepsBodyExcusesTheRequirement(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Excused { attribute level = 50;
				require constraint { attribute y = 0; assign y := level;
					assume constraint { attribute x = 0; assign x := y; x > 100 } y > 100 } }
			requirement def Failed { attribute level = 50;
				require constraint { attribute y = 0; assign y := level;
					assume constraint { attribute x = 0; assign x := y; x > 10 } y > 100 } }
		}
	`)
	for name, want := range map[string]bool{"Excused": true, "Failed": false} {
		sym := requirementNamed(t, scope, name)
		got, err := ctx.EvaluateRequirement(sym, sym.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", name, err)
		} else if got != want {
			t.Errorf("%s: holds=%v, want %v", name, got, want)
		}
	}
}

// Under a requirement a body that only assumes holds vacuously without its assumptions being
// read, so its negation is violated whether or not they can be: an assumption reading a feature
// with no value does not abort the check.
func TestNegatedAssumesOnlyBodyDoesNotReadItsAssumptions(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Plain { attribute level : ScalarValues::Integer;
				require constraint { assert constraint { assume constraint { level > 100 } } } }
			requirement def Unnamed { attribute level : ScalarValues::Integer;
				require constraint { assert not constraint { assume constraint { level > 100 } } } }
			requirement def Named { attribute level : ScalarValues::Integer;
				require constraint { assert not constraint c { assume constraint { level > 100 } } } }
		}
	`)
	for name, want := range map[string]bool{"Plain": true, "Unnamed": false, "Named": false} {
		sym := requirementNamed(t, scope, name)
		got, err := ctx.EvaluateRequirement(sym, sym.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", name, err)
		} else if got != want {
			t.Errorf("%s: holds=%v, want %v", name, got, want)
		}
	}
}

// An assumed body with steps stops at the first condition that fails, nested in another body
// with steps as at the top of a check: a later condition that cannot be evaluated is not
// reached, so the failed assumption still excuses the requirement.
func TestAssumedStepsBodyStopsAtItsFirstFailure(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Top { attribute level = 50; attribute d = 0;
				assume constraint { attribute x = 0; assign x := level; x > 100; 10 / d > 1 }
				require constraint { level > 100 } }
			requirement def Nested { attribute level = 50; attribute d = 0;
				require constraint { attribute y = 0; assign y := level;
					assume constraint { attribute x = 0; assign x := y; x > 100; 10 / d > 1 } y > 100 } }
		}
	`)
	for _, name := range []string{"Top", "Nested"} {
		sym := requirementNamed(t, scope, name)
		got, err := ctx.EvaluateRequirement(sym, sym.OwnerScope)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if !got {
			t.Errorf("%s: holds=false, want the failed assumption to excuse it", name)
		}
	}
}

// A body that only assumes holds vacuously under a requirement without its assumptions being
// read, with steps as without, so its negation is its complement: an assumption that cannot
// be evaluated aborts neither.
func TestAssumesOnlyStepsBodyDoesNotReadItsAssumptions(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			requirement def Pos { attribute z : ScalarValues::Integer = 0; attribute level : ScalarValues::Integer = 5;
				require constraint { assert constraint g { attribute x : ScalarValues::Integer = 0; assign x := level;
					assume constraint { 10 / z > 1 } } } }
			requirement def Not { attribute z : ScalarValues::Integer = 0; attribute level : ScalarValues::Integer = 5;
				require constraint { assert not constraint g { attribute x : ScalarValues::Integer = 0; assign x := level;
					assume constraint { 10 / z > 1 } } } }
			requirement def PosNoSteps { attribute z : ScalarValues::Integer = 0;
				require constraint { assert constraint g { assume constraint { 10 / z > 1 } } } }
		}
	`)
	for name, want := range map[string]bool{"Pos": true, "Not": false, "PosNoSteps": true} {
		sym := requirementNamed(t, scope, name)
		got, err := ctx.EvaluateRequirement(sym, sym.OwnerScope)
		var violation *ViolationError
		if err != nil && !errors.As(err, &violation) {
			t.Errorf("%s: %v", name, err)
		} else if got != want {
			t.Errorf("%s: holds=%v, want %v", name, got, want)
		}
	}
}

// A constraint's assumption binds no result and stops nothing, so an assumed body with steps
// nested in another is read to its end there as at the top of a check: a division by zero
// after its first failed condition fails the check.
func TestAssumedStepsBodyIsReadToItsEndUnderAConstraint(t *testing.T) {
	ctx, scope := conditionFixture(t, `
		package test {
			constraint def Nested { attribute level = 50; attribute d = 0;
				attribute y = 0; assign y := level;
				assume constraint { attribute x = 0; assign x := y; x > 100; 10 / d > 1 } y > 10 }
			constraint def Top { attribute level = 50; attribute d = 0;
				assume constraint { attribute x = 0; assign x := level; x > 100; 10 / d > 1 } level > 10 }
		}
	`)
	for _, name := range []string{"Nested", "Top"} {
		sym := requirementNamed(t, scope, name)
		if _, err := ctx.EvaluateConstraint(sym, sym.OwnerScope); err == nil || !strings.Contains(err.Error(), "division by zero") {
			t.Errorf("%s: err=%v, want the division by zero", name, err)
		}
	}
}
