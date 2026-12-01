package runtime

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// AssertedConstraints are the constraints the action asserts of its own performance,
// inherited ones first: each must hold at every state the performance reaches. One a
// succession orders is a step of the flow instead, evaluated when a token reaches it.
func (e *ActionExecutor) AssertedConstraints() []Asserted {
	if e.assertedKnown {
		return e.asserted
	}
	e.assertedKnown = true
	owners := []*symbols.Symbol{e.action}
	if e.performed != nil && e.performed != e.action {
		owners = append(owners, e.performed)
	}
	seen := make(map[*symbols.Symbol]bool)
	for _, owner := range owners {
		for _, a := range e.ctx.AssertionsOf(owner, nil) {
			if a.Kind == AssertionConstraint && !seen[a.Symbol] && !slices.Contains(e.graph.Nodes, ast.Node(a.usage)) {
				seen[a.Symbol] = true
				e.asserted = append(e.asserted, a)
			}
		}
	}
	return e.asserted
}

// assertedViolation is the violation of the first asserted constraint false at the
// state the performance is in; one that cannot be evaluated there is not one.
func (e *ActionExecutor) assertedViolation() error {
	for _, a := range e.AssertedConstraints() {
		_, err := e.Holds(a.Symbol, a.Scope)
		var violation *ViolationError
		if errors.As(err, &violation) {
			return err
		}
	}
	return nil
}

// AssertedNames names each asserted constraint as written, numbering those alike.
func AssertedNames(asserted []Asserted) []string {
	names := make([]string, len(asserted))
	seen := make(map[string]int)
	for i, a := range asserted {
		names[i] = a.Text
		if seen[a.Text]++; seen[a.Text] > 1 {
			names[i] = fmt.Sprintf("%s #%d", a.Text, seen[a.Text])
		}
	}
	return names
}

// assertedProperties are the constraints the invocation's actions assert of their
// own performances, as properties of a check; one that cannot be evaluated holds.
func assertedProperties(inv *Invocation) []CheckProperty {
	var props []CheckProperty
	for _, exec := range inv.Actions {
		asserted := exec.AssertedConstraints()
		for i, name := range AssertedNames(asserted) {
			a := asserted[i]
			props = append(props, CheckProperty{Name: name, Holds: func(*Context, *Invocation) (bool, error) {
				holds, err := exec.Holds(a.Symbol, a.Scope)
				var violation *ViolationError
				if err != nil && !errors.As(err, &violation) {
					return true, nil
				}
				return holds, nil
			}})
		}
	}
	return props
}

// propertyNames lists the names of props, in order.
func propertyNames(props []CheckProperty) []string {
	names := make([]string, len(props))
	for i, p := range props {
		names[i] = p.Name
	}
	return names
}
