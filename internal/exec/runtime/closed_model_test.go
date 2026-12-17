package runtime

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
)

const closedModelSrc = `package T {
	private import ScalarValues::*;
	part def Tank { attribute level : Integer default := 3; }
	part tank : Tank;
	action <F> Fill {
		attribute seen : Integer := 0;
		first start;
		then action record assign note := tank.level;
		then if seen > 1 { action spill; }
		then done;
		attribute note : Integer := 0;
	}
	state def Valve {
		entry; then closed;
		state closed;
		state open;
		transition opening first closed then open;
	}
}`

// A model lists the behaviors a run can start, the ones a branch declares and a named
// assignment among them, and not the parts of another's graph; it shapes an element an
// expression alone names, with the operator its value was written with.
func TestClosedModelListsBehaviorsAndShapesWhatExpressionsName(t *testing.T) {
	ctx, scope := documentContextOver(t, closedModelSrc)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bir.EncodeModel(model); err != nil {
		t.Fatal(err)
	}
	name := func(ref bir.ElementRef) string { return model.Elements[ref-1].QualifiedName }
	var behaviors []string
	for _, unit := range model.Units {
		if unit.Invalid != "" {
			t.Errorf("%s is invalid: %s", name(unit.Element), unit.Invalid)
		}
		behaviors = append(behaviors, name(unit.Element))
	}
	for _, want := range []string{"T::Fill", "T::Fill::record", "T::Valve"} {
		if !slices.Contains(behaviors, want) {
			t.Errorf("%s is no behavior of the model: %v", want, behaviors)
		}
	}
	spill := false
	for _, unit := range model.Units {
		el := model.Elements[unit.Element-1]
		spill = spill || el.Name == "spill"
		if el.Name == "opening" || el.Name == "closed" || el.Name == "start" || el.Name == "done" {
			t.Errorf("%s, a part of its owner's graph, is a behavior", el.QualifiedName)
		}
	}
	if fills := len(behaviors) - len(slices.DeleteFunc(slices.Clone(behaviors), func(n string) bool { return n == "T::Fill" })); fills != 1 {
		t.Errorf("an action with a short name is listed %d times", fills)
	}
	if !spill {
		t.Errorf("the action a branch declares is no behavior of the model: %v", behaviors)
	}

	shapes := map[string]*bir.Shape{}
	for i := range model.Shapes {
		shapes[name(model.Shapes[i].Element)] = &model.Shapes[i]
	}
	// Only the assignment's value names tank.
	tank := shapes["T::tank"]
	if tank == nil {
		t.Fatalf("the part an expression names has no shape")
	}
	var level *bir.ShapeFeature
	for i := range tank.Features {
		if tank.Features[i].Name == "level" {
			level = &tank.Features[i]
		}
	}
	if level == nil || level.Value == nil || !level.ValueIsDefault || !level.ValueIsInitial {
		t.Errorf("tank's level is %+v, want a value written `default :=`", level)
	}
}

const closedRelationsSrc = `package T {
	private import ScalarValues::*;
	part def Vessel {
		attribute <cap> capacity : Integer = 10;
		attribute level : Integer = 0;
		action drain;
	}
	part def Tank :> Vessel {
		attribute :>> capacity = 20;
		attribute limit :>> level = 5;
	}
	part def Gauge {
		attribute :>> Vessel::capacity;
	}
	part tank : Tank;
	part gauge : Gauge;
	action Fill {
		action look assign seen := tank.capacity;
		action read assign seen := gauge.cap;
		attribute seen : Integer := 0;
	}
}`

// A decoded model answers what an element specializes, redefines and has under a name
// without the semantic model: a redefinition that declares no name answers to the name of
// the feature it redefines, one under another name hides that name, and what a general
// declares is found through it.
func TestClosedModelRelatesItsElements(t *testing.T) {
	ctx, scope := documentContextOver(t, closedRelationsSrc)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(form)
	if err != nil {
		t.Fatal(err)
	}
	reader := bir.NewReader(decoded)
	named := map[string]bir.ElementRef{}
	for i, el := range decoded.Elements {
		named[el.QualifiedName] = bir.ElementRef(i + 1)
	}
	tank, tankDef, vessel := named["T::tank"], named["T::Tank"], named["T::Vessel"]
	if tank == 0 || tankDef == 0 || vessel == 0 {
		t.Fatalf("tank %d, Tank %d, Vessel %d are not all elements of the model", tank, tankDef, vessel)
	}
	supers := reader.Supertypes(tank)
	if len(supers) < 2 || supers[0] != tankDef || !reader.Conforms(tank, vessel) || reader.Conforms(vessel, tank) {
		t.Errorf("tank specializes %v, want Tank first and Vessel among them", supers)
	}
	for name, want := range map[string]string{
		"capacity": "T::Tank::capacity",
		"cap":      "T::Tank::capacity",
		"limit":    "T::Tank::limit",
		"drain":    "T::Vessel::drain",
	} {
		got, ok := reader.Member(tank, name)
		if !ok || decoded.Elements[got-1].QualifiedName != want {
			t.Errorf("tank has %d under %q, want %s", got, name, want)
		}
	}
	// A feature redefined under another name is not inherited, and its name names nothing.
	for _, name := range []string{"level", "missing"} {
		if got, ok := reader.Member(tank, name); ok {
			t.Errorf("tank has %d under %q", got, name)
		}
	}
	if got, ok := reader.Member(vessel, "level"); !ok || decoded.Elements[got-1].QualifiedName != "T::Vessel::level" {
		t.Errorf("Vessel has %d under level", got)
	}
	// A member named after a feature of a type its owner does not specialize answers to
	// that feature's short name too.
	for _, name := range []string{"capacity", "cap"} {
		got, ok := reader.Member(named["T::gauge"], name)
		if !ok || decoded.Elements[got-1].QualifiedName != "T::Gauge::capacity" {
			t.Errorf("gauge has %d under %q, want T::Gauge::capacity", got, name)
		}
	}
	limit, _ := reader.Member(tank, "limit")
	if got := reader.Redefined(limit); len(got) != 1 || decoded.Elements[got[0]-1].QualifiedName != "T::Vessel::level" {
		t.Errorf("limit redefines %v, want Vessel's level alone", got)
	}
	if rec := reader.Relations(limit); rec == nil || rec.Owner != tankDef {
		t.Errorf("limit's relations are %+v, want Tank its owner", rec)
	}
	// Tank declares nothing under drain, so its record states nothing for the name.
	for _, m := range reader.Relations(tank).Members {
		t.Errorf("tank, which declares nothing, states the member %+v", m)
	}
}
