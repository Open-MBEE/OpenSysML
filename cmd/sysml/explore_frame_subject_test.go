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
		attribute n : Real = 1.0;
		part inner : Holder;
	}
	attribute perSecond : CoordinateFrame = base / s;
	part vehicle : Vehicle { :>> body = posed; :>> tr = posed.transformation; :>> comp = base / s; }
	part def Clock { attribute unit : DurationUnit = s; }
	part clock : Clock;
	part chained : Vehicle { :>> comp = base / clock.unit; }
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
	wantReport(t, explore("Refs::vehicle.body"), 0, "✓ explored Refs::F: 1 outcome", "complete (1 runs)")
	for subject, want := range map[string]string{
		"Refs::vehicle.comp": "sysml: comp of Refs::vehicle holds a value, not an object",
		"Refs::chained.comp": "sysml: comp of Refs::chained holds a value, not an object",
		"Refs::vehicle.n":    "sysml: n of Refs::vehicle holds a value, not an object",
	} {
		got := explore(subject)
		wantReport(t, got, 2, want)
		if strings.Contains(got.output(), "explored") {
			t.Errorf("%s: an exploration was reported:\n%s", subject, got.output())
		}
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
