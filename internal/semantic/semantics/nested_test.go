package semantics

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// buildModelWithStdlib resolves src against the standard-library index, so the
// features ImplicitSubsettings names resolve to real library elements.
func buildModelWithStdlib(t *testing.T, src string) (*Model, *symbols.Scope) {
	t.Helper()
	idx := stdlibIndex(t)
	name := "t.sysml"
	p := parser.New(source.New(name, []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx.AddDocument(name, root)
	r := resolve.New(idx)
	m := NewModel(r)
	r.ResolveDocument(name, root)
	return m, idx.DocumentRoot(name)
}

func buildModelWithStdlibNamedKind(t *testing.T, name string, kind source.Kind, src string) (*Model, *symbols.Scope) {
	t.Helper()
	idx := stdlibIndex(t)
	p := parser.New(source.New(name, []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx.AddDocumentWithKind(name, root, kind)
	r := resolve.New(idx)
	m := NewModel(r)
	r.SetModel(m)
	r.ResolveDocument(name, root)
	return m, idx.DocumentRoot(name)
}

// nestedSym resolves the symbol at a `::`-separated path under the root scope.
func nestedSym(t *testing.T, root *symbols.Scope, path string) *symbols.Symbol {
	t.Helper()
	var sym *symbols.Symbol
	scope := root
	for _, part := range splitPath(path) {
		s, ok := scope.LookupLocal(part)
		if !ok {
			t.Fatalf("symbol %q not found along %q", part, path)
		}
		sym = s
		scope = s.Scope
	}
	return sym
}

func splitPath(path string) []string {
	var out []string
	start := 0
	for i := 0; i < len(path); i++ {
		if path[i] == ':' {
			out = append(out, path[start:i])
			i++
			start = i + 1
		}
	}
	return append(out, path[start:])
}

func TestImplicitSubsettings(t *testing.T) {
	src := `package P {
		part def Wheel;
		part vehicle {
			part wheels : Wheel[4];
			ref part spare : Wheel;
			part def NestedDef;
			item cargo;
			port fuelIn;
			port def FuelPort { port inner; }
			port outer : FuelPort;
			action drive { action steer; }
			perform action cruise;
			state engineState { state idle; }
			exhibit state parked;
			calc compute { calc inner; }
			requirement r1 { requirement r2; constraint c; }
			constraint c0;
			interface link connect fuelIn to outer;
			occurrence trip;
			snapshot occurrence snap;
			variant part optional : Wheel;
			ref port tap;
			use case def Trip;
			include use case commute : Trip;
			part mounted references wheels;
		}
		connection def Hose { end port nozzle; }
		action def Step;
		state def Mode;
		flow def Fuel {
			end port supplier;
			include use case refill : vehicle::Trip;
			perform action fp : Step;
			exhibit state fe : Mode;
		}
		part def Tank { flow pump : Fuel { port gauge; perform action st : Step; } }
		part atTop;
	}`
	m, root := buildModelWithStdlib(t, src)

	cases := []struct {
		path string
		want string
	}{
		{"P::vehicle::wheels", "Items::Item::subparts"},
		{"P::vehicle::spare", ""}, // a reference subsets nothing implicitly
		{"P::atTop", ""},          // a package is no owner type
		{"P::vehicle::cargo", "Items::Item::subitems"},
		{"P::vehicle::fuelIn", "Parts::Part::ownedPorts"},
		{"P::vehicle::tap", "Parts::Part::ownedPorts"}, // checkPortUsageOwnedPortSpecialization reads no isComposite
		{"P::Hose::nozzle", "Parts::Part::ownedPorts"},
		// A flow is an action and no part (SysML 8.3.16.2), so its ports are no owned ports.
		{"P::Fuel::supplier", ""},
		{"P::Tank::pump::gauge", ""},
		// nor is what it includes, performs or exhibits a performed action or exhibited state of a part
		{"P::Fuel::refill", "Performances::Performance::enclosedPerformances"},
		{"P::Fuel::fp", "Performances::Performance::enclosedPerformances"},
		{"P::Fuel::fe", "Performances::Performance::enclosedPerformances"},
		{"P::Tank::pump::st", "Performances::Performance::enclosedPerformances"},
		{"P::vehicle::drive::steer", "Actions::Action::subactions"},
		{"P::vehicle::drive", "Parts::Part::ownedActions"},
		{"P::vehicle::cruise", "Parts::Part::performedActions"},
		{"P::vehicle::commute", "Parts::Part::performedActions"}, // an include is a perform (SysML 8.3.25.3)
		{"P::vehicle::mounted", "Items::Item::subparts"},         // `references` leaves a part composite
		{"P::vehicle::engineState::idle", "States::StateAction::exclusiveStates"},
		{"P::vehicle::engineState", "Parts::Part::ownedStates"},
		{"P::vehicle::parked", "Parts::Part::exhibitedStates"},
		{"P::vehicle::compute", "Parts::Part::ownedActions"},
		{"P::vehicle::compute::inner", "Calculations::Calculation::subcalculations"},
		{"P::vehicle::r1::r2", "Requirements::RequirementCheck::subrequirements"},
		{"P::vehicle::r1::c", "Occurrences::Occurrence::suboccurrences"},
		{"P::vehicle::c0", "Items::Item::checkedConstraints"},
		{"P::vehicle::link", "Items::Item::subparts"},
		{"P::vehicle::trip", "Occurrences::Occurrence::suboccurrences"},
		{"P::vehicle::snap", "Occurrences::Occurrence::snapshots Occurrences::Occurrence::suboccurrences"},
		{"P::vehicle::optional", ""}, // a variant subsets nothing implicitly
	}
	for _, tc := range cases {
		sym := nestedSym(t, root, tc.path)
		got := m.ImplicitSubsettings(sym)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("ImplicitSubsettings(%s) = %v, want none", tc.path, fqns(got))
			}
			continue
		}
		if strings.Join(fqns(got), " ") != tc.want {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [%s]", tc.path, fqns(got), tc.want)
		}
	}
}

func fqns(syms []*symbols.Symbol) []string {
	out := make([]string, 0, len(syms))
	for _, s := range syms {
		out = append(out, symbols.FQNOf(s))
	}
	return out
}

// TestImplicitSubsettingsPortInPort covers `Ports::Port::subports`: a composite
// port nested in a port subsets it.
func TestImplicitSubsettingsPortInPort(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		port def FuelPort { port inner; }
	}`)
	got := m.ImplicitSubsettings(nestedSym(t, root, "P::FuelPort::inner"))
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Ports::Port::subports" {
		t.Fatalf("ImplicitSubsettings(inner) = %v, want [Ports::Port::subports]", fqns(got))
	}
}

// TestImplicitSubsettingsParameters covers the `in item` parameter of an item:
// a parameter is not a subitem.
func TestImplicitSubsettingsParameters(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		action def Drive { in item fuel; }
	}`)
	got := m.ImplicitSubsettings(nestedSym(t, root, "P::Drive::fuel"))
	if len(got) != 0 {
		t.Fatalf("ImplicitSubsettings(fuel) = %v, want none for a parameter", fqns(got))
	}
}

