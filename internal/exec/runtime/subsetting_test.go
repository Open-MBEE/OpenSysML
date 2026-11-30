package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const redefinedCollectionModel = `
	package test {
		private import ScalarValues::Real;
		private import RealFunctions::*;
		part def Sub { attribute mass : Real; }
		part def System {
			part Subsystems : Sub[*];
			attribute totalmass : Real = sum(Subsystems.mass);
		}
		part def Sat :> System {
			part subsystems : Sub[*] :>> Subsystems;
		}
		part sat : Sat {
			part bus : Sub :> subsystems { attribute :>> mass = 4.0; }
			part sensor : Sub :> subsystems { attribute :>> mass = 3.0; }
		}
	}
`

// TestRedefinedCollectionReadsSubsetsUnderEitherName pins that a collection
// shared by a redefinition holds the parts subsetting it however it is reached:
// the subsetting parts name the redefining feature, not the name read here.
func TestRedefinedCollectionReadsSubsetsUnderEitherName(t *testing.T) {
	for _, first := range []string{"Subsystems", "subsystems"} {
		t.Run(first, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, redefinedCollectionModel))
			matches := idx.LookupQualified("test::sat")
			if len(matches) != 1 {
				t.Fatalf("test::sat: %d matching symbols, want 1", len(matches))
			}
			inst, err := ctx.Instantiate(matches[0])
			if err != nil {
				t.Fatalf("Instantiate: %v", err)
			}
			// Reading the redefined collection is what materializes the shared
			// feature value, so each name has to be the one read first in turn.
			for _, name := range []string{first, "Subsystems", "subsystems"} {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("GetFeatureValue(%s): %v", name, err)
				}
				if got := len(elementsOf(fv.HeldValue())); got != 2 {
					t.Fatalf("%s: %d elements, want 2", name, got)
				}
			}
			fv, err := inst.GetFeatureValue(ctx, "totalmass")
			if err != nil {
				t.Fatalf("GetFeatureValue(totalmass): %v", err)
			}
			if got := FormatTraceValue(fv.HeldValue()); got != "7.0" {
				t.Fatalf("totalmass = %s, want 7.0", got)
			}
		})
	}
}

// Redeclaring an inherited attribute under a new name keeps the value the
// redefined declaration wrote, and both names read it.
func TestRedefiningFeatureHoldsTheRedefinedDefault(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, `
		package test {
			private import ScalarValues::Real;
			part def Vehicle { attribute mass : Real = 1000.0; }
			part def Truck :> Vehicle { attribute grossMass :>> mass; }
			part truck : Truck;
		}
	`))
	matches := idx.LookupQualified("test::truck")
	if len(matches) != 1 {
		t.Fatalf("test::truck: %d matching symbols, want 1", len(matches))
	}
	inst, err := ctx.Instantiate(matches[0])
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	for _, name := range []string{"grossMass", "mass"} {
		fv, err := inst.GetFeatureValue(ctx, name)
		if err != nil {
			t.Fatalf("GetFeatureValue(%s): %v", name, err)
		}
		if got := FormatTraceValue(fv.HeldValue()); got != "1000.0" {
			t.Errorf("%s = %s, want 1000.0", name, got)
		}
	}
}

// A usage restating a redefinition writes the one feature it names, so the
// redefined name is not left holding the definition's default.
func TestRestatedRedefinitionWritesOneFeatureValue(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, `
		package test {
			private import ScalarValues::Real;
			part def Comp { attribute mass : Real = 0.0; }
			part def Sys :> Comp { attribute own :>> mass = 1.5; }
			part sat : Sys { attribute :>> own = 10.0; }
		}
	`))
	matches := idx.LookupQualified("test::sat")
	if len(matches) != 1 {
		t.Fatalf("test::sat: %d matching symbols, want 1", len(matches))
	}
	inst, err := ctx.Instantiate(matches[0])
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	for _, name := range []string{"own", "mass"} {
		fv, err := inst.GetFeatureValue(ctx, name)
		if err != nil {
			t.Fatalf("GetFeatureValue(%s): %v", name, err)
		}
		if got := FormatTraceValue(fv.HeldValue()); got != "10.0" {
			t.Errorf("%s = %s, want 10.0", name, got)
		}
	}
	if inst.FeatureValues["own"] != inst.FeatureValues["mass"] {
		t.Error("own and mass are separate feature values, want one shared feature value")
	}
}

