package metaops

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeModel answers property reads from a table and resolves no global name.
type fakeModel map[propertyKey][]Value

func (m fakeModel) Property(element Element, name string) ([]Value, error) {
	return m[propertyKey{element.ID, name}], nil
}

func (fakeModel) ResolveGlobal(string) (Element, bool, error) { return Element{}, false, nil }

func (m fakeModel) set(element Element, name string, elements ...Element) {
	m[propertyKey{element.ID, name}] = valuesOf(elements)
}

// A type reached along every path of a stack of inheritance diamonds is evaluated once, so the
// evaluation answers in a number of calls that grows with the types and not with the paths.
func TestInheritedMembershipsOfStackedDiamondsEvaluateEachTypeOnce(t *testing.T) {
	model := fakeModel{}
	classifier := func(id string) Element { return Element{ID: id, Metaclass: "Classifier"} }
	specialize := func(specific Element, generals ...Element) {
		var specializations []Element
		for i, general := range generals {
			specialization := Element{ID: fmt.Sprintf("%s>%d", specific.ID, i), Metaclass: "Subclassification"}
			model.set(specialization, "general", general)
			specializations = append(specializations, specialization)
		}
		model.set(specific, "ownedSpecialization", specializations...)
	}
	const levels = 40
	bottom := classifier("level0")
	below := bottom
	for level := 1; level <= levels; level++ {
		left, right := classifier(fmt.Sprintf("left%d", level)), classifier(fmt.Sprintf("right%d", level))
		join := classifier(fmt.Sprintf("level%d", level))
		specialize(below, left, right)
		specialize(left, join)
		specialize(right, join)
		below = join
	}
	c := &call{model: model, properties: map[propertyKey][]Value{}, answers: map[string]answer{}}
	c.invoke(bottom, "inheritedMemberships", args("excludeImplied", false))
	if c.err != nil || c.calls > 100*levels {
		t.Fatalf("got error %v after %d calls, want an answer within %d", c.err, c.calls, 100*levels)
	}
}

// The call budget stays the backstop for an evaluation nothing else bounds.
func TestAnEvaluationPastItsCallBudgetIsUnsupported(t *testing.T) {
	c := &call{model: fakeModel{}, properties: map[propertyKey][]Value{}, answers: map[string]answer{}, calls: maxCalls}
	c.invoke(Element{ID: "t", Metaclass: "Classifier"}, "supertypes", args("excludeImplied", false))
	if !errors.Is(c.err, ErrUnsupported) || !strings.Contains(c.err.Error(), "operation calls") {
		t.Fatalf("got %v, want the call budget refused as unsupported", c.err)
	}
}
