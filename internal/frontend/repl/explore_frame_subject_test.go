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
		attribute tensor : TensorMeasurementReference;
		attribute n : Real = 1.0;
		part inner : Holder;
	}
	attribute perSecond : CoordinateFrame = base / s;
	part vehicle : Vehicle { :>> body = posed; :>> tr = posed.transformation; :>> comp = base / s; :>> tensor = posed; }
	part def Clock { attribute unit : DurationUnit = s; }
	part clock : Clock;
	part chained : Vehicle { :>> comp = base / clock.unit; }
	part subset : Vehicle { attribute mine :> dflt = posed; }
	part made : Vehicle { :>> comp = new CartesianSpatial3dCoordinateFrame(mRefs = (mm, mm, mm)); }
	part indirect : Vehicle { :>> body = perSecond; }
	attribute relayed : CoordinateFrame = perSecond;
	part twice : Vehicle { :>> body = relayed; }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
	analysis def M { subject m : TensorMeasurementReference; return : Real = 1.0; }
	analysis def T { subject t : CoordinateTransformation; return : Real = 1.0; }
	analysis def K { subject h : Holder; return : Real = h.k; }
}`

// An exploration's subject path steps through a frame or transformation feature to
// the object it is read from, as the walk of a held object does; a scalar is refused.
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
