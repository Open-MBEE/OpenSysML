package queryexec

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// objectBody is a session's worth of objects: a car holding an engine and four
// wheels, and a spare wheel held on its own, each with values a run may change.
const objectBody = `
part def Wheel {
	attribute pressure : Integer default 30;
}
part def Engine {
	attribute power : Integer default 100;
}
part def Car {
	part engine : Engine;
	part wheels : Wheel[4];
	attribute doors : Integer default 4;
}
part car : Car;
part spare : Wheel {
	attribute :>> pressure = 20;
}
`

const objectQueries = `
calc def Held :> Query {
	in root : Element;
	Project(
		source = Descendants(source = root, maxDepth = 3),
		properties = ("qualifiedName", "name", "pressure"),
		tolerate = true
	)
}
calc def Direct :> Query {
	in root : Element;
	Project(source = OwnedElements(source = root), properties = ("name", "owner", "@id"))
}
calc def Up :> Query {
	in root : Element;
	Project(source = Ancestors(source = root, maxDepth = 3), properties = ("qualifiedName", "type"))
}
calc def Wheels :> Query {
	in root : Element;
	OrderBy(
		source = Project(
			source = WhereType(source = Descendants(source = root, maxDepth = 3), type = "Wheel"),
			properties = ("qualifiedName", "pressure")
		),
		property = "pressure",
		direction = "descending",
		missing = "last",
		multiple = "first"
	)
}
calc def Soft :> Query {
	in root : Element;
	Project(
		source = WhereFeature(
			source = WhereType(source = Descendants(source = root, maxDepth = 3), type = "Wheel"),
			'feature' = "pressure",
			operator = "<",
			value = "30"
		),
		properties = ("qualifiedName")
	)
}
calc def Named :> Query {
	in root : Element;
	WhereName(source = Descendants(source = root, maxDepth = 3), operator = "=", value = "engine")
}
calc def Engines :> Query {
	in root : Element;
	Project(source = root, properties = ("qualifiedName", "engine", "doors"))
}
calc def DoorPaths :> Query {
	Project(
		source = Objects(type = "Car"),
		properties = ("qualifiedName", "doors"),
		columns = (Column(name = "path", path = "doors"))
	)
}
calc def EveryWheel :> Query {
	Project(source = Objects(type = "Wheel"), properties = ("qualifiedName", "pressure"))
}
calc def EveryPart :> Query {
	Objects(type = "PartUsage")
}
calc def Traced :> Query {
	in root : Element;
	RelatedElements(
		source = root,
		relationshipKind = "satisfaction",
		direction = "incoming",
		maxDepth = 1
	)
}
`

type objectFixture struct {
	executionFixture
	ctx   *runtime.Context
	car   *runtime.Instance
	spare *runtime.Instance
}

func loadObjectFixture(t *testing.T) objectFixture {
	t.Helper()
	fixture := loadExecutionFixture(t, objectBody+objectQueries)
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	car, err := ctx.Instantiate(fixture.symbol(t, "car"))
	if err != nil {
		t.Fatalf("Instantiate car: %v", err)
	}
	spare, err := ctx.Instantiate(fixture.symbol(t, "spare"))
	if err != nil {
		t.Fatalf("Instantiate spare: %v", err)
	}
	return objectFixture{executionFixture: fixture, ctx: ctx, car: car, spare: spare}
}

func (f objectFixture) context() Context {
	return Context{
		Index: f.index, Resolver: f.resolver, Model: f.model, Runtime: f.ctx,
		Roots: []Root{{Label: "car", Object: f.car}, {Label: "spare", Object: f.spare}},
	}
}

func (f objectFixture) run(t *testing.T, name string, bindings Bindings) (*RowSet, error) {
	t.Helper()
	return Execute(f.program(t, name), f.context(), bindings, Options{})
}

func (f objectFixture) rows(t *testing.T, name string, bindings Bindings) *RowSet {
	t.Helper()
	result, err := f.run(t, name, bindings)
	if err != nil {
		t.Fatalf("execute %s: %v", name, err)
	}
	return result
}

func (f objectFixture) write(t *testing.T, inst *runtime.Instance, feature string, value int64) {
	t.Helper()
	err := inst.SetFeatureValue(f.ctx, feature, runtime.Value{
		Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: value},
	})
	if err != nil {
		t.Fatalf("write %s: %v", feature, err)
	}
}

// objectLabels renders the objects a result selected, in order.
// integerOf returns the single integer a cell holds.
func integerOf(values []Value) (int64, bool) {
	if len(values) != 1 {
		return 0, false
	}
	return values[0].Integer()
}

