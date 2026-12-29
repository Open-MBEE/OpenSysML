package main

import (
	"strings"
	"testing"
)

// frameSubjectModel holds frames in features of a part: one bound to a frame object,
// one composed where it is bound, one bound to a feature holding a composed frame.
const frameSubjectModel = `package Refs {
	private import ScalarValues::*;
	private import SI::*;
	private import MeasurementReferences::*;
	private import SpatialItems::*;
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
		attribute dv : Base::DataValue;
		attribute n : Real = 1.0;
		part inner : Holder;
	}
	attribute perSecond : CoordinateFrame = base / s;
	part def Composed { attribute fr : CoordinateFrame = base / s; }
	part restated : Composed { attribute :>> fr : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); } }
	part bare : Composed { attribute :>> fr; }
	part subsetChain : Vehicle { attribute m1 :> dflt default = base / s; attribute m2 :> m1 = posed; }
	part subsetNull : Vehicle { attribute m1 :> dflt default = base / s; attribute m2 :> m1 default null; }
	part subsetNullOver : Vehicle { attribute m1 :> dflt default null; attribute m2 :> m1 = posed; }
	part def NullSubsetter :> Vehicle { attribute m1 : CoordinateFrame :> dflt default null; }
	part subsetNullUnrelated : NullSubsetter { attribute :>> m1 { attribute k : Real = 1.0; } }
	part subsetNullAgain : NullSubsetter {
		attribute :>> m1 : CartesianSpatial3dCoordinateFrame = null { :>> mRefs = (mm, mm, mm); }
	}
	part subsetNullRestated : NullSubsetter {
		attribute :>> m1 : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
	}
	part vehicle : Vehicle { :>> body = posed; :>> tr = posed.transformation; :>> comp = base / s; }
	part def Clock { attribute unit : DurationUnit = s; }
	part clock : Clock;
	part chained : Vehicle { :>> comp = base / clock.unit; }
	part product : Vehicle { :>> comp = 'CoordinateFrame*'(base, s); }
	part scalar : Vehicle { :>> dv = 1.0; }
	action def Tick { first start; then action a; then done; }
	part indirect : Vehicle { :>> body = perSecond; }
	attribute relayed : CoordinateFrame = perSecond;
	part twice : Vehicle { :>> body = relayed; }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
	analysis def T { subject t : CoordinateTransformation; return : Real = 1.0; }
	analysis def K { subject h : Holder; return : Real = h.k; }
}`

// An explored analysis answers a subject path through a frame with the object it is
// read from, or refuses with no outcome table a frame its declaration composes.
func TestExploredFrameSubjectExitStatus(t *testing.T) {
	binary := buildCLI(t)
	explore := func(subject string) runOutcome {
		return check(t, binary, frameSubjectModel, "-schedule", "explore", "-analysis", "Refs::F "+subject)
	}
	// A frame the feature's own body restates, or a subsetter of a subsetter supplies, stands
	// in place of the composition the declaration inherits, and is the object the path follows.
	explored := []string{"Refs::vehicle.body", "Refs::restated.fr", "Refs::subsetChain.dflt", "Refs::subsetNullOver.dflt",
		"Refs::subsetNullRestated.dflt"}
	for _, subject := range explored {
		wantReport(t, explore(subject), 0, "✓ explored Refs::F: 1 outcome", "complete (1 runs)")
	}
	for subject, want := range map[string]string{
		"Refs::vehicle.comp":             "sysml: comp of Refs::vehicle holds a value, not an object",
		"Refs::chained.comp":             "sysml: comp of Refs::chained holds a value, not an object",
		"Refs::product.comp":             "sysml: comp of Refs::product holds a value, not an object",
		"Refs::bare.fr":                  "sysml: fr of Refs::bare holds a value, not an object",
		"Refs::subsetNull.dflt":          "sysml: dflt of Refs::subsetNull holds a value, not an object",
		"Refs::subsetNullUnrelated.dflt": "sysml: dflt of Refs::subsetNullUnrelated holds a value, not an object",
		"Refs::subsetNullAgain.dflt":     "sysml: dflt of Refs::subsetNullAgain holds a value, not an object",
		"Refs::vehicle.n":                "sysml: n of Refs::vehicle holds a value, not an object",
	} {
		got := explore(subject)
		wantReport(t, got, 2, want)
		if strings.Contains(got.output(), "explored") {
			t.Errorf("%s: an exploration was reported:\n%s", subject, got.output())
		}
	}
	// What a bound feature holds is the run's to tell: a value in a feature of a general
	// type, an unset one, or a member the frame bound there lacks is a failing outcome.
	for subject, want := range map[string]string{
		"Refs::scalar.dv":         "error: dv of Refs::scalar holds a value (1.0), not an object",
		"Refs::vehicle.dv":        "error: dv of Refs::vehicle holds a value (<unset>), not an object",
		"Refs::vehicle.body.nope": `error: Refs::vehicle.body has no feature "nope"`,
	} {
		wantReport(t, explore(subject), 1, "✗ explored Refs::F: 1 outcome (0 values, 1 error)", want)
	}
	// A frame composed behind a bound feature, at any depth, is told by the run alone:
	// a failing outcome, the same on each run and under each budget of the exploration.
	for _, subject := range []string{"Refs::indirect.body", "Refs::twice.body"} {
		first := explore(subject)
		wantReport(t, first, 1, "✗ explored Refs::F: 1 outcome (0 values, 1 error), 1 of 1 linearization failing",
			"error: body of "+strings.TrimSuffix(subject, ".body")+" holds a value (perSecond [mm/s, mm/s, mm/s]), not an object",
			"complete (1 runs)")
		for _, schedule := range []string{"explore", "explore:runs=8", "explore:depth=8"} {
			got := check(t, binary, frameSubjectModel, "-schedule", schedule, "-analysis", "Refs::F "+subject)
			if got.status != first.status || got.output() != first.output() {
				t.Errorf("%s under -schedule %s: exit %d\n%s\nfirst run: exit %d\n%s", subject, schedule, got.status, got.output(), first.status, first.output())
			}
		}
	}
	// Beside other explorations in one command, the failing one changes none of
	// their reports: each reads as it does in the command without it.
	others := []string{"-analysis", "Refs::F Refs::vehicle.body", "-analysis", "Refs::K Refs::vehicle.inner"}
	without := check(t, binary, frameSubjectModel, append([]string{"-schedule", "explore"}, others...)...)
	wantReport(t, without, 0, "✓ explored Refs::F: 1 outcome", "✓ explored Refs::K: 1 outcome")
	with := check(t, binary, frameSubjectModel, "-schedule", "explore", others[0], others[1],
		"-analysis", "Refs::F Refs::indirect.body", others[2], others[3])
	wantReport(t, with, 1, "✗ explored Refs::F: 1 outcome (0 values, 1 error)")
	failing := explore("Refs::indirect.body").output()
	if at := strings.Index(failing, "✗ explored"); at < 0 {
		t.Fatalf("the failing exploration reports no verdict:\n%s", failing)
	} else if rest := strings.Replace(with.output(), failing[at:], "", 1); rest != without.output() {
		t.Errorf("the other explorations report differently beside the failing one:\n%s\nwithout it:\n%s", rest, without.output())
	}
}

