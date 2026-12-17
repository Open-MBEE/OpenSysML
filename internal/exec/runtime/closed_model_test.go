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
