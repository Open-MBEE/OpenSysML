package semantics_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// shapeModel indexes src over the bundled libraries.
func shapeModel(t *testing.T, src string) (*semantics.Model, *symbols.Index) {
	t.Helper()
	idx := libs.NewModelIndex()
	idx.AddDocument("<t>", parser.New(source.New("<t>", []byte(src))).ParseFile())
	idx.ExpandWildcardImports()
	return semantics.NewModel(resolve.New(idx)), idx
}

func symbolNames(syms []*symbols.Symbol) []string {
	out := make([]string, 0, len(syms))
	for _, s := range syms {
		out = append(out, s.Name)
	}
	return out
}

// The constructible features are the public features of the type (KerML 8.3.4.8.3):
// own then inherited, a calc holding its position, then the ones a library declares
// for every thing of the kind (`self`), a restated one (`subitems`) where it is restated.
func TestConstructibleFeaturesAreThePublicFeaturesInheritedIncluded(t *testing.T) {
	m, idx := shapeModel(t, `package T {
		private import ScalarValues::*;
		item def Base { attribute a : Integer; }
		item def Frame :> Base {
			attribute x : Integer;
			calc doubled { x * 2 }
			attribute y : String;
			item :>> subitems : Frame[0..*];
			private attribute hidden : Integer;
			protected attribute kept : Integer;
		}
		attribute def Size :> Integer;
		enum def Kinds { K1; K2; }
		attribute def Kind :> Kinds;
	}`)
	frame := dimensionSymbol(t, idx, "T::Frame")
	constructible := symbolNames(m.ConstructibleFeatures(frame))
	if got, want := constructible[:6], []string{"x", "doubled", "y", "subitems", "a", "self"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ConstructibleFeatures(Frame) starts %v, want %v", got, want)
	}
	for _, name := range []string{"hidden", "kept"} {
		if slices.Contains(constructible, name) {
			t.Errorf("ConstructibleFeatures(Frame) = %v, want no %s", constructible, name)
		}
	}
	if !slices.Contains(constructible, "isSolid") {
		t.Errorf("ConstructibleFeatures(Frame) = %v, want the public features Item declares", constructible)
	}
	for _, qn := range []string{"T::Size", "T::Kind"} {
		if got, want := symbolNames(m.ConstructibleFeatures(dimensionSymbol(t, idx, qn))), []string{"self"}; !reflect.DeepEqual(got, want) {
			t.Errorf("ConstructibleFeatures(%s) = %v, want %v", qn, got, want)
		}
	}
	rotation := dimensionSymbol(t, idx, "MeasurementReferences::Rotation")
	if got, want := symbolNames(m.ConstructibleFeatures(rotation)), []string{"axisDirection", "angle", "isIntrinsic", "self"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ConstructibleFeatures(Rotation) = %v, want %v", got, want)
	}
	var shape []string
	for _, f := range m.ShapeFeatures(frame) {
		shape = append(shape, f.Name)
	}
	if got, want := shape[:6], []string{"x", "y", "subitems", "hidden", "kept", "a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ShapeFeatures(Frame) starts %v, want %v", got, want)
	}
	if len(shape) == 6 {
		t.Errorf("ShapeFeatures(Frame) = %v, want the Item descriptors after the model's own", shape)
	}
}

