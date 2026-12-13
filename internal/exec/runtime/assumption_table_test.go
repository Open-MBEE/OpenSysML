package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// The verdicts of one asserted body `assert constraint g { … }` holding an assumption and a
// required condition, each false, true, erroring (a division by zero) or absent, read under a
// requirement (`require constraint { assert … }`) and under a constraint.
//
// A requirement reads its assumptions first, in written order, then what it requires: it stops
// at the first false assumption (holding vacuously), the first error, or the first required
// condition that fails, and one requiring nothing holds without reading its assumptions. A
// constraint reads its conditions in written order: an assumption binds no result and stops
// nothing, and reading stops at the first error or the first required condition that fails.
//
// A body stating steps reads as the one without, and `assert not` is the complement of the
// plain verdict (SysML v2 §8.4.16.3), an error staying an error. A requirement reads the same
// verdict when the required condition stands beside the asserted body rather than in it.
//
// A denied body is read to its end rather than to its first required condition that fails, so
// an error after one is the denial's verdict where the plain form is violated. No clause
// orders the reading, so those rows (denied below) stay as they were before the complement.
func TestAssertedBodyVerdictTable(t *testing.T) {
	const holds, violated, erred = "holds", "violated", "error"
	conditions := map[string]string{
		"A false":  "assume constraint { level > 100 }",
		"A true":   "assume constraint { level > 1 }",
		"A errors": "assume constraint { 10 / z > 1 }",
		"R false":  "level > 10",
		"R true":   "level > 1",
		"R errors": "10 / z > 2",
		"R denied": "assert not constraint { assume constraint { z > 0 } 10 / z > 1 }",
	}
	type denial struct{ requirement, constraint string }
	rows := []struct {
		body                    []string
		requirement, constraint string
		denied                  *denial
	}{
		{[]string{"A false", "R true"}, holds, holds, nil},
		{[]string{"A false", "R false"}, holds, violated, nil},
		{[]string{"A false", "R errors"}, holds, erred, nil},
		{[]string{"A false"}, holds, holds, nil},
		{[]string{"A true", "R true"}, holds, holds, nil},
		{[]string{"A true", "R false"}, violated, violated, nil},
		{[]string{"A true", "R errors"}, erred, erred, nil},
		{[]string{"A true"}, holds, holds, nil},
		{[]string{"A errors", "R true"}, erred, erred, nil},
		{[]string{"A errors", "R false"}, erred, erred, nil},
		{[]string{"A errors", "R errors"}, erred, erred, nil},
		{[]string{"A errors"}, holds, erred, nil},
		{[]string{"R true"}, holds, holds, nil},
		{[]string{"R false"}, violated, violated, nil},
		{[]string{"R errors"}, erred, erred, nil},
		// A required condition written before the assumption.
		{[]string{"R false", "A errors"}, erred, violated, &denial{erred, erred}},
		{[]string{"R errors", "A false"}, holds, erred, nil},
		// Two required conditions: the plain form stops at the first that fails, the denial
		// reads the error after it; a false assumption still excuses a requirement's.
		{[]string{"R false", "R errors"}, violated, violated, &denial{erred, erred}},
		{[]string{"A false", "R false", "R errors"}, holds, violated, &denial{violated, erred}},
		// A denial inside the body is one required condition, read as the complement it is.
		{[]string{"R denied"}, violated, erred, nil},
	}
	complement := map[string]string{holds: violated, violated: holds, erred: erred}

	const attributes = "attribute level : ScalarValues::Integer = 5; attribute z : ScalarValues::Integer = 0;"
	const steps = "attribute x : ScalarValues::Integer = 0; assign x := level;"
	type cell struct{ name, label, want string }
	var cells []cell
	var model strings.Builder
	model.WriteString("package test {\n")
	for i, row := range rows {
		var stated []string
		for at, key := range row.body {
			text := conditions[key]
			if strings.HasPrefix(key, "R") && at < len(row.body)-1 {
				text += ";"
			}
			stated = append(stated, text)
		}
		body := strings.Join(stated, " ")
		for _, stepped := range []bool{false, true} {
			if len(row.body) == 2 && strings.HasPrefix(row.body[0], "A") {
				asserted, form := "assert constraint g { ", "plain, required beside"
				if stepped {
					asserted, form = asserted+steps+" ", form+", steps"
				}
				name := fmt.Sprintf("B%d_%t", i, stepped)
				fmt.Fprintf(&model, "requirement def %s { %s require constraint { %s%s } } require constraint { %s } }\n",
					name, attributes, asserted, conditions[row.body[0]], conditions[row.body[1]])
				cells = append(cells, cell{name, "requirement: " + strings.Join(row.body, ", ") + " (" + form + ")", row.requirement})
			}
			for _, negated := range []bool{false, true} {
				asserted, form := "assert constraint g { ", "plain"
				if negated {
					asserted, form = "assert not constraint g { ", "negated"
				}
				if stepped {
					asserted, form = asserted+steps+" ", form+", steps"
				}
				asserted += body + " }"
				wantRequirement, wantConstraint := row.requirement, row.constraint
				if negated {
					wantRequirement, wantConstraint = complement[wantRequirement], complement[wantConstraint]
					if row.denied != nil {
						wantRequirement, wantConstraint = row.denied.requirement, row.denied.constraint
					}
				}
				label := strings.Join(row.body, ", ") + " (" + form + ")"
				r, c := fmt.Sprintf("R%d_%t_%t", i, stepped, negated), fmt.Sprintf("C%d_%t_%t", i, stepped, negated)
				fmt.Fprintf(&model, "requirement def %s { %s require constraint { %s } }\n", r, attributes, asserted)
				fmt.Fprintf(&model, "constraint def %s { %s %s }\n", c, attributes, asserted)
				cells = append(cells, cell{r, "requirement: " + label, wantRequirement}, cell{c, "constraint: " + label, wantConstraint})
			}
		}
	}
	model.WriteString("}\n")

	ctx, scope := conditionFixture(t, model.String())
	for _, cell := range cells {
		sym := requirementNamed(t, scope, cell.name)
		evaluate := ctx.EvaluateConstraint
		if !strings.HasPrefix(cell.name, "C") {
			evaluate = ctx.EvaluateRequirement
		}
		got, err := evaluate(sym, sym.OwnerScope)
		read := violated
		var violation *ViolationError
		switch {
		case err != nil && !errors.As(err, &violation):
			read = erred
			if !strings.Contains(err.Error(), "division by zero") {
				read = err.Error()
			}
		case got:
			read = holds
		}
		if read != cell.want {
			t.Errorf("%s: %s, want %s", cell.label, read, cell.want)
		}
	}
}