func objectLabels(t *testing.T, result *RowSet) []string {
	t.Helper()
	var out []string
	for _, row := range result.Rows() {
		_, label, ok := row.Element().Object()
		if !ok {
			t.Fatalf("row %v is not an object", row.Element().Kind())
		}
		out = append(out, label)
	}
	return out
}

func TestObjectValueCarriesInstanceLabelAndDeclaration(t *testing.T) {
	fixture := loadObjectFixture(t)
	value := ObjectValue(fixture.car, "Demo::car")
	if value.Kind() != ValueObject {
		t.Fatalf("kind = %s, want %s", value.Kind(), ValueObject)
	}
	inst, label, ok := value.Object()
	if !ok || inst != fixture.car || label != "Demo::car" {
		t.Fatalf("Object() = %v %q %v", inst, label, ok)
	}
	if _, ok := value.Element(); ok {
		t.Fatal("an object value is not an element")
	}
	if _, ok := value.String(); ok {
		t.Fatal("an object value is not a string")
	}
	if value.Origin() != fixture.car.Type.Origin() {
		t.Fatalf("origin = %v, want the declaration car", value.Origin())
	}
	if _, _, ok := ObjectValue(nil, "gone").Object(); ok {
		t.Fatal("a nil instance is no object value")
	}
	if _, _, ok := ElementValue(fixture.symbol(t, "car")).Object(); ok {
		t.Fatal("an element value is no object value")
	}
}

func TestExecuteTraversesObjectsUnderTheirPaths(t *testing.T) {
	fixture := loadObjectFixture(t)
	root := Bindings{"root": {ObjectValue(fixture.car, "car")}}

	held := fixture.rows(t, "Held", root)
	wantPaths := []string{"car.engine", "car.wheels[1]", "car.wheels[2]", "car.wheels[3]", "car.wheels[4]"}
	if got := objectLabels(t, held); strings.Join(got, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("descendants = %v, want %v", got, wantPaths)
	}
	if got := cellTexts(t, held, 0); strings.Join(got, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("qualifiedName = %v, want %v", got, wantPaths)
	}
	if got := cellTexts(t, held, 1); strings.Join(got, ",") != "engine,wheels[1],wheels[2],wheels[3],wheels[4]" {
		t.Fatalf("name = %v", got)
	}
	// The engine has no pressure: absent, not an error.
	if values := held.Rows()[0].Cells()[2].Values(); len(values) != 0 {
		t.Fatalf("engine pressure = %v, want absent", values)
	}
	for i, row := range held.Rows()[1:] {
		values := row.Cells()[2].Values()
		if n, ok := integerOf(values); !ok || n != 30 {
			t.Fatalf("wheels[%d] pressure = %v, want 30", i+1, values)
		}
	}

	direct := fixture.rows(t, "Direct", root)
	if got := cellTexts(t, direct, 0); strings.Join(got, ",") != "engine,wheels[1],wheels[2],wheels[3],wheels[4]" {
		t.Fatalf("owned names = %v", got)
	}
	if got := cellTexts(t, direct, 1); got[0] != "car" || got[4] != "car" {
		t.Fatalf("owners = %v, want car", got)
	}
	if got := cellTexts(t, direct, 2); !strings.HasPrefix(got[0], "#") || got[0] == got[1] {
		t.Fatalf("ids = %v, want distinct session identities", got)
	}

	// Ancestors of a wheel: the car, reached under the path it was bound by.
	wheels, err := fixture.ctx.HeldObjects(fixture.car)
	if err != nil {
		t.Fatalf("held objects: %v", err)
	}
	up := fixture.rows(t, "Up", Bindings{"root": {ObjectValue(wheels[2].Instance, "car.wheels[2]")}})
	if got := cellTexts(t, up, 0); strings.Join(got, ",") != "car" {
		t.Fatalf("ancestors = %v, want car", got)
	}
	if got := cellTexts(t, up, 1); strings.Join(got, ",") != "Observatory::Car" {
		t.Fatalf("ancestor elementType = %v, want Observatory::Car", got)
	}
}