// TestImplicitSubsettingsTimeslice covers the portion rule: a timeslice in an occurrence subsets its
// `timeSlices`, and its `suboccurrences` as a composite (checkOccurrenceUsageSuboccurrenceSpecialization).
func TestImplicitSubsettingsTimeslice(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		occurrence def Trip { timeslice occurrence mid; }
	}`)
	got := m.ImplicitSubsettings(nestedSym(t, root, "P::Trip::mid"))
	if want := "Occurrences::Occurrence::timeSlices Occurrences::Occurrence::suboccurrences"; strings.Join(fqns(got), " ") != want {
		t.Fatalf("ImplicitSubsettings(mid) = %v, want [%s]", fqns(got), want)
	}
}

// A portion subsets `snapshots` or `timeSlices` by its portionKind alone, whatever its kind, owner or
// compositeness (SysML 8.3.9 checkOccurrenceUsageSnapshotSpecialization and ...TimeSliceSpecialization).
func TestImplicitSubsettingsFollowPortionKind(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		occurrence def Trip {
			ref snapshot occurrence refSnap;
			ref timeslice occurrence refSlice;
			snapshot part shotPart;
		}
		part def Car {
			timeslice part driving;
			snapshot part parked;
			snapshot attribute stamp;
			part car { timeslice part leg { snapshot part inner; } }
		}
		snapshot part top : Car;
		part def Fleet { variation part choice : Car { variant snapshot part early; variant timeslice part late; } }
	}`)
	const snapshots, timeSlices = "Occurrences::Occurrence::snapshots", "Occurrences::Occurrence::timeSlices"
	for _, tc := range []struct{ path, want string }{
		{"P::Trip::refSnap", snapshots},
		{"P::Trip::refSlice", timeSlices},
		{"P::Trip::shotPart", snapshots + " Occurrences::Occurrence::suboccurrences"},
		{"P::Car::driving", "Items::Item::subparts " + timeSlices},
		{"P::Car::parked", "Items::Item::subparts " + snapshots},
		{"P::Car::car::leg", "Items::Item::subparts " + timeSlices},
		{"P::Car::car::leg::inner", "Items::Item::subparts " + snapshots},
		{"P::top", snapshots},
		{"P::Fleet::choice::early", snapshots},
		{"P::Fleet::choice::late", timeSlices},
		{"P::Car::stamp", ""}, // an attribute usage is no occurrence usage and has no portionKind
	} {
		if got := strings.Join(fqns(m.ImplicitSubsettings(nestedSym(t, root, tc.path))), " "); got != tc.want {
			t.Errorf("ImplicitSubsettings(%s) = [%s], want [%s]", tc.path, got, tc.want)
		}
	}
}