// An asserted body a constraint only assumes is an assumption whether or not it states steps:
// false, it excuses a requirement and fails nothing in a constraint, which still reads it to
// its end, and its `assert not` is the assumption's complement.
func TestAssumedAssertedBodyVerdictTable(t *testing.T) {
	const holds, violated, erred = "holds", "violated", "error"
	rows := []struct {
		requirement bool
		body, want  string
	}{
		{true, "assume constraint { assert constraint g { %s level > 100 } } require constraint { level > 10 }", holds},
		{true, "assume constraint { assert constraint g { %s level > 100 } } require constraint { level > 1 }", holds},
		{true, "assume constraint { assert constraint g { %s level > 1 } } require constraint { level > 10 }", violated},
		{true, "assume constraint { assert not constraint g { %s level > 1 } } require constraint { level > 10 }", holds},
		{true, "assume constraint { assert not constraint g { %s level > 100 } } require constraint { level > 10 }", violated},
		{true, "require constraint { assert constraint o { assume constraint { assert constraint g { %s level > 100 } } level > 10 } }", holds},
		{true, "require constraint { assert not constraint o { assume constraint { assert constraint g { %s level > 100 } } level > 10 } }", violated},
		{true, "require constraint { assert constraint o { assume constraint { assert constraint g { %s level > 100; 10 / z > 1 } } level > 1 } }", holds},
		{false, "assert constraint o { assume constraint { assert constraint g { %s level > 100 } } level > 1 }", holds},
		{false, "assume constraint { assert constraint g { %s level > 100 } } level > 1", holds},
		{false, "assume constraint { assert constraint g { %s level > 100 } } level > 10", violated},
		{false, "assert constraint o { assume constraint { assert constraint g { %s 10 / z > 1 } } level > 1 }", erred},
		{false, "assert constraint o { assume constraint { assert constraint g { %s level > 100; 10 / z > 1 } } level > 1 }", erred},
		{false, "assert constraint o { assume constraint { assert not constraint g { %s level > 1 } } level > 1 }", holds},
	}
	const attributes = "attribute level : ScalarValues::Integer = 5; attribute z : ScalarValues::Integer = 0;"
	const steps = "attribute x : ScalarValues::Integer = 0; assign x := level;"
	type cell struct {
		name, label, want string
		requirement       bool
	}
	var cells []cell
	var model strings.Builder
	model.WriteString("package test {\n")
	for i, row := range rows {
		for _, stepped := range []bool{false, true} {
			for _, named := range []bool{true, false} {
				body, form := row.body, "plain"
				if !named {
					body, form = strings.ReplaceAll(body, "constraint g {", "constraint {"), "unnamed"
				}
				stated := ""
				if stepped {
					stated, form = steps, form+", steps"
				}
				body = fmt.Sprintf(body, stated)
				kind := "constraint"
				if row.requirement {
					kind = "requirement"
				}
				name := fmt.Sprintf("D%d_%t_%t", i, stepped, named)
				fmt.Fprintf(&model, "%s def %s { %s %s }\n", kind, name, attributes, body)
				cells = append(cells, cell{name, kind + ": " + row.body + " (" + form + ")", row.want, row.requirement})
			}
		}
	}
	model.WriteString("}\n")

	ctx, scope := conditionFixture(t, model.String())
	for _, cell := range cells {
		sym := requirementNamed(t, scope, cell.name)
		evaluate := ctx.EvaluateConstraint
		if cell.requirement {
			evaluate = ctx.EvaluateRequirement
		}
		got, err := evaluate(sym, sym.OwnerScope)
		read := violated
		var violation *ViolationError
		switch {
		case err != nil && !errors.As(err, &violation):
			read = erred
			if !strings.Contains(err.Error(), "division by zero") {
				read = err.Error()
			}
		case got:
			read = holds
		}
		if read != cell.want {
			t.Errorf("%s: %s, want %s", cell.label, read, cell.want)
		}
	}
}