// `:> ISQ::mass` specializes the library feature, so it contributes nothing to
// the object's own same-named `mass` collection.
func TestSubsettingIgnoresALibraryFeatureOfTheSameName(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `
		package test {
			private import SI::*;
			part def Component { attribute v : Real; }
			part def System {
				part mass : Component[*];
				attribute totalmass :> ISQ::mass = 4 [kg];
			}
			part sat : System;
		}
	`))
	matches := idx.LookupQualified("test::sat")
	if len(matches) != 1 {
		t.Fatalf("test::sat: %d matching symbols, want 1", len(matches))
	}
	inst, err := ctx.Instantiate(matches[0])
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	fv, err := inst.GetFeatureValue(ctx, "mass")
	if err != nil {
		t.Fatalf("GetFeatureValue(mass): %v", err)
	}
	if got := len(elementsOf(fv.HeldValue())); got != 0 {
		t.Errorf("mass holds %d elements, want 0", got)
	}
}

// defaultNullCollectionModel: collections written `default null` that members
// subset at the type, the usage, an inheriting and a redefining declaration.
const defaultNullCollectionModel = `
	package test {
		private import ScalarValues::*;
		private import SI::*;
		private import ISQ::*;
		private import NumericalFunctions::*;
		part def Massed {
			part subcomponents : Massed [*] default null;
			attribute mass :> ISQ::mass;
			attribute totalMass :> ISQ::mass = mass + sum(subcomponents.totalMass);
		}
		part def Leaf :> Massed { attribute :>> mass = 100 [kg]; }
		part def Heavy :> Leaf { attribute :>> mass = 500 [kg]; }
		part def Stack :> Massed {
			attribute :>> mass = 10 [kg];
			part a : Leaf :> subcomponents;
			part b : Leaf subsets subcomponents;
		}
		part def Stack3 :> Stack { part c : Leaf :> subcomponents; }
		part def StackR :> Stack { part :>> a : Heavy; }
		part def Tower :> Massed {
			attribute :>> mass = 1 [kg];
			part s : Stack :> subcomponents;
			part t : Stack3 :> subcomponents;
		}
		part def Alone :> Massed { attribute :>> mass = 7 [kg]; }
		part def Engine;
		part def Bound {
			part engines : Engine [*] = ();
			part engine : Engine :> engines;
		}
		part def Optional {
			part engine : Engine [0..1] default null;
			part main : Engine :> engine;
		}
		part def Crowded {
			part engine : Engine [0..1] default null;
			part pair : Engine [2] :> engine;
		}
		part def Rated {
			attribute rating : Integer default 5;
			attribute measured : Integer :> rating = 7;
			attribute limit : Integer default 9;
		}
		part def Plain;
		part def Scored { attribute score : Integer default 5; }
		part def Measuring :> Scored { attribute measured : Integer :> score = 7; }
		part def Gauged { attribute level : Integer default 5; attribute reading : Integer = 7; }
		part def Reporting :> Gauged { attribute :>> reading :> level; }
		part def Wheel;
		part def Mistyped {
			part engines : Engine [*] default null;
			part wheel : Wheel :> engines;
		}
		part def Sized {
			attribute size : Integer default 1;
			attribute exact : Real :> size = 2.5;
		}
		part leaf : Leaf;
		part stack : Stack;
		part stack3 : Stack3;
		part stackR : StackR;
		part tower : Tower;
		part alone : Alone;
		part usage : Massed {
			attribute :>> mass = 1 [kg];
			part p : Leaf :> subcomponents;
			part q : Leaf :> subcomponents;
		}
		part bound : Bound;
		part optional : Optional;
		part crowded : Crowded;
		part rated : Rated;
		part plain : Plain;
		part scored : Scored;
		part gauged : Gauged;
		part mistyped : Mistyped;
		part sized : Sized;
	}
`