// TestReflectiveOwnedUsagesRejects covers the two shapes the derivation refuses:
// a suffix no metaclass bears, and `owned*` asked of a usage.
func TestReflectiveOwnedUsagesRejects(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		part def Vehicle { part wheel; }
		part car : Vehicle { part seat; }
	}`)
	def := nestedSym(t, root, "P::Vehicle")
	usage := nestedSym(t, root, "P::car")

	if _, ok := m.reflectiveOwnedUsages(usage, "nestedFoo"); ok {
		t.Errorf("nestedFoo derived, want unsupported")
	}
	if _, ok := m.reflectiveOwnedUsages(usage, "ownedPart"); ok {
		t.Errorf("ownedPart on a usage derived, want unsupported")
	}
	if _, ok := m.reflectiveOwnedUsages(def, "nestedPart"); ok {
		t.Errorf("nestedPart on a definition derived, want unsupported")
	}
	elems, ok := m.reflectiveOwnedUsages(usage, "nestedPart")
	if !ok || len(elems) != 1 || elems[0].Name != "seat" {
		t.Errorf("nestedPart on car = %v, %v, want [seat]", fqns(elems), ok)
	}
	elems, ok = m.reflectiveOwnedUsages(def, "ownedPart")
	if !ok || len(elems) != 1 || elems[0].Name != "wheel" {
		t.Errorf("ownedPart on Vehicle = %v, %v, want [wheel]", fqns(elems), ok)
	}
}

// A recorded (frozen-library) symbol declares no AST node, yet `owned*` still
// derives from it: the prefix is its recorded declaration kind.
func TestReflectiveOwnedUsagesOnARecordedDefinition(t *testing.T) {
	src := symbols.NewIndex()
	addTestDoc(t, src, "lib.sysml", `part def Vehicle { port p; part wheel; }
		package SysML { package Systems { part def PortUsage; part def PartUsage; } }`)
	rec, err := symbols.RecordScope(src.DocumentRoot("lib.sysml"), func(*symbols.Symbol) bool { return true }, func(sym *symbols.Symbol) symbols.LibraryFacts {
		return symbols.LibraryFacts{Node: symbols.NodeKindOf(sym.Decl)}
	})
	if err != nil {
		t.Fatalf("RecordScope: %v", err)
	}
	recorded, err := symbols.BuildRecorded(rec, "lib.sysml")
	if err != nil {
		t.Fatalf("BuildRecorded: %v", err)
	}
	idx := symbols.NewIndex()
	idx.AddRecordedDocument("lib.sysml", source.KindSysML, recorded, nil)
	res := resolve.New(idx)
	m := NewModel(res)
	res.SetModel(m)
	vehicle := sym(t, idx.DocumentRoot("lib.sysml"), "Vehicle")
	if !vehicle.Recorded() {
		t.Fatal("vehicle is not a recorded symbol")
	}

	elems, ok := m.reflectiveOwnedUsages(vehicle, "ownedPort")
	if !ok || len(elems) != 1 || elems[0].Name != "p" {
		t.Errorf("ownedPort on recorded Vehicle = %v, %v, want [p]", fqns(elems), ok)
	}
	elems, ok = m.reflectiveOwnedUsages(vehicle, "ownedPart")
	if !ok || len(elems) != 1 || elems[0].Name != "wheel" {
		t.Errorf("ownedPart on recorded Vehicle = %v, %v, want [wheel]", fqns(elems), ok)
	}
}

// `state idle` nested in `state running` is a SubstateMember — still a
// StateUsage the owner's `nested*` properties derive (SysML v2 §8.3), as a
// transition member is a TransitionUsage.
func TestReflectiveNestedUsagesOfMemberForms(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		state machine {
			state running { state idle; }
			transition t first running accept after 1 [SI::s] then running;
		}
	}`)
	running := nestedSym(t, root, "P::machine::running")

	elems, ok := m.reflectiveOwnedUsages(running, "nestedState")
	if !ok || len(elems) != 1 || elems[0].Name != "idle" {
		t.Errorf("nestedState on running = %v, %v, want [idle]", fqns(elems), ok)
	}
	elems, ok = m.reflectiveOwnedUsages(running, "nestedUsage")
	if !ok || len(elems) != 1 || elems[0].Name != "idle" {
		t.Errorf("nestedUsage on running = %v, %v, want [idle]", fqns(elems), ok)
	}

	machine := nestedSym(t, root, "P::machine")
	elems, ok = m.reflectiveOwnedUsages(machine, "nestedTransition")
	if !ok || len(elems) != 1 || elems[0].Name != "t" {
		t.Errorf("nestedTransition on machine = %v, %v, want [t]", fqns(elems), ok)
	}
}

