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
	part indirect : Vehicle { :>> body = perSecond; }
	analysis def F { subject f : CoordinateFrame; return : Real = 1.0; }
	analysis def T { subject t : CoordinateTransformation; return : Real = 1.0; }
	analysis def K { subject h : Holder; return : Real = h.k; }
}`

// TestExploredFrameSubjectExitStatus checks how an explored analysis answers a subject
// path through a frame: the object it is read from, or a refusal with no outcome table
// where the declarations tell the frame is composed from no object.
func TestExploredFrameSubjectExitStatus(t *testing.T) {
	binary := buildCLI(t)
	explore := func(subject string) runOutcome {
		return check(t, binary, frameSubjectModel, "-schedule", "explore", "-analysis", "Refs::F "+subject)
	}
	wantReport(t, explore("Refs::vehicle.body"), 0, "✓ explored Refs::F: 1 outcome", "complete (1 runs)")
	for subject, want := range map[string]string{
		"Refs::vehicle.comp": "sysml: comp of Refs::vehicle holds a value, not an object",
		"Refs::vehicle.n":    "sysml: n of Refs::vehicle holds a value, not an object",
	} {
		got := explore(subject)
		wantReport(t, got, 2, want)
		if strings.Contains(got.output(), "explored") {
			t.Errorf("%s: an exploration was reported:\n%s", subject, got.output())
		}
	}
	wantReport(t, explore("Refs::indirect.body"), 1, "✗ explored Refs::F: 1 outcome (0 values, 1 error)",
		"error: body of Refs::indirect holds a value (perSecond [mm/s, mm/s, mm/s]), not an object")
}