// TestDefaultNullCollectionHoldsTheMembersSubsettingIt: `default null` is the
// value of a collection only where nothing populates it; the members subsetting
// it do, however the subsetting is declared, and a rollup over the collection
// reads them recursively.
func TestDefaultNullCollectionHoldsTheMembersSubsettingIt(t *testing.T) {
	cases := []struct {
		usage   string
		members []string
		total   string
	}{
		{"leaf", nil, "100 [kg]"},
		{"stack", []string{"a", "b"}, "210 [kg]"},
		{"stack3", []string{"a", "b", "c"}, "310 [kg]"},
		{"stackR", []string{"a", "b"}, "610 [kg]"},
		{"tower", []string{"s", "t"}, "521 [kg]"},
		{"alone", nil, "7 [kg]"},
		{"usage", []string{"p", "q"}, "201 [kg]"},
	}
	for _, tc := range cases {
		t.Run(tc.usage, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, defaultNullCollectionModel))
			inst := instantiateNamed(t, ctx, idx, "test::"+tc.usage)
			fv, err := inst.GetFeatureValue(ctx, "subcomponents")
			if err != nil {
				t.Fatalf("GetFeatureValue(subcomponents): %v", err)
			}
			members := elementsOf(fv.HeldValue())
			if len(members) != len(tc.members) {
				t.Fatalf("subcomponents = %s, want %d members", FormatValue(fv.HeldValue()), len(tc.members))
			}
			for _, name := range tc.members {
				member, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("GetFeatureValue(%s): %v", name, err)
				}
				if !slices.Contains(members, member.HeldValue()) {
					t.Errorf("subcomponents = %s, want it to hold %s = %s", FormatValue(fv.HeldValue()), name, FormatValue(member.HeldValue()))
				}
			}
			total, err := inst.GetFeatureValue(ctx, "totalMass")
			if err != nil {
				t.Fatalf("GetFeatureValue(totalMass): %v", err)
			}
			if got := FormatValue(total.HeldValue()); got != tc.total {
				t.Errorf("totalMass = %s, want %s", got, tc.total)
			}
		})
	}
}

// TestDefaultIsFallbackOnlyWhereWrittenDefault: a collection bound with `=`
// holds what the binding states whatever subsets it; a scalar `default null`
// yields to the one member subsetting it, and two members violate its
// multiplicity rather than being dropped. A constant scalar default stands
// against a subsetter stating another value, which each read reports
// (KerML 1.1 §7.4.11), while one nothing subsets is still folded.
func TestDefaultIsFallbackOnlyWhereWrittenDefault(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, defaultNullCollectionModel))

	bound := instantiateNamed(t, ctx, idx, "test::bound")
	fv, err := bound.GetFeatureValue(ctx, "engines")
	if err != nil {
		t.Fatalf("GetFeatureValue(engines): %v", err)
	}
	if len(elementsOf(fv.HeldValue())) != 0 {
		t.Errorf("engines = %s, want the bound empty sequence", FormatValue(fv.HeldValue()))
	}

	optional := instantiateNamed(t, ctx, idx, "test::optional")
	fv, err = optional.GetFeatureValue(ctx, "engine")
	if err != nil {
		t.Fatalf("GetFeatureValue(engine): %v", err)
	}
	main, err := optional.GetFeatureValue(ctx, "main")
	if err != nil {
		t.Fatalf("GetFeatureValue(main): %v", err)
	}
	if fv.HeldValue() != main.HeldValue() || fv.HeldValue().Kind != ValInstance {
		t.Errorf("engine = %s, want main = %s", FormatValue(fv.HeldValue()), FormatValue(main.HeldValue()))
	}

	crowded := instantiateNamed(t, ctx, idx, "test::crowded")
	if _, err := crowded.GetFeatureValue(ctx, "engine"); !errors.Is(err, ErrMultiplicityViolation) {
		t.Errorf("GetFeatureValue(engine) error = %v, want ErrMultiplicityViolation", err)
	}

	rated := instantiateNamed(t, ctx, idx, "test::rated")
	for _, name := range []string{"rating", "measured"} {
		_, err := rated.GetFeatureValue(ctx, name)
		if !errors.Is(err, ErrMultiplicityViolation) || !strings.Contains(err.Error(), "measured states a value that rating, stating another, does not hold") {
			t.Errorf("GetFeatureValue(%s) error = %v, want the multiplicity violation of measured against rating", name, err)
		}
	}
	fv, err = rated.GetFeatureValue(ctx, "limit")
	if err != nil {
		t.Fatalf("GetFeatureValue(limit): %v", err)
	}
	if got := FormatValue(fv.HeldValue()); got != "9" {
		t.Errorf("limit = %s, want 9", got)
	}
}

