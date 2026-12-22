package runtime

import (
	"reflect"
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
	enum def Mode { enum idle; enum busy; }
	enum def Size :> Real { = 60.0; = 80.0; }
	abstract part def Thing;
	part def Vessel :> Thing {
		attribute <cap> capacity : Integer = 10;
		attribute mode : Mode;
		ref part other : Thing;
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
	action def Pour { in amount : Integer; out poured : Integer; }
	action Fill {
		action pour : Pour;
		attribute now : Mode := tank.mode;
		attribute size : Size;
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
	decoded, err := bir.DecodeModel(form, model.ResolvedLibrary())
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

// A decoded model answers what an element is declared or classified as: direction,
// abstractness, reference, the literals of an enumeration and a feature's types.
func TestClosedModelStatesTheTraitsOfItsElements(t *testing.T) {
	ctx, scope := documentContextOver(t, closedRelationsSrc)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(form, model.ResolvedLibrary())
	if err != nil {
		t.Fatal(err)
	}
	reader := bir.NewReader(decoded)
	named := map[string]bir.ElementRef{}
	for i, el := range decoded.Elements {
		named[el.QualifiedName] = bir.ElementRef(i + 1)
	}
	traits := func(name string) bir.Traits {
		t.Helper()
		if named[name] == 0 {
			t.Fatalf("%s is no element of the model", name)
		}
		return reader.Traits(named[name])
	}
	if !traits("T::Thing").Abstract || traits("T::Vessel").Abstract {
		t.Error("Thing is abstract and Vessel is not")
	}
	mode := traits("T::Mode")
	if !mode.Enumeration || !mode.Variation || len(mode.Variants) != 2 {
		t.Errorf("Mode has the traits %+v, want an enumeration of two literals", mode)
	}
	if !slices.Equal(mode.Literals, mode.Variants) {
		t.Errorf("Mode has the literals %v and the variants %v, want the same", mode.Literals, mode.Variants)
	}
	// Unnamed literals are no members, so no variant, and are values of the enumeration all the same.
	if size := traits("T::Size"); len(size.Literals) != 2 || len(size.Variants) != 0 {
		t.Errorf("Size has the literals %v and the variants %v, want two unnamed literals", size.Literals, size.Variants)
	} else {
		// Each is the value it declares, which tells one unnamed literal from the other.
		for i, want := range []string{"60.0", "80.0"} {
			got := reader.Traits(size.Literals[i])
			if got.LiteralOf != named["T::Size"] || got.LiteralValue == nil || got.LiteralScope == 0 {
				t.Fatalf("an unnamed literal of Size has the traits %+v, want Size its enumeration and a value", got)
			}
			if value := decoded.Expressions[got.LiteralValue.Table-1][got.LiteralValue.ID-1]; value.Text != want {
				t.Errorf("literal %d of Size is %+v, want %s", i+1, value, want)
			}
		}
	}
	if got := reader.Traits(mode.Literals[0]); got.LiteralValue != nil {
		t.Errorf("a literal of Mode, which declares no value, states %+v", got.LiteralValue)
	}
	for _, literal := range mode.Variants {
		if got := reader.Traits(literal); got.LiteralOf != named["T::Mode"] || got.VariantOf != named["T::Mode"] {
			t.Errorf("the literal %s has the traits %+v, want Mode its enumeration", decoded.Elements[literal-1].QualifiedName, got)
		}
	}
	if got := traits("T::Vessel::mode"); !got.Held || !slices.Equal(got.Types, []bir.ElementRef{named["T::Mode"]}) {
		t.Errorf("mode has the traits %+v, want held and typed by Mode", got)
	}
	if got := traits("T::Vessel::other"); !got.Reference || got.Direction != "" {
		t.Errorf("other has the traits %+v, want a reference of no direction", got)
	}
	// A redefinition that declares no type has the type of what it redefines.
	if got := traits("T::Tank::capacity"); len(got.Types) != 1 || reader.Element(got.Types[0]).QualifiedName != "ScalarValues::Integer" {
		t.Errorf("Tank's capacity has the types %v, want Integer", got.Types)
	}
	in, out := traits("T::Pour::amount"), traits("T::Pour::poured")
	if in.Direction != "in" || !in.Parameter || !in.OwnedParameter || in.Result {
		t.Errorf("amount has the traits %+v, want an in parameter", in)
	}
	if out.Direction != "out" || !out.Parameter || !out.Result {
		t.Errorf("poured has the traits %+v, want an out parameter", out)
	}
}

const closedMetadataSrc = `package T {
	part def Limits { attribute low : ScalarValues::Integer; attribute high : ScalarValues::Integer; }
	metadata def Rated {
		attribute level : ScalarValues::Integer = 1;
		attribute twice : ScalarValues::Integer;
		part limits : Limits;
	}
	metadata def Reviewed;
	action def Run {
		@Rated { level = 3; twice = level * 2; limits { low = 0; } }
		action step;
	}
	metadata Reviewed about Run;
	package Inner {
		@Reviewed;
		action def Other;
	}
}`

// A decoded model states the metadata annotating each element: the metadata type, whether
// the element owns it, and the values its body binds, nested ones under their feature.
func TestClosedModelStatesTheMetadataOfItsElements(t *testing.T) {
	ctx, scope := documentContextOver(t, closedMetadataSrc)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(form, model.ResolvedLibrary())
	if err != nil {
		t.Fatal(err)
	}
	reader := bir.NewReader(decoded)
	named := map[string]bir.ElementRef{}
	for i, el := range decoded.Elements {
		named[el.QualifiedName] = bir.ElementRef(i + 1)
	}
	got := reader.Metadata(named["T::Run"])
	if len(got) != 2 {
		t.Fatalf("Run has the annotations %+v, want the one it owns and the one about it", got)
	}
	rated, reviewed := got[0], got[1]
	// The document's scope tree and the index's each hold the metadata types, so a type is
	// told by its name.
	typeOf := func(a bir.Annotation) string { return reader.Element(a.Type).QualifiedName }
	if typeOf(rated) != "T::Rated" || !rated.Owned || rated.About || len(rated.Values) != 3 {
		t.Fatalf("the annotation Run owns is %+v, want an owned Rated binding three features", rated)
	}
	for i, feature := range []string{"level", "twice"} {
		value := rated.Values[i]
		if value.Feature != feature || value.Value == nil || value.Scope == 0 || len(value.Nested) != 0 {
			t.Errorf("Rated binds %+v, want %s to a value read in a scope", value, feature)
		}
	}
	limits := rated.Values[2]
	if limits.Feature != "limits" || limits.Value != nil || limits.Scope != 0 || len(limits.Nested) != 1 ||
		limits.Nested[0].Feature != "low" || limits.Nested[0].Value == nil {
		t.Errorf("Rated binds %+v, want limits nesting a value of low", limits)
	}
	if typeOf(reviewed) != "T::Reviewed" || !reviewed.About || reviewed.Owned || len(reviewed.Values) != 0 {
		t.Errorf("the annotation about Run is %+v, want a Reviewed it does not own", reviewed)
	}
	// What an object of the metadata type holds is its shape, like any other type's.
	if shape := reader.Shape(rated.Type); shape == nil {
		t.Error("the metadata type Rated has no shape")
	}
	if got := reader.Metadata(named["T::Run::step"]); got != nil {
		t.Errorf("step, which nothing annotates, has the metadata %+v", got)
	}
}

func TestClosedModelStatesOverlayMetadataOnLibraryElement(t *testing.T) {
	const src = `package T {
		metadata def Reviewed;
		part def Machine {
			attribute count : ScalarValues::Integer;
			action def Run {}
		}
		metadata Reviewed about ScalarValues::Integer;
	}`
	ctx, scope := documentContextOver(t, src)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(form, model.ResolvedLibrary())
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range decoded.Metadata {
		if decoded.Elements[rec.Element-1].QualifiedName != "ScalarValues::Integer" {
			continue
		}
		for _, annotation := range rec.Annotations {
			if decoded.Elements[annotation.Type-1].QualifiedName != "T::Reviewed" {
				continue
			}
			if !annotation.About || annotation.Owned {
				t.Fatalf("Integer has %+v, want a non-owned about annotation", annotation)
			}
			return
		}
	}
	t.Fatal("closed Integer has no model-local Reviewed annotation")
}

const closedConnectorsSrc = `package T {
	part def Wheel { port hub; }
	part def Axle { port left; port right; }
	connection def Mount { end part wheel : Wheel; end part axle : Axle; }
	part def Car {
		part wheels : Wheel[2];
		part axle : Axle;
		connection mount : Mount connect wheels#(1) to axle;
		connect wheels to axle;
		interface connect wheels.hub to axle.left;
	}
	part def Sport :> Car {
		connection :>> mount;
	}
	part car : Car;
	part sport : Sport;
	action Drive {
		action look { car.axle; sport.axle; }
	}
}`

// A decoded model states the ends each connector usage attaches, an index apart from
// what it selects from, and those of the usage it redefines when it declares none.
func TestClosedModelStatesTheEndsOfItsConnectors(t *testing.T) {
	ctx, scope := documentContextOver(t, closedConnectorsSrc)
	model, err := ctx.ClosedModel(scope)
	if err != nil {
		t.Fatal(err)
	}
	form, err := bir.EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bir.DecodeModel(form, model.ResolvedLibrary())
	if err != nil {
		t.Fatal(err)
	}
	reader := bir.NewReader(decoded)
	named := map[string]bir.ElementRef{}
	for i, el := range decoded.Elements {
		named[el.QualifiedName] = bir.ElementRef(i + 1)
	}
	first := reader.Connector(named["T::Car::mount"])
	if first == nil || len(first.Ends) != 2 {
		t.Fatalf("first attaches the ends %+v, want two", first)
	}
	if decoded.Scopes[first.Scope-1].Owner != named["T::Car"] {
		t.Errorf("first reads its ends in the scope of element %d, want Car", decoded.Scopes[first.Scope-1].Owner)
	}
	wheel, axle := first.Ends[0], first.Ends[1]
	if wheel.Name != "wheel" || !wheel.Named || wheel.Feature != named["T::Mount::wheel"] || wheel.Index == nil || wheel.Selection == nil {
		t.Errorf("the first end is %+v, want Mount's wheel, indexed", wheel)
	}
	if axle.Name != "axle" || axle.Feature != named["T::Mount::axle"] || axle.Attachment == nil || axle.Index != nil {
		t.Errorf("the second end is %+v, want Mount's axle, whole", axle)
	}
	// A redefinition that declares no end attaches those of what it redefines, read there.
	inherited := reader.Connector(named["T::Sport::mount"])
	if inherited == nil || !reflect.DeepEqual(inherited.Ends, first.Ends) || inherited.Scope != first.Scope {
		t.Errorf("Sport's first attaches %+v, want the ends of Car's %+v", inherited, first)
	}
	// A connector of no name is an element all the same, which its owner's traits list;
	// its ends take the library's names, which no element declares.
	owned := reader.Traits(named["T::Car"]).Connectors
	if len(owned) != 2 {
		t.Fatalf("Car owns the connectors of no name %v, want the connect and the interface", owned)
	}
	for i, keyword := range []string{"connect", "interface"} {
		rec := reader.Connector(owned[i])
		if rec == nil || len(rec.Ends) != 2 || rec.Ends[0].Name != "source" || rec.Ends[1].Name != "target" || rec.Ends[0].Attachment == nil {
			t.Fatalf("the %s of Car attaches %+v, want the library's source and target", keyword, rec)
		}
		if el := decoded.Elements[owned[i]-1]; el.Name != "" {
			t.Errorf("the %s of Car is the element %+v, want one of no name", keyword, el)
		}
		if decoded.Scopes[rec.Scope-1].Owner != named["T::Car"] {
			t.Errorf("the %s of Car reads its ends in the scope of element %d, want Car", keyword, decoded.Scopes[rec.Scope-1].Owner)
		}
	}
	// A specialization owns those of its general, the same elements, after its own: the
	// redefinition declares no name, so the interpreter counts it among them.
	if got := reader.Traits(named["T::Sport"]).Connectors; len(got) != 3 || !slices.Equal(got[1:], owned) {
		t.Errorf("Sport owns the connectors of no name %v, want its redefinition and Car's %v", got, owned)
	}
	if reader.Connector(named["T::Car::axle"]) != nil {
		t.Error("axle, no connector, attaches ends")
	}
}