// A view's `render` member is composite in both spellings (SysML 8.2.2.6.2 note 1), so under a
// view it subsets `subparts` (8.3.11 checkPartUsageSubpartSpecialization), under a rendering `subrenderings`.
func TestImplicitSubsettingsRenderRendering(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		rendering def AsTree;
		view v {
			render asTree;
			render rendering child : AsTree;
		}
	}`)

	got := m.ImplicitSubsettings(nestedSym(t, root, "P::v::child"))
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Items::Item::subparts" {
		t.Errorf("ImplicitSubsettings(child) = %v, want [Items::Item::subparts]", fqns(got))
	}
	got = m.ImplicitSubsettings(nestedSym(t, root, "P::v::asTree"))
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Items::Item::subparts" {
		t.Errorf("ImplicitSubsettings(asTree) = %v, want [Items::Item::subparts]", fqns(got))
	}
}

// A `ref step` is a reference, not a composite nested performance, so it must
// not enter the owner's `subperformances`; a composite `step` does. A behavior
// still encloses every step it owns (KerML checkStepEnclosedPerformanceSpecialization).
func TestImplicitSubsettingsRefStep(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		action outer {
			step inner;
			ref step borrowed;
		}
	}`)

	inner := nestedSym(t, root, "P::outer::inner")
	got := m.ImplicitSubsettings(inner)
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::subperformances" {
		t.Errorf("ImplicitSubsettings(inner) = %v, want [Performances::Performance::subperformances]", fqns(got))
	}
	borrowed := nestedSym(t, root, "P::outer::borrowed")
	got = m.ImplicitSubsettings(borrowed)
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::enclosedPerformances" {
		t.Errorf("ImplicitSubsettings(borrowed) = %v, want [Performances::Performance::enclosedPerformances] for a ref step", fqns(got))
	}
}

// A step a class owns is neither enclosed by a performance nor owned by an object: the owner is
// no behavior, step or structure, so only checkStepSpecialization holds of it (KerML 8.3.4.6.3
// checkStepEnclosedPerformanceSpecialization, checkStepOwnedPerformanceSpecialization).
func TestImplicitSubsettingsClassOwnedStep(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "steps.kerml", source.KindKerML, `package K {
		behavior Bh { step enc : Bh; }
		class C { composite step st : Bh; step loose : Bh; }
	}`)
	for _, name := range []string{"K::C::st", "K::C::loose"} {
		if got := m.ImplicitSubsettings(nestedSym(t, root, name)); len(got) != 0 {
			t.Errorf("ImplicitSubsettings(%s) = %v, want none for a step a class owns", name, fqns(got))
		}
	}
	got := m.ImplicitSubsettings(nestedSym(t, root, "K::Bh::enc"))
	if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::enclosedPerformances" {
		t.Errorf("ImplicitSubsettings(K::Bh::enc) = %v, want [Performances::Performance::enclosedPerformances]", fqns(got))
	}
}

// A state's `entry`, `do` and `exit` actions are perform action usages, so referential: the state
// encloses them, and none is its subaction or subperformance, the library's own included.
func TestImplicitSubsettingsStateActions(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		state def S {
			entry action en;
			do action during;
			exit action ex;
		}
	}`)
	subjects := map[string]*symbols.Symbol{}
	for _, name := range []string{"en", "during", "ex"} {
		subjects["P::S::"+name] = nestedSym(t, root, "P::S::"+name)
	}
	for _, name := range []string{"entryAction", "doAction", "exitAction"} {
		subjects["States::StateAction::"+name] = m.symbolByFQN("States::StateAction::" + name)
	}
	for name, sym := range subjects {
		got := m.ImplicitSubsettings(sym)
		if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::enclosedPerformances" {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [Performances::Performance::enclosedPerformances]", name, fqns(got))
		}
	}
}

// An accept in a state's `entry`, `do` or `exit` role is an accept action usage the state owns, not
// a perform action usage: it keeps the collection its role names.
func TestImplicitSubsettingsStateAccepts(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		attribute def Sig;
		state def S {
			entry accept Sig;
			do accept Sig;
			exit accept Sig;
		}
	}`)
	want := []string{
		"Performances::Performance::subperformances",
		"Actions::Action::acceptSubactions",
		"Performances::Performance::subperformances",
	}
	var got []string
	for _, member := range nestedSym(t, root, "P::S").Scope.Declarations() {
		if member.Kind == symbols.SymbolAcceptActionUsage {
			got = append(got, strings.Join(fqns(m.ImplicitSubsettings(member)), ","))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("implicit subsettings of the entry, do and exit accepts = %v, want %v", got, want)
	}
}