func TestExecuteReadsCurrentObjectValues(t *testing.T) {
	fixture := loadObjectFixture(t)
	root := Bindings{"root": {ObjectValue(fixture.car, "car")}}
	wheels, err := fixture.ctx.HeldObjects(fixture.car)
	if err != nil {
		t.Fatalf("held objects: %v", err)
	}
	fixture.write(t, wheels[1].Instance, "pressure", 12)
	fixture.write(t, wheels[3].Instance, "pressure", 45)

	ordered := fixture.rows(t, "Wheels", root)
	if got := cellTexts(t, ordered, 0); strings.Join(got, ",") != "car.wheels[3],car.wheels[2],car.wheels[4],car.wheels[1]" {
		t.Fatalf("wheels by pressure = %v", got)
	}
	if got := integerTexts(t, ordered, 1); got[0] != 45 || got[3] != 12 {
		t.Fatalf("pressures = %v, want 45..12", got)
	}
	soft := fixture.rows(t, "Soft", root)
	if got := cellTexts(t, soft, 0); strings.Join(got, ",") != "car.wheels[1]" {
		t.Fatalf("soft wheels = %v, want car.wheels[1]", got)
	}

	// A second execution reads the value written since, not a snapshot.
	fixture.write(t, wheels[1].Instance, "pressure", 60)
	if got := integerTexts(t, fixture.rows(t, "Wheels", root), 1); got[0] != 60 {
		t.Fatalf("pressures after write = %v, want 60 first", got)
	}

	named := fixture.rows(t, "Named", root)
	if got := objectLabels(t, named); strings.Join(got, ",") != "car.engine" {
		t.Fatalf("named engine = %v", got)
	}

	// Projecting a part feature keeps the object it holds as an object cell.
	engines := fixture.rows(t, "Engines", root)
	cell := engines.Rows()[0].Cells()[1].Values()
	if len(cell) != 1 {
		t.Fatalf("engine cell = %v, want one object", cell)
	}
	if inst, label, ok := cell[0].Object(); !ok || label != "car.engine" || inst.HeldUnder() != fixture.symbol(t, "Car::engine") {
		t.Fatalf("engine cell = %v %q %v", inst, label, ok)
	}
	if got := integerTexts(t, engines, 2); got[0] != 4 {
		t.Fatalf("doors = %v, want 4", got)
	}
}

func TestExecuteColumnPathReadsObjectRowProperty(t *testing.T) {
	fixture := loadObjectFixture(t)
	result := fixture.rows(t, "DoorPaths", Bindings{})
	rows := result.Rows()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	projected, ok := rows[0].Cells()[1].Values()[0].Integer()
	if !ok {
		t.Fatalf("Project property = %+v, want integer", rows[0].Cells()[1].Values())
	}
	path, ok := rows[0].Cells()[2].Values()[0].Integer()
	if !ok || path != projected {
		t.Fatalf("path property = %+v, Project property = %d", rows[0].Cells()[2].Values(), projected)
	}
}

func TestExecuteObjectsEnumeratesTheSession(t *testing.T) {
	fixture := loadObjectFixture(t)
	every := fixture.rows(t, "EveryWheel", nil)
	// Roots in the session's order, then the objects they hold.
	want := "spare,car.wheels[1],car.wheels[2],car.wheels[3],car.wheels[4]"
	if got := cellTexts(t, every, 0); strings.Join(got, ",") != want {
		t.Fatalf("Objects(Wheel) = %v, want %s", got, want)
	}
	if got := integerTexts(t, every, 1); got[0] != 20 || got[4] != 30 {
		t.Fatalf("pressures = %v, want 20 then 30s", got)
	}
	parts := fixture.rows(t, "EveryPart", nil)
	if got := objectLabels(t, parts); strings.Join(got, ",") != "car,spare,car.engine,car.wheels[1],car.wheels[2],car.wheels[3],car.wheels[4]" {
		t.Fatalf("Objects(PartUsage) = %v", got)
	}

	// Without a session there is nothing to enumerate: a typed error, not an empty result.
	_, err := Execute(fixture.program(t, "EveryWheel"),
		Context{Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model}, nil, Options{})
	executionError(t, err, ErrorNoRuntime)

	_, err = Execute(fixture.program(t, "EveryWheel"),
		Context{Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model,
			Roots: []Root{{Label: "car", Object: fixture.car}}}, nil, Options{})
	executionError(t, err, ErrorInvalidContext)
}

func TestExecuteRefusesObjectRowsWhereTheModelIsRead(t *testing.T) {
	fixture := loadObjectFixture(t)
	_, err := fixture.run(t, "Traced", Bindings{"root": {ObjectValue(fixture.car, "car")}})
	related := executionError(t, err, ErrorObjectRow)
	if related.Target != "car" || !strings.Contains(related.Error(), "not to object car") {
		t.Fatalf("object-row error = %v", related)
	}

	// An object bound to a query executed over the model alone is not a row.
	_, err = Execute(fixture.program(t, "Held"),
		Context{Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model},
		Bindings{"root": {ObjectValue(fixture.car, "car")}}, Options{})
	executionError(t, err, ErrorInvalidArgument)

	// Element rows keep reading the model in the same execution.
	declared := fixture.rows(t, "Held", Bindings{"root": {ElementValue(fixture.symbol(t, "Car"))}})
	if got := cellTexts(t, declared, 0); strings.Join(got, ",") != "Observatory::Car::engine,Observatory::Car::wheels,Observatory::Car::doors" {
		t.Fatalf("declared descendants = %v", got)
	}
}