// frameWorkspaceCalcModel replaces the library's MeasurementRefCalculations with a
// package whose quotient answers the frame it is given and whose product a composed one.
const frameWorkspaceCalcModel = `package MeasurementRefCalculations {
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
	part def Vehicle { attribute body : CoordinateFrame; }
	part vehicle : Vehicle { :>> body = MeasurementRefCalculations::'CoordinateFrame/'(base, 2.0); }
	part composed : Vehicle { :>> body = MeasurementRefCalculations::'CoordinateFrame*'(base, s); }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
}`

// A calculation the model declares under the name of a library frame calculation is a call
// like any other: the frame it returns is followed, a composed one is the run's failure.
func TestExploredFrameSubjectWorkspaceCalculation(t *testing.T) {
	binary := buildCLI(t)
	explore := func(subject string) runOutcome {
		return check(t, binary, frameWorkspaceCalcModel, "-schedule", "explore", "-analysis", "Refs::F "+subject)
	}
	wantReport(t, explore("Refs::vehicle.body"), 0, "✓ explored Refs::F: 1 outcome", "complete (1 runs)")
	wantReport(t, explore("Refs::composed.body"), 1, "✗ explored Refs::F: 1 outcome (0 values, 1 error)",
		"error: body of Refs::composed holds a value (perSecond [mm/s, mm/s, mm/s]), not an object")
}

// A performer path through a frame runs the behavior on the frame under each engine;
// one through a composed frame is each run's failure, and the SMT engine's refusal.
func TestFramePerformerExitStatus(t *testing.T) {
	binary := buildCLI(t)
	perform := func(performer string, flags ...string) runOutcome {
		return check(t, binary, frameSubjectModel, append(flags, "-action", "Refs::Tick "+performer)...)
	}
	const held = "body of Refs::indirect holds a value (perSecond [mm/s, mm/s, mm/s]), not an object"
	wantReport(t, perform("Refs::vehicle.body", "-schedule", "explore"), 0, "✓ explored Refs::Tick: 1 outcome")
	wantReport(t, perform("Refs::vehicle.body", "-engine", "check"), 0, "✓ Action Refs::Tick: no violation, exhaustive")
	wantReport(t, perform("Refs::vehicle.body", "-engine", "smt"), 0, "✓ Action Refs::Tick: no deadlock or failure")
	wantReport(t, perform("Refs::vehicle.body", "-runs", "3", "-seed", "1"), 0, "runs Refs::Tick — 3 run(s), seed 1")
	wantReport(t, perform("Refs::indirect.body", "-schedule", "explore"), 1, "✗ explored Refs::Tick: 1 outcome (0 values, 1 error)", "error: "+held)
	wantReport(t, perform("Refs::indirect.body", "-engine", "check"), 1, "violation: failure after 0 moves: "+held, "standing: violated")
	wantReport(t, perform("Refs::indirect.body", "-engine", "smt"), 2, "sysml: "+held, "standing: not covered")
	wantReport(t, perform("Refs::indirect.body", "-runs", "3", "-seed", "1"), 1, "error 1: "+held, "error 2: "+held, "error 3: "+held)
	for _, flags := range [][]string{{"-schedule", "explore"}, {"-engine", "check"}, {"-engine", "smt"}, {"-runs", "3", "-seed", "1"}} {
		got := perform("Refs::vehicle.comp", flags...)
		wantReport(t, got, 2, "sysml: comp of Refs::vehicle holds a value, not an object")
	}
}