// A requirement's composite `assume`/`require` constraint — braced, typed, in the reference form,
// of a definition or a usage — subsets the collection its kind names; a `ref` or plain one does not.
func TestImplicitSubsettingsRequirementConstraints(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		private import ScalarValues::Integer;
		constraint def C;
		part def Vehicle { attribute fuelMass : Integer; }
		requirement def FuelRequirement {
			subject vehicle : Vehicle;
			assume constraint nonnegativeFuel { vehicle.fuelMass >= 0 }
			require constraint maxFuel { vehicle.fuelMass <= 2000 }
			require constraint typed : C;
			constraint plain : C;
			ref constraint borrowed : C;
		}
		requirement fullTank : FuelRequirement {
			assume constraint full { vehicle.fuelMass == 2000 }
			require constraint belowMax : C;
			assume typed;
			require plain;
		}
		verification case def Check {
			require constraint c1 : C;
		}
	}`)
	const assumptions, constraints = "Requirements::RequirementCheck::assumptions", "Requirements::RequirementCheck::constraints"
	cases := []struct {
		path string
		want string
	}{
		{"P::FuelRequirement::nonnegativeFuel", assumptions},
		{"P::FuelRequirement::maxFuel", constraints},
		{"P::FuelRequirement::typed", constraints},
		{"P::FuelRequirement::plain", "Occurrences::Occurrence::suboccurrences"},
		{"P::FuelRequirement::borrowed", ""},
		{"P::fullTank::full", assumptions},
		{"P::fullTank::belowMax", constraints},
		{"P::fullTank::typed", assumptions}, // the reference form, named by what it references
		{"P::fullTank::plain", constraints},
		{"P::Check::c1", ""}, // a case owns no RequirementConstraintMembership
	}
	for _, tc := range cases {
		sym := nestedSym(t, root, tc.path)
		got := m.ImplicitSubsettings(sym)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("ImplicitSubsettings(%s) = %v, want none", tc.path, fqns(got))
			}
			continue
		}
		if strings.Join(fqns(got), " ") != tc.want {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [%s]", tc.path, fqns(got), tc.want)
		}
	}
}

// An anonymous `assume`/`require` constraint is a shape feature under its positional name
// and subsets the collection its membership kind names (SysML v2 §8.3.20.4), as a named one.
func TestImplicitSubsettingsAnonymousRequirementConstraints(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		private import ScalarValues::Integer;
		part def Vehicle { attribute fuelMass : Integer; }
		requirement def FuelRequirement {
			subject vehicle : Vehicle;
			assume constraint { vehicle.fuelMass >= 0 }
			require constraint { vehicle.fuelMass <= 2000 }
			constraint { vehicle.fuelMass > -1 }
			part : Vehicle;
		}
		requirement fullTank : FuelRequirement {
			require constraint { vehicle.fuelMass > 0 }
			assume constraint full { vehicle.fuelMass == 2000 }
			assume constraint { vehicle.fuelMass == 2000 }
		}
		verification case def Check {
			require constraint { 1 > 0 }
		}
		requirement def Unnamed {
			require constraint { 1 > 0 }
		}
		requirement def Combined :> Unnamed, FuelRequirement;
	}`)
	const assumptions, constraints = "Requirements::RequirementCheck::assumptions", "Requirements::RequirementCheck::constraints"
	cases := []struct {
		owner, feature string
		want           string
	}{
		{"P::FuelRequirement", "P::FuelRequirement::@1", assumptions},
		{"P::FuelRequirement", "P::FuelRequirement::@2", constraints},
		{"P::FuelRequirement", "P::FuelRequirement::@3", "Occurrences::Occurrence::suboccurrences"},
		{"P::fullTank", "P::fullTank::@0", constraints},
		{"P::fullTank", "P::fullTank::@2", assumptions},
		{"P::fullTank", "P::FuelRequirement::@1", assumptions},
		{"P::fullTank", "P::FuelRequirement::@2", constraints},
		{"P::fullTank", "P::FuelRequirement::@3", "Occurrences::Occurrence::suboccurrences"},
		{"P::Check", "P::Check::@0", ""},
	}
	for _, tc := range cases {
		owner := nestedSym(t, root, tc.owner)
		var feat *ShapeFeature
		for _, f := range m.ShapeFeatures(owner) {
			if f.Name == tc.feature {
				feat = &f
				break
			}
		}
		if feat == nil {
			t.Errorf("ShapeFeatures(%s) lacks %s", tc.owner, tc.feature)
			continue
		}
		if !AnonymousShapeMember(feat.Symbol) || m.PositionalNameOf(feat.Symbol) != tc.feature {
			t.Errorf("%s: anonymous = %v, positional name = %q, want an anonymous member named %s",
				tc.feature, AnonymousShapeMember(feat.Symbol), m.PositionalNameOf(feat.Symbol), tc.feature)
		}
		got := m.ImplicitSubsettings(feat.Symbol)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("ImplicitSubsettings(%s) = %v, want none", tc.feature, fqns(got))
			}
			continue
		}
		if len(got) != 1 || symbols.FQNOf(got[0]) != tc.want {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [%s]", tc.feature, fqns(got), tc.want)
		}
	}
	for _, f := range m.ShapeFeatures(nestedSym(t, root, "P::FuelRequirement")) {
		if f.Name == "P::FuelRequirement::@4" {
			t.Errorf("ShapeFeatures(P::FuelRequirement) holds the anonymous part as %s", f.Name)
		}
	}
	// Shape order: an anonymous constraint sits where it is written, own before inherited and
	// the sources in order, even when a source declares no named feature at all.
	for _, tc := range []struct {
		owner string
		want  []string
	}{
		{"P::fullTank", []string{"P::fullTank::@0", "full", "P::fullTank::@2", "P::FuelRequirement::@1", "P::FuelRequirement::@2", "P::FuelRequirement::@3"}},
		{"P::Combined", []string{"P::Unnamed::@0", "P::FuelRequirement::@1", "P::FuelRequirement::@2", "P::FuelRequirement::@3"}},
	} {
		var names []string
		for _, f := range m.ShapeFeatures(nestedSym(t, root, tc.owner)) {
			if f.Symbol.Kind == symbols.SymbolConstraintUsage && strings.HasPrefix(symbols.FQNOf(f.Declared.Owner()), "P::") {
				names = append(names, f.Name)
			}
		}
		if strings.Join(names, " ") != strings.Join(tc.want, " ") {
			t.Errorf("ShapeFeatures(%s) constraints = %v, want %v", tc.owner, names, tc.want)
		}
	}
}