// A quoted name may hold the very characters that separate a label's segments,
// so a label is cut at a separator outside its quotes, escapes included.
func TestSplitLabelHonoursQuotedNames(t *testing.T) {
	for _, tc := range []struct {
		label, before, sep, segment string
	}{
		{"car", "", "", "car"},
		{"#7", "", "", "#7"},
		{"Demo::car", "Demo", "::", "car"},
		{"Demo::car.wheels[2]", "Demo::car", ".", "wheels[2]"},
		{"car.'front.left'", "car", ".", "'front.left'"},
		{"car.'a::b'[3]", "car", ".", "'a::b'[3]"},
		{"'Demo.Cars'::car", "'Demo.Cars'", "::", "car"},
		{"'it\\'s'.wheel", "'it\\'s'", ".", "wheel"},
		{"'back\\\\slash.x'", "", "", "'back\\\\slash.x'"},
		{"'front.left'", "", "", "'front.left'"},
	} {
		before, sep, segment := splitLabel(tc.label)
		if before != tc.before || sep != tc.sep || segment != tc.segment {
			t.Errorf("splitLabel(%q) = %q %q %q, want %q %q %q",
				tc.label, before, sep, segment, tc.before, tc.sep, tc.segment)
		}
		if got := lastSegment(tc.label); got != tc.segment {
			t.Errorf("lastSegment(%q) = %q, want %q", tc.label, got, tc.segment)
		}
	}
}

