package repl

import (
	"strings"
	"testing"
)

// exploreFrameSubjectSource holds frames and a transformation in features of a part:
// one bound to a frame object, one declared in place, one composed from no object.
const exploreFrameSubjectSource = `package Refs {
	private import ScalarValues::*;
	private import SI::*;
	private import MeasurementReferences::*;
	private import SpatialItems::*;
	private import Collections::*;
	private import MeasurementRefCalculations::*;
	attribute base : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
	attribute posed : CartesianSpatial3dCoordinateFrame {
		:>> mRefs = (mm, mm, mm);
		:>> transformation : CoordinateFramePlacement {
			:>> source = base;
			:>> origin = (1, 2, 3)[base];
			:>> basisDirections = ((1, 0, 0)[base], (0, 1, 0)[base], (0, 0, 1)[base]);
		}
	}
	part def Holder { attribute k : Real = 2.0; }
	part def Vehicle {
		attribute body : CoordinateFrame;
		attribute own : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
		attribute tr : CoordinateTransformation;
		attribute comp : CoordinateFrame;
		attribute dflt : CoordinateFrame default = base / s;
		attribute wa : CoordinateFrame default := base / s;
		attribute many : CoordinateFrame[0..*] default = base / s;
		attribute opt : CoordinateFrame[0..1];
		attribute tensor : TensorMeasurementReference;
		attribute arr : Array;
		attribute dv : Base::DataValue;
		attribute vec : VectorMeasurementReference;
		attribute n : Real = 1.0;
		part inner : Holder;
	}
	attribute perSecond : CoordinateFrame = base / s;
	part def Composed { attribute fr : CoordinateFrame = base / s; attribute fd : CoordinateFrame default = base / s; }
	part restated : Composed {
		attribute :>> fr : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
		attribute :>> fd : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
	}
	part bare : Composed { attribute :>> fr; }
	part extra : Composed { attribute :>> fr { attribute k : Real = 1.0; } }
	part subsetChain : Vehicle { attribute m1 :> dflt default = base / s; attribute m2 :> m1 = posed; }
	part subsetNull : Vehicle { attribute m1 :> dflt default null; }
	part subsetNullChain : Vehicle { attribute m1 :> dflt default = base / s; attribute m2 :> m1 default null; }
	part subsetEmpty : Vehicle { attribute m1 :> dflt = (); }
	part def NullSubsetter :> Vehicle { attribute m1 : CoordinateFrame :> dflt default null; }
	part subsetNullRestated : NullSubsetter {
		attribute :>> m1 : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
	}
	part subsetNullBare : NullSubsetter { attribute :>> m1; }
	part subsetNullUnrelated : NullSubsetter { attribute :>> m1 { attribute k : Real = 1.0; } }
	part subsetNullAgain : NullSubsetter {
		attribute :>> m1 : CartesianSpatial3dCoordinateFrame = null { :>> mRefs = (mm, mm, mm); }
	}
	part subsetNullOver : Vehicle { attribute m1 :> dflt default null; attribute m2 :> m1 = posed; }
	part vehicle : Vehicle { :>> body = posed; :>> tr = posed.transformation; :>> comp = base / s; :>> tensor = posed; }
	part def Clock { attribute unit : DurationUnit = s; }
	part clock : Clock;
	part chained : Vehicle { :>> comp = base / clock.unit; }
	part subset : Vehicle { attribute mine :> dflt = posed; }
	part def Subsetting :> Vehicle { attribute mine :> dflt = posed; }
	part subsetDef : Subsetting;
	part subsetInitial : Vehicle { attribute mine :> wa = posed; }
	part subsetDefault : Vehicle { attribute mine :> dflt default = posed; }
	part subsetMany : Vehicle { attribute mine :> many = posed; }
	part subsetUnset : Vehicle { attribute mine :> dflt; }
	part subsetComposed : Vehicle { attribute mine :> dflt = base / s; }
	attribute def Pt { attribute x : Real = 1.0; }
	attribute pt : Pt;
	part general : Vehicle { :>> arr = posed; :>> dv = posed; }
	part structured : Vehicle { :>> dv = pt; }
	part scalar : Vehicle { :>> dv = 1.0; :>> vec = mm; }
	calc def id1 { in f : CoordinateFrame; return : CoordinateFrame = f; }
	calc def over { in f : CoordinateFrame; return : CoordinateFrame = f / s; }
	part product : Vehicle { :>> comp = 'CoordinateFrame*'(base, s); }
	part quotient : Vehicle { :>> comp = 'CoordinateFrame/'(base, s); }
	part called : Vehicle { :>> comp = id1(posed); }
	part chosen : Vehicle { :>> comp = if true ? posed else base / s; }
	part calculated : Vehicle { :>> comp = over(base); }
	part made : Vehicle { :>> comp = new CartesianSpatial3dCoordinateFrame(mRefs = (mm, mm, mm)); }
	part indirect : Vehicle { :>> body = perSecond; }
	attribute relayed : CoordinateFrame = perSecond;
	part twice : Vehicle { :>> body = relayed; }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
	analysis def D { subject d : Base::DataValue; return : Real = 1.0; }
	analysis def M { subject m : TensorMeasurementReference; return : Real = 1.0; }
	analysis def T { subject t : CoordinateTransformation; return : Real = 1.0; }
	analysis def K { subject h : Holder; return : Real = h.k; }
}`

