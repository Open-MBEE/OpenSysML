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
// plain verdict, an error staying an error. A requirement reads the same verdict when the
// required condition stands beside the asserted body rather than in it.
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
	rows := []struct {
		body                    []string
		requirement, constraint string
	}{
		{[]string{"A false", "R true"}, holds, holds},
		{[]string{"A false", "R false"}, holds, violated},
		{[]string{"A false", "R errors"}, holds, erred},
		{[]string{"A false"}, holds, holds},
		{[]string{"A true", "R true"}, holds, holds},
		{[]string{"A true", "R false"}, violated, violated},
		{[]string{"A true", "R errors"}, erred, erred},
		{[]string{"A true"}, holds, holds},
		{[]string{"A errors", "R true"}, erred, erred},
		{[]string{"A errors", "R false"}, erred, erred},
		{[]string{"A errors", "R errors"}, erred, erred},
		{[]string{"A errors"}, holds, erred},
		{[]string{"R true"}, holds, holds},
		{[]string{"R false"}, violated, violated},
		{[]string{"R errors"}, erred, erred},
		// A required condition written before the assumption.
		{[]string{"R false", "A errors"}, erred, violated},
		{[]string{"R errors", "A false"}, holds, erred},
		// Two required conditions: reading stops at the first that fails, so the error after
		// it is not reached, and a denied body inside reads its own assumption the same way.
		{[]string{"R false", "R errors"}, violated, violated},
		{[]string{"A false", "R false", "R errors"}, holds, violated},
		{[]string{"R denied"}, violated, erred},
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
				want := func(plain string) string {
					if negated {
						return complement[plain]
					}
					return plain
				}
				label := strings.Join(row.body, ", ") + " (" + form + ")"
				r, c := fmt.Sprintf("R%d_%t_%t", i, stepped, negated), fmt.Sprintf("C%d_%t_%t", i, stepped, negated)
				fmt.Fprintf(&model, "requirement def %s { %s require constraint { %s } }\n", r, attributes, asserted)
				fmt.Fprintf(&model, "constraint def %s { %s %s }\n", c, attributes, asserted)
				cells = append(cells, cell{r, "requirement: " + label, want(row.requirement)}, cell{c, "constraint: " + label, want(row.constraint)})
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
