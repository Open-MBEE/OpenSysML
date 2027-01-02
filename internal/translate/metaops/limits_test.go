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

// A type reached along every path of a stack of inheritance diamonds is revisited once per path,
// reading nothing new: the evaluation stops at its call budget instead of walking all of them.
func TestInheritedMembershipsOfStackedDiamondsStopAtTheCallBudget(t *testing.T) {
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
	_, _, err := Invoke(model, bottom, "inheritedMemberships", args("excludeImplied", false))
	if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "operation calls") {
		t.Fatalf("got %v, want the call budget refused as unsupported", err)
	}
}