// An object held under a quoted name is named and owned as the label spells
// it: the quotes, not the punctuation inside them, decide where a segment ends.
func TestExecuteNamesObjectsHeldUnderQuotedNames(t *testing.T) {
	fixture := loadExecutionFixture(t, `
part def Wheel { attribute pressure : Integer default 30; }
part def Car { part 'front.left' : Wheel; part 'rear::right' : Wheel; }
part 'my.car' : Car;
`+objectQueries)
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	car, err := ctx.Instantiate(fixture.symbol(t, "my.car"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	context := Context{
		Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model, Runtime: ctx,
		Roots: []Root{{Label: "'my.car'", Object: car}},
	}
	direct, err := Execute(fixture.program(t, "Direct"), context, Bindings{"root": {ObjectValue(car, "'my.car'")}}, Options{})
	if err != nil {
		t.Fatalf("execute Direct: %v", err)
	}
	if got := cellTexts(t, direct, 0); strings.Join(got, ",") != "'front.left','rear::right'" {
		t.Fatalf("owned names = %v", got)
	}
	if got := cellTexts(t, direct, 1); strings.Join(got, ",") != "'my.car','my.car'" {
		t.Fatalf("owners = %v, want 'my.car'", got)
	}

	held, err := ctx.HeldObjects(car)
	if err != nil {
		t.Fatalf("held objects: %v", err)
	}
	up, err := Execute(fixture.program(t, "Up"), context,
		Bindings{"root": {ObjectValue(held[0].Instance, "'my.car'.'front.left'")}}, Options{})
	if err != nil {
		t.Fatalf("execute Up: %v", err)
	}
	if got := cellTexts(t, up, 0); strings.Join(got, ",") != "'my.car'" {
		t.Fatalf("ancestors = %v, want 'my.car'", got)
	}
}

// A structured attribute given its value explicitly holds that value as an object too,
// so a query reaches it as it reaches one the attribute holds of itself.
func TestExecuteReachesValuedStructuredAttributeObjects(t *testing.T) {
	fixture := loadExecutionFixture(t, `
attribute def Centroid { attribute x : Real; attribute y : Real; }
part def Car {
	attribute center : Centroid = new Centroid(3.0, 4.0);
	attribute mass : Real = 2.0;
	attribute unset : Integer;
	attribute next = unset + 1;
	attribute span[*] = 1..15000;
}
part car : Car;
calc def Points :> Query {
	Project(source = Objects(type = "Centroid"), properties = ("qualifiedName", "x", "y"))
}
`+objectQueries)
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	car, err := ctx.Instantiate(fixture.symbol(t, "car"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	context := Context{
		Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model, Runtime: ctx,
		Roots: []Root{{Label: "car", Object: car}},
	}
	direct, err := Execute(fixture.program(t, "Direct"), context, Bindings{"root": {ObjectValue(car, "car")}}, Options{})
	if err != nil {
		t.Fatalf("execute Direct: %v", err)
	}
	if got := cellTexts(t, direct, 0); strings.Join(got, ",") != "center" {
		t.Fatalf("owned names = %v, want center", got)
	}
	points, err := Execute(fixture.program(t, "Points"), context, nil, Options{})
	if err != nil {
		t.Fatalf("execute Points: %v", err)
	}
	if got := cellTexts(t, points, 0); strings.Join(got, ",") != "car.center" {
		t.Fatalf("points = %v, want car.center", got)
	}
	if x, y := cellTexts(t, points, 1), cellTexts(t, points, 2); x[0] != "3.0" || y[0] != "4.0" {
		t.Fatalf("center = (%v, %v), want (3.0, 4.0)", x, y)
	}
}

// The operand a choice in a value takes decides what is held: a structured value a calculation
// hands on is reached, plain data that cannot be read is passed over, a structured one is reported.
func TestExecuteReachesTheStructuredValueAChoiceTakes(t *testing.T) {
	const model = `
attribute def Centroid { attribute x : Real; attribute y : Real; }
calc def Hand { in x; return r; }
calc def Pass :> Hand { return r = x; }
part def Car {
	attribute mass : Real = 2.0;
	attribute unset : Real;
	attribute handed = Pass(new Centroid(3.0, 4.0));
	attribute unused = if mass < 0.0 ? new Centroid(unset + 1.0, 1.0) else unset + 1.0;
	%s
}
part car : Car;
`
	owned := func(member string) ([]string, error) {
		fixture := loadExecutionFixture(t, strings.Replace(model, "%s", member, 1)+objectQueries)
		ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
		car, err := ctx.Instantiate(fixture.symbol(t, "car"))
		if err != nil {
			t.Fatalf("Instantiate: %v", err)
		}
		context := Context{
			Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model, Runtime: ctx,
			Roots: []Root{{Label: "car", Object: car}},
		}
		direct, err := Execute(fixture.program(t, "Direct"), context, Bindings{"root": {ObjectValue(car, "car")}}, Options{})
		if err != nil {
			return nil, err
		}
		return cellTexts(t, direct, 0), nil
	}
	if got, err := owned(""); err != nil || strings.Join(got, ",") != "handed" {
		t.Fatalf("owned names = %v, %v, want handed", got, err)
	}
	_, err := owned("attribute taken = if mass > 0.0 ? new Centroid(unset + 1.0, 1.0) else 1.0;")
	if err == nil || !strings.Contains(err.Error(), "no value for feature unset") {
		t.Fatalf("a taken constructor that cannot be read: %v, want it reported", err)
	}
}

// A structured attribute is materialized as an object of its own, so the object
// it holds is reached, populated and owned like a nested part.
func TestExecuteReachesStructuredAttributeObjects(t *testing.T) {
	fixture := loadExecutionFixture(t, `
attribute def Centroid { attribute x : Real = 1.0; attribute y : Real = 2.0; }
part def Wheel { attribute pressure : Integer default 30; }
part def Car {
	attribute center : Centroid;
	attribute mass : Real;
	part wheel : Wheel;
}
part car : Car;
calc def Points :> Query {
	Project(source = Objects(type = "Centroid"), properties = ("qualifiedName", "x", "y"))
}
`+objectQueries)
	ctx := runtime.NewContext(runtime.NewModel(fixture.model, fixture.resolver), runtime.DefaultMaxSteps)
	car, err := ctx.Instantiate(fixture.symbol(t, "car"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	context := Context{
		Index: fixture.index, Resolver: fixture.resolver, Model: fixture.model, Runtime: ctx,
		Roots: []Root{{Label: "car", Object: car}},
	}
	direct, err := Execute(fixture.program(t, "Direct"), context, Bindings{"root": {ObjectValue(car, "car")}}, Options{})
	if err != nil {
		t.Fatalf("execute Direct: %v", err)
	}
	if got := cellTexts(t, direct, 0); strings.Join(got, ",") != "center,wheel" {
		t.Fatalf("owned names = %v, want center,wheel", got)
	}
	points, err := Execute(fixture.program(t, "Points"), context, nil, Options{})
	if err != nil {
		t.Fatalf("execute Points: %v", err)
	}
	if got := cellTexts(t, points, 0); strings.Join(got, ",") != "car.center" {
		t.Fatalf("points = %v, want car.center", got)
	}
	if x, y := cellTexts(t, points, 1), cellTexts(t, points, 2); x[0] != "1.0" || y[0] != "2.0" {
		t.Fatalf("center = (%v, %v), want (1.0, 2.0)", x, y)
	}
}