// TestClassifierSubsetterSupersedesAFoldedDefault: a classifier added to an object
// brings its subsetters with it, whether the constant default they subset comes
// along with it or was folded when the object was created, and whether the
// subsetter is a new feature or redefines one the object already has: the default
// stands, and the subsetter stating another value is reported on the feature's read.
func TestClassifierSubsetterSupersedesAFoldedDefault(t *testing.T) {
	cases := []struct{ usage, classifier, feature, subsetter string }{
		{"plain", "Rated", "rating", "measured"},
		{"scored", "Measuring", "score", "measured"},
		{"gauged", "Reporting", "level", "reading"},
	}
	for _, tc := range cases {
		t.Run(tc.usage, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, defaultNullCollectionModel))
			inst := instantiateNamed(t, ctx, idx, "test::"+tc.usage)
			if err := ctx.classify(inst, idx.LookupQualified("test::" + tc.classifier)[0]); err != nil {
				t.Fatalf("classify(%s): %v", tc.classifier, err)
			}
			want := tc.subsetter + " states a value that " + tc.feature + ", stating another, does not hold"
			for _, name := range []string{tc.feature, tc.subsetter} {
				_, err := inst.GetFeatureValue(ctx, name)
				if !errors.Is(err, ErrMultiplicityViolation) || !strings.Contains(err.Error(), want) {
					t.Errorf("GetFeatureValue(%s) after classifying as %s: %v, want the multiplicity violation: %s", name, tc.classifier, err, want)
				}
			}
		})
	}
}

// TestSubsetterContributionIsTypedByTheSubsettedFeature: what a subsetter
// contributes is judged by the subsetted feature's own type, and a refused
// contribution is reported on the feature's read and on the subsetter's.
func TestSubsetterContributionIsTypedByTheSubsettedFeature(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, defaultNullCollectionModel))
	inst := instantiateNamed(t, ctx, idx, "test::sized")
	if _, err := inst.GetFeatureValue(ctx, "size"); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("sized.GetFeatureValue(size) error = %v, want ErrTypeMismatch", err)
	}
	if _, err := inst.GetFeatureValue(ctx, "exact"); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("sized.GetFeatureValue(exact) error = %v, want ErrTypeMismatch", err)
	}
}

// TestSubsetterObjectHasTheSubsettedType: a subsetter typed by an unrelated definition
// holds objects of both types (KerML 1.0 §7.3.4.4), so the subsetted feature admits them.
func TestSubsetterObjectHasTheSubsettedType(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, defaultNullCollectionModel))
	inst := instantiateNamed(t, ctx, idx, "test::mistyped")
	fv, err := inst.GetFeatureValue(ctx, "engines")
	if err != nil {
		t.Fatalf("mistyped.GetFeatureValue(engines): %v", err)
	}
	if len(elementsOf(fv.HeldValue())) != 1 {
		t.Fatalf("mistyped.engines = %s, want the one wheel", FormatValue(fv.HeldValue()))
	}
	wheel, err := inst.GetFeatureValue(ctx, "wheel")
	if err != nil {
		t.Fatalf("mistyped.GetFeatureValue(wheel): %v", err)
	}
	if elementsOf(fv.HeldValue())[0] != wheel.HeldValue() {
		t.Errorf("mistyped.engines = %s, want the wheel %s", FormatValue(fv.HeldValue()), FormatValue(wheel.HeldValue()))
	}
}