// A feature redefined under another name, directly or through a chain, holds one
// position, that of its earliest declaration; every name of it binds that position.
func TestConstructibleFeaturesMergeRedefinitionsUnderOtherNames(t *testing.T) {
	m, idx := shapeModel(t, `package T {
		private import ScalarValues::*;
		item def Base { attribute a : Integer; attribute k : String; }
		item def Mid :> Base { attribute b redefines a; }
		item def Leaf :> Mid { attribute c redefines b; attribute z : Boolean; }
	}`)
	leaf := dimensionSymbol(t, idx, "T::Leaf")
	if got, want := symbolNames(m.ConstructibleFeatures(leaf))[:4], []string{"c", "z", "k", "self"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ConstructibleFeatures(Leaf) = %v, want %v", got, want)
	}
	c := m.ConstructibleFeatures(leaf)[0]
	for _, qn := range []string{"T::Leaf::c", "T::Mid::b", "T::Base::a"} {
		if got := m.ConstructibleFeatureFor(leaf, dimensionSymbol(t, idx, qn)); got != c {
			t.Errorf("ConstructibleFeatureFor(Leaf, %s) = %v, want c", qn, got)
		}
	}
	if got := m.ConstructibleFeatureFor(leaf, dimensionSymbol(t, idx, "T::Base::k")); got == nil || got.Name != "k" {
		t.Errorf("ConstructibleFeatureFor(Leaf, k) = %v, want k", got)
	}
	mid := dimensionSymbol(t, idx, "T::Mid")
	if got, want := symbolNames(m.ConstructibleFeatures(mid))[:3], []string{"b", "k", "self"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ConstructibleFeatures(Mid) = %v, want %v", got, want)
	}
}

// A feature's effective types come from the features it redefines or subsets
// when it declares none; the kind's base is FeatureTypes' fallback only.
func TestFeatureTypesFollowRedefinitionPastTheImplicitBase(t *testing.T) {
	m, idx := shapeModel(t, `package T {
		private import ScalarValues::*;
		part def Station;
		item def Report { item src : Station; attribute n : Integer; attribute text; }
		item def Sub :> Report { item :>> src; attribute :>> n; attribute :>> text; }
	}`)
	for _, c := range []struct{ qn, want string }{
		{"T::Sub::src", "Station"},
		{"T::Sub::n", "Integer"},
		{"T::Report::src", "Station"},
	} {
		sym := dimensionSymbol(t, idx, c.qn)
		if got := symbolNames(m.FeatureTypes(sym)); !reflect.DeepEqual(got, []string{c.want}) {
			t.Errorf("FeatureTypes(%s) = %v, want [%s]", c.qn, got, c.want)
		}
		if got := symbolNames(m.DeclaredFeatureTypes(sym)); !reflect.DeepEqual(got, []string{c.want}) {
			t.Errorf("DeclaredFeatureTypes(%s) = %v, want [%s]", c.qn, got, c.want)
		}
	}
	text := dimensionSymbol(t, idx, "T::Report::text")
	if got := symbolNames(m.FeatureTypes(text)); !reflect.DeepEqual(got, []string{"DataValue"}) {
		t.Errorf("FeatureTypes(text) = %v, want [DataValue]", got)
	}
	for _, qn := range []string{"T::Report::text", "T::Sub::text"} {
		if got := m.DeclaredFeatureTypes(dimensionSymbol(t, idx, qn)); len(got) != 0 {
			t.Errorf("DeclaredFeatureTypes(%s) = %v, want none", qn, symbolNames(got))
		}
	}
	if got, want := m.ScalarSymbol(semantics.PrimInteger), dimensionSymbol(t, idx, "ScalarValues::Integer"); got != want {
		t.Errorf("ScalarSymbol(Integer) = %v, want %v", got, want)
	}
	if got := m.ScalarSymbol(semantics.PrimUnknown); got != nil {
		t.Errorf("ScalarSymbol(unknown) = %v, want nil", got)
	}
}