// ImplicitSubsettingCandidates answers the same for the declaration kinds alone.
func TestImplicitSubsettingCandidatesRequirementConstraint(t *testing.T) {
	owner := NestedOwner{Def: ast.DefRequirement, IsDef: true}
	cases := []struct {
		u     NestedUsage
		owner NestedOwner
		want  []string
	}{
		{NestedUsage{Kind: ast.UsageConstraint, Composite: true, RequirementConstraint: true, Assumed: true}, owner, []string{"Requirements::RequirementCheck::assumptions"}},
		{NestedUsage{Kind: ast.UsageConstraint, Composite: true, RequirementConstraint: true}, owner, []string{"Requirements::RequirementCheck::constraints"}},
		{NestedUsage{Kind: ast.UsageConstraint, Composite: true, RequirementConstraint: true}, NestedOwner{Usage: ast.UsageSatisfy}, []string{"Requirements::RequirementCheck::constraints"}},
		{NestedUsage{Kind: ast.UsageConstraint, RequirementConstraint: true}, owner, nil},
		{NestedUsage{Kind: ast.UsageConstraint, Composite: true, RequirementConstraint: true}, NestedOwner{Def: ast.DefVerificationCase, IsDef: true}, nil},
	}
	for _, tc := range cases {
		if got := ImplicitSubsettingCandidates(tc.u, tc.owner); !slices.Equal(got, tc.want) {
			t.Errorf("ImplicitSubsettingCandidates(%+v, %+v) = %v, want %v", tc.u, tc.owner, got, tc.want)
		}
	}
}