// TestSubsettersAreFoundThroughEachClassifier: a classifier's subsetter of a feature the
// object carries from another type is found under the queried name, its redefinition
// alias and, for a classifier that also redefines the target, its own name; a name the
// type neither declares nor subsets has none.
func TestSubsettersAreFoundThroughEachClassifier(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `
		package test {
			private import ScalarValues::Real;
			part def Item { attribute mass : Real; }
			part def Bay { part items : Item[*]; }
			part def Loaded :> Bay { part crate : Item :> items { attribute :>> mass = 2.0; } }
			part def Renamed :> Bay {
				part cargo : Item[*] :>> items;
				part pallet : Item :> cargo { attribute :>> mass = 3.0; }
			}
			part bay : Bay;
		}
	`))
	loaded, renamed := lookupOne(t, idx, "test::Loaded"), lookupOne(t, idx, "test::Renamed")
	wants := map[string]struct {
		typ  *symbols.Symbol
		name string
		want string
	}{
		"inherited target":           {loaded, "items", "crate"},
		"redefined target":           {renamed, "items", "pallet"},
		"redefining name":            {renamed, "cargo", "pallet"},
		"name the type lacks":        {loaded, "cargo", ""},
		"the target is no subsetter": {renamed, "pallet", ""},
	}
	for label, tc := range wants {
		var got []string
		for _, feat := range ctx.SubsettingFeatures(nil, tc.typ, tc.name) {
			got = append(got, feat.Name)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%s: SubsettingFeatures(%s, %s) = %v, want %q", label, tc.typ.Name, tc.name, got, tc.want)
		}
	}
	bay := instantiateNamed(t, ctx, idx, "test::bay")
	for _, classifier := range []*symbols.Symbol{loaded, renamed} {
		if err := ctx.classify(bay, classifier); err != nil {
			t.Fatalf("classify(%s): %v", classifier.Name, err)
		}
	}
	var got []string
	for _, feat := range ctx.subsettingFeaturesOf(bay, "items") {
		got = append(got, feat.Name)
	}
	if strings.Join(got, ",") != "crate,pallet" {
		t.Errorf("subsetters of items through Bay, Loaded and Renamed = %v, want crate then pallet", got)
	}
	fv, err := bay.GetFeatureValue(ctx, "items")
	if err != nil {
		t.Fatalf("GetFeatureValue(items): %v", err)
	}
	if n := len(elementsOf(fv.HeldValue())); n != 2 {
		t.Errorf("items holds %d elements after classifying, want the two subsetters'", n)
	}
}

// A's `bar :>> foo` and B's `baz :>> bar` name one feature of an object typed
// `A, B`, so foo, bar and baz share one feature value, holding foo's default.
func TestOverlappingRedefinitionsOfConjoinedTypesShareOneValue(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, `
		package test {
			private import ScalarValues::Real;
			item def A0 { attribute foo : Real = 1.0; }
			item def A :> A0 { attribute bar :>> foo; }
			item def B0 { attribute bar : Real; }
			item def B :> B0 { attribute baz :>> bar; }
			part def Holder { item both : A, B [1]; }
			part holder : Holder;
		}
	`))
	matches := idx.LookupQualified("test::holder")
	if len(matches) != 1 {
		t.Fatalf("test::holder: %d matching symbols, want 1", len(matches))
	}
	holder, err := ctx.Instantiate(matches[0])
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	fv, err := holder.GetFeatureValue(ctx, "both")
	if err != nil {
		t.Fatalf("GetFeatureValue(both): %v", err)
	}
	id, _ := fv.HeldValue().Object()
	both, ok := ctx.Instance(id)
	if !ok {
		t.Fatalf("both = %s, want an object", FormatTraceValue(fv.HeldValue()))
	}
	for _, name := range []string{"foo", "bar", "baz"} {
		fv, err := both.GetFeatureValue(ctx, name)
		if err != nil {
			t.Fatalf("GetFeatureValue(%s): %v", name, err)
		}
		if got := FormatTraceValue(fv.HeldValue()); got != "1.0" {
			t.Errorf("both.%s = %s, want 1.0", name, got)
		}
		if both.FeatureValues[name] != both.FeatureValues["foo"] {
			t.Errorf("%s and foo are separate feature values, want one shared feature value", name)
		}
	}
}