// A library attribute definition is held as a value by specialization — a scalar, a
// TensorQuantityValue or a TensorMeasurementReference, so the scales and coordinate frames
// descending from VectorMeasurementReference stay values — and any other is a record.
func TestValueHeldIsDecidedBySpecialization(t *testing.T) {
	m, idx := shapeModel(t, `package T {
		private import ScalarValues::*;
		private import MeasurementReferences::*;
		attribute def Conv :> UnitConversion { attribute note : String; }
		attribute def Ref :> ScalarMeasurementReference;
		enum def Color { red; green; }
	}`)
	for _, c := range []struct {
		fqn  string
		want bool
	}{
		{"ScalarValues::Real", true},
		{"ScalarValues::Boolean", true},
		{"Quantities::TensorQuantityValue", true},
		{"Quantities::ScalarQuantityValue", true},
		{"ISQ::LengthValue", true},
		{"MeasurementReferences::TensorMeasurementReference", true},
		{"MeasurementReferences::ScalarMeasurementReference", true},
		{"MeasurementReferences::MeasurementUnit", true},
		{"MeasurementReferences::IntervalScale", true},
		{"MeasurementReferences::CoordinateFrame", true},
		{"Time::TimeScale", true},
		{"T::Ref", true},
		{"T::Color", true},
		{"MeasurementReferences::UnitConversion", false},
		{"MeasurementReferences::ConversionByPrefix", false},
		{"MeasurementReferences::UnitPrefix", false},
		{"Quantities::QuantityDimension", false},
		{"Quantities::QuantityPowerFactor", false},
		{"MeasurementReferences::UnitPowerFactor", false},
		{"MeasurementReferences::DefinitionalQuantityValue", false},
		{"MeasurementReferences::QuantityValueMapping", false},
		{"T::Conv", false},
	} {
		if got := m.ValueHeld(dimensionSymbol(t, idx, c.fqn)); got != c.want {
			t.Errorf("ValueHeld(%s) = %v, want %v", c.fqn, got, c.want)
		}
	}
	if m.ValueHeld(nil) {
		t.Error("ValueHeld(nil) = true, want false")
	}
}

// Of a value-held type's members, only those the value carries itself stay out of the
// shape (`num`, `mRef`, `mRefs`, a constraint); a stated (`isBound default false`,
// `mRefs = self`) or record-typed one (`unitConversion`) is the declaration's object's,
// and a model's restatement of a carried member states a value.
func TestHeldByValueKeepsTheValuesOwnMembersOutOfTheShape(t *testing.T) {
	m, idx := shapeModel(t, `package T {
		private import MeasurementReferences::*;
		attribute stressRef : TensorMeasurementReference {
			:>> mRefs = (SI::Pa, SI::Pa);
			:>> dimensions = (2);
		}
		attribute conv : ConversionByPrefix { :>> prefix = SI::kilo; :>> referenceUnit = SI::m; }
	}`)
	for _, c := range []struct {
		fqn  string
		want bool
	}{
		{"Quantities::TensorQuantityValue::num", true},
		{"Quantities::TensorQuantityValue::isBound", true},
		{"Quantities::TensorQuantityValue::mRef", true},
		{"MeasurementReferences::TensorMeasurementReference::mRefs", true},
		{"MeasurementReferences::TensorMeasurementReference::isBound", false},
		{"MeasurementReferences::ScalarMeasurementReference::mRefs", false},
		{"MeasurementReferences::ScalarMeasurementReference::quantityDimension", false},
		{"MeasurementReferences::MeasurementUnit::unitConversion", false},
		{"MeasurementReferences::MeasurementUnit::unitPowerFactors", false},
		{"MeasurementReferences::TensorMeasurementReference::definitionalQuantityValues", false},
		{"MeasurementReferences::UnitConversion::conversionFactor", false},
		{"MeasurementReferences::ConversionByPrefix::prefix", false},
		{"T::stressRef::mRefs", false},
		{"T::conv::prefix", false},
	} {
		sym := dimensionSymbol(t, idx, c.fqn)
		if got := m.HeldByValue(sym); got != c.want {
			t.Errorf("HeldByValue(%s) = %v, want %v", c.fqn, got, c.want)
		}
		if got := m.FrameFeature(sym); got != c.want {
			t.Errorf("FrameFeature(%s) = %v, want %v", c.fqn, got, c.want)
		}
	}
	for _, c := range []struct {
		fqn  string
		want bool
	}{
		{"Base::Anything::self", true},
		{"Base::DataValue::self", true},
		{"Clocks::Clock::thisClock", true},
		{"MeasurementReferences::ScalarMeasurementReference::mRefs", false},
		{"T::conv::prefix", false},
	} {
		if got := m.IsSelf(dimensionSymbol(t, idx, c.fqn)); got != c.want {
			t.Errorf("IsSelf(%s) = %v, want %v", c.fqn, got, c.want)
		}
	}
}