// An actor, stakeholder, framed concern and an objective's verified requirement subset their owner's
// role collections (SysML v2 §8.3.11.3, §8.3.21.4, §8.3.21.9 check*Specialization), on a definition or usage.
func TestImplicitSubsettingsRequirementRoles(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
		part def Person;
		concern def Safety;
		requirement def R {
			subject s : Person;
			actor driver : Person;
			stakeholder owner : Person;
			frame concern sf : Safety;
			concern plain : Safety;
			part spare : Person;
		}
		requirement r : R {
			actor passenger : Person;
			stakeholder regulator : Person;
			frame concern sf2 : Safety;
		}
		viewpoint def VP { stakeholder reviewer : Person; frame concern vc : Safety; }
		verification def VD { subject s : Person; actor tester : Person; objective { verify r; } }
		verification v : VD { actor observer : Person; objective { verify requirement vr : R; } }
		analysis def AD { actor analyst : Person; }
		use case def UC { actor user : Person; }
		case c { actor party : Person; }
	}`)
	const (
		reqActors    = "Requirements::RequirementCheck::actors"
		caseActors   = "Cases::Case::actors"
		stakeholders = "Requirements::RequirementCheck::stakeholders"
		concerns     = "Requirements::RequirementCheck::concerns"
	)
	cases := []struct {
		path string
		want string
	}{
		{"P::R::driver", reqActors},
		{"P::R::owner", stakeholders},
		{"P::R::sf", concerns},
		{"P::R::plain", "Requirements::RequirementCheck::subrequirements"},
		{"P::R::spare", "Occurrences::Occurrence::suboccurrences"}, // a requirement is no item: no subparts
		{"P::r::passenger", reqActors},
		{"P::r::regulator", stakeholders},
		{"P::r::sf2", concerns},
		{"P::VP::reviewer", stakeholders},
		{"P::VP::vc", concerns},
		{"P::VD::tester", caseActors},
		{"P::v::observer", caseActors},
		{"P::AD::analyst", caseActors},
		{"P::UC::user", caseActors},
		{"P::c::party", caseActors},
	}
	for _, tc := range cases {
		sym := nestedSym(t, root, tc.path)
		if got := m.ImplicitSubsettings(sym); len(got) != 1 || symbols.FQNOf(got[0]) != tc.want {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [%s]", tc.path, fqns(got), tc.want)
		}
	}
	// A plain nested requirement or concern and a framed concern are subrequirements (SysML v2 §7.21.2, §7.21.3).
	for path, want := range map[string]bool{
		"P::R::plain": true, "P::R::sf": true, "P::r::sf2": true, "P::VP::vc": true,
		"P::R::driver": false, "P::R::owner": false, "P::R::spare": false, "P::r": false,
	} {
		if got := m.IsSubrequirement(nestedSym(t, root, path)); got != want {
			t.Errorf("IsSubrequirement(%s) = %v, want %v", path, got, want)
		}
	}
	const verifications = "VerificationCases::VerificationCase::obj::requirementVerifications"
	for _, path := range []string{"P::VD", "P::v"} {
		for _, verified := range verifiedRequirementsOf(t, nestedSym(t, root, path)) {
			if got := m.ImplicitSubsettings(verified); len(got) != 1 || symbols.FQNOf(got[0]) != verifications {
				t.Errorf("ImplicitSubsettings(%s verify %s) = %v, want [%s]", path, verified.Name, fqns(got), verifications)
			}
		}
	}
}

// verifiedRequirementsOf is the `verify` members of the objective a case owns.
func verifiedRequirementsOf(t *testing.T, caseSym *symbols.Symbol) []*symbols.Symbol {
	t.Helper()
	var out []*symbols.Symbol
	for _, obj := range caseSym.Scope.AllMembers() {
		u, ok := obj.Decl.(*ast.Usage)
		if !ok || u.Kind != ast.UsageObjective || obj.Scope == nil {
			continue
		}
		for _, member := range obj.Scope.AllMembers() {
			if v, ok := member.Decl.(*ast.Usage); ok && v.IsVerifiedRequirement() {
				out = append(out, member)
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no verified requirement under its objective", caseSym.Name)
	}
	return out
}

// ImplicitSubsettingCandidates answers the role rules for the declaration kinds alone.
func TestImplicitSubsettingCandidatesRequirementRoles(t *testing.T) {
	requirement := NestedOwner{Def: ast.DefRequirement, IsDef: true}
	verification := NestedOwner{Usage: ast.UsageVerificationCase}
	objective := NestedOwner{Usage: ast.UsageObjective}
	cases := []struct {
		u     NestedUsage
		owner NestedOwner
		want  []string
	}{
		{NestedUsage{Kind: ast.UsageActor, Composite: true}, requirement, []string{"Requirements::RequirementCheck::actors"}},
		{NestedUsage{Kind: ast.UsageActor, Composite: true}, verification, []string{"Cases::Case::actors"}},
		{NestedUsage{Kind: ast.UsageStakeholder, Composite: true}, requirement, []string{"Requirements::RequirementCheck::stakeholders"}},
		{NestedUsage{Kind: ast.UsageFramedConcern, Composite: true}, requirement, []string{"Requirements::RequirementCheck::concerns"}},
		{NestedUsage{Kind: ast.UsageSatisfy, Composite: true, Verified: true}, objective, []string{"VerificationCases::VerificationCase::obj::requirementVerifications"}},
		{NestedUsage{Kind: ast.UsageSatisfy, Composite: true}, requirement, []string{"Requirements::RequirementCheck::subrequirements"}},
	}
	for _, tc := range cases {
		if got := ImplicitSubsettingCandidates(tc.u, tc.owner); !slices.Equal(got, tc.want) {
			t.Errorf("ImplicitSubsettingCandidates(%+v, %+v) = %v, want %v", tc.u, tc.owner, got, tc.want)
		}
	}
}

// A step encloses the steps it owns whatever types it: the constraint reads the owner's metaclass,
// and a step typed by a class conforms to no performance (KerML 8.3.4.6.3
// checkStepEnclosedPerformanceSpecialization).
func TestImplicitSubsettingsStepOwnedStepUnderClassTypedOwner(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "steps.kerml", source.KindKerML, `package K {
		behavior Bh;
		class C { step viaC : C { step in1 : Bh; } }
		behavior B2 { step viaC : C { step in1 : Bh; } }
	}`)
	for _, name := range []string{"K::C::viaC::in1", "K::B2::viaC::in1"} {
		got := m.ImplicitSubsettings(nestedSym(t, root, name))
		if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::enclosedPerformances" {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [Performances::Performance::enclosedPerformances]", name, fqns(got))
		}
	}
	if got := m.ImplicitSubsettings(nestedSym(t, root, "K::C::viaC")); len(got) != 0 {
		t.Errorf("ImplicitSubsettings(K::C::viaC) = %v, want none for a step a class owns", fqns(got))
	}
}

// A step is a performance whatever types it (KerML 8.3.4.6.3 checkStepSpecialization); its type's
// kind adds a base only where the step's own does not reach it (8.3.3.3.4).
func TestImpliedBaseFeaturesStepTypedByNonBehavior(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "steps.kerml", source.KindKerML, `package K {
		behavior Bh;
		struct S;
		class C {
			step st : Bh;
			step viaC : C;
			step two : C, Bh;
			composite step cs : S;
			feature f : C;
		}
		step top : C;
	}`)
	for name, want := range map[string][]string{
		"K::C::st":   {"Performances::performances"},
		"K::C::viaC": {"Performances::performances"},
		"K::C::two":  {"Performances::performances"},
		"K::top":     {"Performances::performances"},
		"K::C::cs":   {"Objects::objects", "Performances::performances"},
		"K::C::f":    {"Occurrences::occurrences"},
	} {
		got := fqns(m.ImpliedBaseFeatures(nestedSym(t, root, name)))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("ImpliedBaseFeatures(%s) = %v, want %v", name, got, want)
		}
	}
}

// A step typed by a structure encloses the steps it owns as any step does (KerML 8.3.4.6.3
// checkStepEnclosedPerformanceSpecialization); a structure that is no step does not.
func TestImplicitSubsettingsStepOwnedStepUnderStructTypedOwner(t *testing.T) {
	m, root := buildModelWithStdlibNamedKind(t, "steps.kerml", source.KindKerML, `package K {
		behavior Bh;
		struct S;
		behavior B { step vs : S { step x : Bh; composite step y : Bh; } }
		struct T { step ts : S { step x : Bh; } step loose : Bh; }
	}`)
	for _, name := range []string{"K::B::vs::x", "K::T::ts::x"} {
		got := m.ImplicitSubsettings(nestedSym(t, root, name))
		if len(got) != 1 || symbols.FQNOf(got[0]) != "Performances::Performance::enclosedPerformances" {
			t.Errorf("ImplicitSubsettings(%s) = %v, want [Performances::Performance::enclosedPerformances]", name, fqns(got))
		}
	}
	want := []string{"Objects::Object::ownedPerformances", "Performances::Performance::subperformances"}
	got := fqns(m.ImplicitSubsettings(nestedSym(t, root, "K::B::vs::y")))
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("ImplicitSubsettings(K::B::vs::y) = %v, want %v", got, want)
	}
	if got := m.ImplicitSubsettings(nestedSym(t, root, "K::T::loose")); len(got) != 0 {
		t.Errorf("ImplicitSubsettings(K::T::loose) = %v, want none for a referential step a structure owns", fqns(got))
	}
}
