package lower

import (
	"bytes"
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// memberShapes answers an element's own declarations as its shape, the first with the value given.
type memberShapes struct {
	value func(*symbols.Symbol) ShapeFeature
}

func (s memberShapes) ShapeOf(element *symbols.Symbol) []ShapeFeature {
	if element == nil || element.Scope == nil {
		return nil
	}
	var out []ShapeFeature
	for _, member := range element.Scope.Declarations() {
		f := ShapeFeature{Name: member.Name, Symbol: member, Owner: element}
		if s.value != nil {
			f = s.value(member)
		}
		out = append(out, f)
	}
	return out
}

func modelFormOf(t *testing.T, behaviors []ModelBehavior, shapes Shapes) (*bir.Model, []byte) {
	t.Helper()
	model, err := CloseModel(nil, behaviors, shapes)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return model, form
}

// A model states each behavior once over shared tables, and the shape of every element
// the tables name, the elements a shape names included.
func TestClosedModelSharesTablesAndShapesItsElements(t *testing.T) {
	t.Parallel()
	action := identityActionGraph(t, closedActionSrc)
	machine := identityStateGraph(t)
	owner := action.Scope.Owner()
	if owner == nil {
		t.Fatal("the action's scope has no owner")
	}
	lowerFails := errors.New("no initial state")
	behaviors := []ModelBehavior{
		{Element: owner, Action: action},
		{Element: owner, Machine: machine},
		{Element: owner, Invalid: lowerFails, StateMachine: true},
	}
	model, form := modelFormOf(t, behaviors, memberShapes{})
	if _, again := modelFormOf(t, behaviors, memberShapes{}); !bytes.Equal(form, again) {
		t.Error("closing the same behaviors twice gave two forms")
	}
	if len(model.Units) != 3 {
		t.Fatalf("%d behaviors, want 3", len(model.Units))
	}
	first, second, third := model.Units[0], model.Units[1], model.Units[2]
	if first.Kind != bir.KindAction || first.Root == 0 || first.Machine != nil {
		t.Errorf("the action is %+v", first)
	}
	if second.Kind != bir.KindStateMachine || second.Root != 0 || second.Machine == nil {
		t.Errorf("the machine is kind %s, root %d", second.Kind, second.Root)
	}
	if third.Kind != bir.KindStateMachine || third.Invalid != lowerFails.Error() || third.Root != 0 || third.Machine != nil {
		t.Errorf("the behavior that failed to lower is %+v", third)
	}
	if first.Element != second.Element || first.Element == 0 {
		t.Errorf("one element is named %d and %d", first.Element, second.Element)
	}
	alone, err := action.Closed()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Flows) != len(alone.Flows) {
		t.Errorf("the model has %d flows, the action alone %d", len(model.Flows), len(alone.Flows))
	}

	var ownerShape *bir.Shape
	shaped := map[bir.ElementRef]bool{}
	for i := range model.Shapes {
		shape := &model.Shapes[i]
		if shaped[shape.Element] {
			t.Errorf("element %d has two shapes", shape.Element)
		}
		shaped[shape.Element] = true
		if shape.Element == first.Element {
			ownerShape = shape
		}
	}
	if ownerShape == nil || len(ownerShape.Features) == 0 {
		t.Fatal("the behavior's element has no shape")
	}
	for _, f := range ownerShape.Features {
		if f.Element == 0 || f.Owner != first.Element {
			t.Errorf("feature %q names element %d of owner %d", f.Name, f.Element, f.Owner)
		}
	}
	if decoded, err := bir.DecodeModel(form); err != nil {
		t.Errorf("decode: %v", err)
	} else if again, err := bir.EncodeModel(decoded); err != nil || !bytes.Equal(form, again) {
		t.Errorf("the decoded model encodes differently (%v)", err)
	}
}

// A feature's value is an expression of the model with the feature it was written on, the
// scope it resolves in and how it was written; its multiplicity is carried bound by bound.
func TestClosedModelCarriesAFeaturesValueAndMultiplicity(t *testing.T) {
	t.Parallel()
	action := identityActionGraph(t, closedActionSrc)
	owner := action.Scope.Owner()
	var x *symbols.Symbol
	for _, member := range owner.Scope.Declarations() {
		if member.Name == "x" {
			x = member
		}
	}
	if x == nil {
		t.Fatal("the action declares no x")
	}
	shapes := memberShapes{value: func(member *symbols.Symbol) ShapeFeature {
		f := ShapeFeature{Name: member.Name, Symbol: member, Owner: owner}
		if member == x {
			f.Value = action.Attributes[0].Value
			f.ValueDecl = x
			f.ValueScope = owner.Scope
			f.Multiplicity = semantics.Range{
				Lower: semantics.Bound{Known: true},
				Upper: semantics.Bound{Infinite: true, Known: true},
			}
			f.Unique = true
		}
		return f
	}}
	model, _ := modelFormOf(t, []ModelBehavior{{Element: owner, Action: action}}, shapes)
	var got *bir.ShapeFeature
	for i := range model.Shapes {
		for j := range model.Shapes[i].Features {
			if f := &model.Shapes[i].Features[j]; f.Name == "x" && model.Shapes[i].Element == model.Units[0].Element {
				got = f
			}
		}
	}
	if got == nil {
		t.Fatal("no feature x in the action's shape")
	}
	if got.Value == nil || got.ValueKind != bir.ValueBinding || got.ValueElement != got.Element || got.ValueScope == 0 {
		t.Fatalf("x's value is %+v", got)
	}
	value := model.Expressions[got.Value.Table-1][got.Value.ID-1]
	if value.Kind != "int" || value.Text != "0" {
		t.Errorf("x's value is the expression %+v, want the literal 0", value)
	}
	want := bir.Range{Lower: bir.Bound{Known: true}, Upper: bir.Bound{Infinite: true, Known: true}}
	if got.Multiplicity != want || !got.Unique {
		t.Errorf("x's multiplicity is %+v, unique %v", got.Multiplicity, got.Unique)
	}
}

// A behavior naming no element, or more than one graph, is refused, not written.
func TestCloseModelRefusesABehaviorThatIsNotOneGraph(t *testing.T) {
	t.Parallel()
	action := identityActionGraph(t, closedActionSrc)
	owner := action.Scope.Owner()
	for name, behavior := range map[string]ModelBehavior{
		"no element": {Action: action},
		"no graph":   {Element: owner},
		"two graphs": {Element: owner, Action: action, Machine: identityStateGraph(t)},
	} {
		var unclosed *UnclosedError
		if _, err := CloseModel(nil, []ModelBehavior{behavior}, nil); !errors.As(err, &unclosed) {
			t.Errorf("%s: %v, want an UnclosedError", name, err)
		}
	}
	model, err := CloseModel(nil, nil, nil)
	if err != nil {
		t.Fatalf("a model of no behavior: %v", err)
	}
	if _, err := bir.EncodeModel(model); err != nil {
		t.Errorf("a model of no behavior does not encode: %v", err)
	}
}