// An exploration's subject path steps through a feature that may hold a frame or transformation
// to the object it is read from; a scalar or a composition is refused, the rest is the run's.
func TestExploredSubjectPathsStepThroughFrames(t *testing.T) {
	s := loadSource(t, exploreFrameSubjectSource)
	if err := s.SetSchedule(mustSchedule(t, "explore")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ analysis, subject, want string }{
		{"F", "Refs::vehicle.body", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::vehicle.own", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::vehicle.body.transformation.source", "✓ explored Refs::F: 1 outcome"},
		{"T", "Refs::vehicle.tr", "✓ explored Refs::T: 1 outcome"},
		{"T", "Refs::vehicle.body.transformation", "✓ explored Refs::T: 1 outcome"},
		{"K", "Refs::vehicle.inner", "✓ explored Refs::K: 1 outcome"},
		{"M", "Refs::vehicle.tensor", "✓ explored Refs::M: 1 outcome"},
		{"F", "Refs::subset.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetDef.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetInitial.wa", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetDefault.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetMany.many[1]", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetUnset.dflt", "dflt of Refs::subsetUnset holds a value, not an object"},
		{"F", "Refs::subsetComposed.dflt", "dflt of Refs::subsetComposed holds a value, not an object"},
		{"D", "Refs::general.arr", "✓ explored Refs::D: 1 outcome"},
		{"D", "Refs::general.dv", "✓ explored Refs::D: 1 outcome"},
		{"D", "Refs::structured.dv", "✓ explored Refs::D: 1 outcome"},
		{"F", "Refs::restated.fr", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::restated.fd", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetChain.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetNull.dflt", "dflt of Refs::subsetNull holds a value, not an object"},
		{"F", "Refs::subsetNullChain.dflt", "dflt of Refs::subsetNullChain holds a value, not an object"},
		{"F", "Refs::subsetEmpty.dflt", "dflt of Refs::subsetEmpty holds a value, not an object"},
		{"F", "Refs::subsetNullOver.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetNullRestated.dflt", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::subsetNullBare.dflt", "dflt of Refs::subsetNullBare holds a value, not an object"},
		{"F", "Refs::subsetNullUnrelated.dflt", "dflt of Refs::subsetNullUnrelated holds a value, not an object"},
		{"F", "Refs::subsetNullAgain.dflt", "dflt of Refs::subsetNullAgain holds a value, not an object"},
		{"F", "Refs::bare.fr", "fr of Refs::bare holds a value, not an object"},
		{"F", "Refs::extra.fr", "fr of Refs::extra holds a value, not an object"},
		{"D", "Refs::scalar.dv", "error: dv of Refs::scalar holds a value (1.0), not an object"},
		{"D", "Refs::vehicle.dv", "error: dv of Refs::vehicle holds a value (<unset>), not an object"},
		{"F", "Refs::scalar.vec", "error: vec of Refs::scalar holds a value (mm), not an object"},
		{"F", "Refs::vehicle.opt", "error: opt of Refs::vehicle holds no object"},
		{"F", "Refs::vehicle.body.dimensions", "error: dimensions of Refs::vehicle.body holds a value (3), not an object"},
		{"F", "Refs::vehicle.body.nope", "error: Refs::vehicle.body has no feature \"nope\""},
		{"F", "Refs::product.comp", "comp of Refs::product holds a value, not an object"},
		{"F", "Refs::quotient.comp", "comp of Refs::quotient holds a value, not an object"},
		{"F", "Refs::called.comp", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::chosen.comp", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::calculated.comp", "error: comp of Refs::calculated holds a value (comp [mm/s, mm/s, mm/s]), not an object"},
		{"F", "Refs::made.comp", "✓ explored Refs::F: 1 outcome"},
		{"F", "Refs::vehicle.comp", "comp of Refs::vehicle holds a value, not an object"},
		{"F", "Refs::chained.comp", "comp of Refs::chained holds a value, not an object"},
		{"F", "Refs::vehicle.dflt", "dflt of Refs::vehicle holds a value, not an object"},
		{"F", "Refs::indirect.body", "error: body of Refs::indirect holds a value (perSecond [mm/s, mm/s, mm/s]), not an object"},
		{"F", "Refs::twice.body", "error: body of Refs::twice holds a value (perSecond [mm/s, mm/s, mm/s]), not an object"},
		{"F", "Refs::vehicle.n", "n of Refs::vehicle holds a value, not an object"},
		{"F", "Refs::vehicle.own.nope", `Refs::vehicle.own has no feature "nope"`},
		{"F", "Refs::vehicle.own[2]", "own of Refs::vehicle holds one value and takes no index"},
	} {
		verdict := s.RunAnalysis("Refs::" + c.analysis + " " + c.subject)
		out := strings.Join(verdict.Lines, "\n")
		if !strings.Contains(out, c.want) {
			t.Errorf("%s on %s:\n%s\nwant %q", c.analysis, c.subject, out, c.want)
		}
		if passes := strings.HasPrefix(c.want, "✓"); passes != (verdict.Status == VerdictHolds) {
			t.Errorf("%s on %s: status = %v:\n%s", c.analysis, c.subject, verdict.Status, out)
		}
		if again := strings.Join(s.RunAnalysis("Refs::"+c.analysis+" "+c.subject).Lines, "\n"); again != out {
			t.Errorf("%s on %s: a second run answers differently:\n%s\nfirst:\n%s", c.analysis, c.subject, again, out)
		}
	}
}

// exploreFrameWorkspaceCalcSource replaces the library's MeasurementRefCalculations with
// a package whose quotient answers the frame it is given and whose product a composed one.
const exploreFrameWorkspaceCalcSource = `package MeasurementRefCalculations {
	private import MeasurementReferences::*;
	calc def 'CoordinateFrame/' { in f : CoordinateFrame; in k : ScalarValues::Real; return : CoordinateFrame = f; }
	calc def 'CoordinateFrame*' { in f : CoordinateFrame; in u : MeasurementUnit; return : CoordinateFrame = Refs::perSecond; }
}
package Refs {
	private import ScalarValues::*;
	private import SI::*;
	private import MeasurementReferences::*;
	private import SpatialItems::*;
	attribute base : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
	attribute perSecond : CoordinateFrame = base / s;
	part def Vehicle {
		attribute body : CoordinateFrame;
		attribute dflt : CoordinateFrame default = MeasurementRefCalculations::'CoordinateFrame/'(base, 2.0);
	}
	part vehicle : Vehicle { :>> body = MeasurementRefCalculations::'CoordinateFrame/'(base, 2.0); }
	part composed : Vehicle { :>> body = MeasurementRefCalculations::'CoordinateFrame*'(base, s); }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
}`

// Only the library's own frame calculations are compositions: a calculation the model
// declares under the same qualified name is a call like any other, its result the run's.
func TestExploredSubjectPathFollowsWorkspaceFrameCalculation(t *testing.T) {
	s := NewSession()
	for _, d := range s.Submit(exploreFrameWorkspaceCalcSource).Diagnostics {
		if d.Code != "library-root-name" {
			t.Fatalf("fixture has a diagnostic: %v", d)
		}
	}
	if err := s.SetSchedule(mustSchedule(t, "explore")); err != nil {
		t.Fatal(err)
	}
	for subject, want := range map[string]string{
		"Refs::vehicle.body":  "✓ explored Refs::F: 1 outcome",
		"Refs::vehicle.dflt":  "✓ explored Refs::F: 1 outcome",
		"Refs::composed.body": "error: body of Refs::composed holds a value (perSecond [mm/s, mm/s, mm/s]), not an object",
	} {
		verdict := s.RunAnalysis("Refs::F " + subject)
		out := strings.Join(verdict.Lines, "\n")
		if passes := strings.HasPrefix(want, "✓"); !strings.Contains(out, want) || passes != (verdict.Status == VerdictHolds) {
			t.Errorf("%s: status = %v:\n%s\nwant %q", subject, verdict.Status, out, want)
		}
	}
}
