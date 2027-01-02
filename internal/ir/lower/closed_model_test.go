package lower

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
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
	model, _, err := CloseModel(nil, behaviors, shapes)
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
// scope it resolves in and its operator's `default` and `:=`; its multiplicity is carried
// bound by bound.
func TestClosedModelCarriesAFeaturesValueAndMultiplicity(t *testing.T) {
	t.Parallel()
	for operator, want := range map[string][2]bool{
		"=":          {false, false},
		":=":         {false, true},
		"default":    {true, false},
		"default =":  {true, false},
		"default :=": {true, true},
	} {
		action := identityActionGraph(t, strings.Replace(closedActionSrc, "x : Integer = 0", "x : Integer "+operator+" 0", 1))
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
		value, _, _, ok := ast.ValuePartOf(x.Decl)
		if !ok {
			t.Fatalf("%s: x states no value", operator)
		}
		shapes := memberShapes{value: func(member *symbols.Symbol) ShapeFeature {
			f := ShapeFeature{Name: member.Name, Symbol: member, Owner: owner}
			if member == x {
				f.Value = value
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
			t.Fatalf("%s: no feature x in the action's shape", operator)
		}
		if got.Value == nil || got.ValueElement != got.Element || got.ValueScope == 0 {
			t.Fatalf("%s: x's value is %+v", operator, got)
		}
		if [2]bool{got.ValueIsDefault, got.ValueIsInitial} != want {
			t.Errorf("%s: default %v, initial %v", operator, got.ValueIsDefault, got.ValueIsInitial)
		}
		expr := model.Expressions[got.Value.Table-1][got.Value.ID-1]
		if expr.Kind != "int" || expr.Text != "0" {
			t.Errorf("%s: x's value is the expression %+v, want the literal 0", operator, expr)
		}
		wantRange := bir.Range{Lower: bir.Bound{Known: true}, Upper: bir.Bound{Infinite: true, Known: true}}
		if got.Multiplicity != wantRange || !got.Unique {
			t.Errorf("%s: x's multiplicity is %+v, unique %v", operator, got.Multiplicity, got.Unique)
		}
	}
}

// askedShapes records each element a model asks the shape of.
type askedShapes struct {
	memberShapes
	asked map[*symbols.Symbol]int
}

func (s askedShapes) ShapeOf(element *symbols.Symbol) []ShapeFeature {
	s.asked[element]++
	return s.memberShapes.ShapeOf(element)
}

// Every element of the model is asked its shape once, whichever record came to name it:
// a flow's, a shape's, or an expression's, which are written after the flows.
func TestClosedModelShapesEveryElementItNames(t *testing.T) {
	t.Parallel()
	action := identityActionGraph(t, closedActionSrc)
	shapes := askedShapes{asked: map[*symbols.Symbol]int{}}
	model, _ := modelFormOf(t, []ModelBehavior{{Element: action.Scope.Owner(), Action: action}}, shapes)
	if len(shapes.asked) != len(model.Elements) {
		t.Errorf("%d elements were asked their shape, of %d", len(shapes.asked), len(model.Elements))
	}
	for sym, times := range shapes.asked {
		if times != 1 {
			t.Errorf("%s was asked its shape %d times", sym.Name, times)
		}
	}
	named := false
	for _, table := range model.Expressions {
		for _, expr := range table {
			named = named || expr.Ref != nil && expr.Ref.Element != 0
		}
	}
	if !named {
		t.Error("no expression of the fixture names an element")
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
		if _, _, err := CloseModel(nil, []ModelBehavior{behavior}, nil); !errors.As(err, &unclosed) {
			t.Errorf("%s: %v, want an UnclosedError", name, err)
		}
	}
	model, _, err := CloseModel(nil, nil, nil)
	if err != nil {
		t.Fatalf("a model of no behavior: %v", err)
	}
	if _, err := bir.EncodeModel(model); err != nil {
		t.Errorf("a model of no behavior does not encode: %v", err)
	}
}

// relatedShapes answers relations as well as shapes: each element specializes and is
// owned by general, and has it under the name "general" and nothing under "gone".
type relatedShapes struct {
	memberShapes
	general *symbols.Symbol
}

func (s relatedShapes) RelationsOf(element *symbols.Symbol) (ElementRelations, bool) {
	if element == s.general {
		return ElementRelations{}, false
	}
	return ElementRelations{
		Owner:       s.general,
		Specializes: []*symbols.Symbol{s.general},
		References:  s.general,
		Redefines:   []*symbols.Symbol{s.general},
		Members:     []NamedMember{{Name: "general", Member: s.general}, {Name: "gone"}},
	}, true
}

func (s relatedShapes) TraitsOf(element *symbols.Symbol) ElementTraits {
	if element == s.general {
		return ElementTraits{Abstract: true}
	}
	if element.Kind != symbols.SymbolActionDef && element.Kind != symbols.SymbolActionUsage {
		return ElementTraits{}
	}
	return ElementTraits{Direction: program.DirIn, Held: true, Types: []*symbols.Symbol{s.general}, VariantOf: s.general}
}

// MetadataOf answers one annotation, of the general, of each element but the general.
func (s relatedShapes) MetadataOf(element *symbols.Symbol) []semantics.ElementMetadata {
	if element == s.general {
		return nil
	}
	return []semantics.ElementMetadata{{Type: s.general, Owned: true, Bindings: []semantics.MetadataBinding{
		{Feature: "outer", Nested: []semantics.MetadataBinding{{Feature: "inner"}}},
	}}}
}

// EndsOf answers one end, attached to the general, of each element that is an action.
func (s relatedShapes) EndsOf(element *symbols.Symbol) ConnectorEnds {
	if element.Kind != symbols.SymbolActionDef && element.Kind != symbols.SymbolActionUsage || element == s.general {
		return ConnectorEnds{}
	}
	return ConnectorEnds{Ends: []semantics.ConnectorEndAttachment{{Name: "source", Named: true, EndFeature: s.general, Declared: s.general}}}
}

// A content that answers relations has them written for every element it answers for,
// those only a relation names among them; one that answers shapes alone leaves them out.
func TestClosedModelCarriesTheRelationsOfItsElements(t *testing.T) {
	t.Parallel()
	action := identityActionGraph(t, closedActionSrc)
	owner := action.Scope.Owner()
	general := &symbols.Symbol{Name: "General", Kind: symbols.SymbolActionDef}
	model, _ := modelFormOf(t, []ModelBehavior{{Element: owner, Action: action}}, relatedShapes{general: general})
	generalRef := bir.ElementRef(0)
	for i, el := range model.Elements {
		if el.Name == "General" {
			generalRef = bir.ElementRef(i + 1)
		}
	}
	if generalRef == 0 {
		t.Fatal("the element only a relation names is no element of the model")
	}
	if len(model.Relations) != len(model.Elements)-1 {
		t.Fatalf("%d of %d elements are related, want all but the general", len(model.Relations), len(model.Elements))
	}
	for _, rec := range model.Relations {
		want := bir.Relations{
			Element:     rec.Element,
			Owner:       generalRef,
			Specializes: []bir.ElementRef{generalRef},
			References:  generalRef,
			Redefines:   []bir.ElementRef{generalRef},
			Members:     []bir.Member{{Name: "general", Element: generalRef}, {Name: "gone"}},
		}
		if rec.Element == generalRef || !reflect.DeepEqual(rec, want) {
			t.Fatalf("relations %+v, want %+v", rec, want)
		}
	}
	reader := bir.NewReader(model)
	// Traits are written for a related element that has some: the general is not related,
	// and an element with none has no record.
	want := bir.Traits{
		Element: model.Units[0].Element, Direction: "in", Held: true,
		Types: []bir.ElementRef{generalRef}, VariantOf: generalRef,
	}
	if got := reader.Traits(model.Units[0].Element); !reflect.DeepEqual(got, want) {
		t.Errorf("the action has the traits %+v, want %+v", got, want)
	}
	wantEnds := &bir.Connector{
		Element: model.Units[0].Element,
		Ends:    []bir.End{{Name: "source", Named: true, Feature: generalRef, Declared: generalRef}},
	}
	if got := reader.Connector(model.Units[0].Element); !reflect.DeepEqual(got, wantEnds) {
		t.Errorf("the action attaches the ends %+v, want %+v", got, wantEnds)
	}
	wantMetadata := []bir.Annotation{{Type: generalRef, Owned: true, Values: []bir.AnnotationValue{
		{Feature: "outer", Nested: []bir.AnnotationValue{{Feature: "inner"}}},
	}}}
	if got := reader.Metadata(model.Units[0].Element); !reflect.DeepEqual(got, wantMetadata) {
		t.Errorf("the action has the metadata %+v, want %+v", got, wantMetadata)
	}
	if got := reader.Metadata(generalRef); got != nil {
		t.Errorf("the general, which nothing annotates, has the metadata %+v", got)
	}
	if reader.Connector(generalRef) != nil {
		t.Errorf("the general, which is not related, attaches the ends %+v", reader.Connector(generalRef))
	}
	if !reader.Traits(generalRef).Empty() {
		t.Errorf("the general, which is not related, has the traits %+v", reader.Traits(generalRef))
	}
	for _, rec := range model.Traits {
		if rec.Empty() {
			t.Errorf("a record states no trait of element %d", rec.Element)
		}
	}
	if got, ok := reader.Member(model.Units[0].Element, "general"); !ok || got != generalRef {
		t.Errorf("the action has %d under general, want %d", got, generalRef)
	}

	plain, _ := modelFormOf(t, []ModelBehavior{{Element: owner, Action: action}}, memberShapes{})
	if len(plain.Relations) != 0 || len(plain.Traits) != 0 || len(plain.Connectors) != 0 || len(plain.Metadata) != 0 {
		t.Errorf("a content of shapes alone wrote %d relations, %d traits and %d connectors", len(plain.Relations), len(plain.Traits), len(plain.Connectors))
	}
}
