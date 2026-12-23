package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
)

func noteSerials(ctx *Context) []int64 {
	var out []int64
	for _, n := range ctx.run.notes {
		if c, ok := n.(ChoicePoint); ok {
			out = append(out, c.serial)
		}
	}
	return out
}

// Two contexts number their choice points apart: what one classifies leaves the
// serials of the other as a run alone would draw them.
func TestChoiceSerialsAreNumberedPerContext(t *testing.T) {
	const model = `package test { item def A; }`
	first, _ := libraryShapeContext(t, model)
	second, _ := libraryShapeContext(t, model)
	choice := ChoicePoint{Kind: ChoiceDueOrder, Alternatives: []string{"a", "b"}}
	for i := 0; i < 3; i++ {
		first.note(choice)
		second.note(choice)
		second.note(choice)
	}
	for name, ctx := range map[string]*Context{"first": first, "second": second} {
		got := noteSerials(ctx)
		for i, serial := range got {
			if serial != int64(i+1) {
				t.Fatalf("%s context drew serials %v, want 1..%d", name, got, len(got))
			}
		}
	}
	if len(noteSerials(first)) != 3 || len(noteSerials(second)) != 6 {
		t.Fatalf("contexts kept %d and %d choice points, want 3 and 6", len(noteSerials(first)), len(noteSerials(second)))
	}
}

// A reader's notes are its seeding context's, so the two draw from one sequence:
// no choice point either makes shares a serial with one of the other's.
func TestChoiceSerialsAreSharedWithASeededReader(t *testing.T) {
	held, _ := libraryShapeContext(t, `package test { item def A; }`)
	reader := NewDeclaredReaderIn(held)
	choice := ChoicePoint{Kind: ChoiceDueOrder, Alternatives: []string{"a", "b"}}
	held.note(choice)
	reader.ctx.note(choice)
	held.note(choice)
	got := noteSerials(held)
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("the seeding context reports serials %v, want [1 2 3]", got)
	}
}

// A context a held image is materialized into draws no serial the image's
// runs already stand on.
func TestChoiceSerialsContinueAboveAMaterializedImage(t *testing.T) {
	_, ctx, bulb := lampBulb(t)
	choice := ChoicePoint{Kind: ChoiceDueOrder, Alternatives: []string{"a", "b"}}
	for i := 0; i < 3; i++ {
		ctx.note(choice)
	}
	want := ctx.choiceSerials.last.Load() + 1
	dst := imageInto(t, ctx, bulb)
	dst.note(choice)
	got := noteSerials(dst)
	if len(got) == 0 || got[len(got)-1] != want {
		t.Fatalf("the materialized context drew serials %v, want the last to be %d", got, want)
	}
}

// Materializing signal payloads outside statement execution must not accumulate
// entries in writtenFeatures across repeated deliveries.
func TestWrittenFeaturesNotAccumulatedBySignalMaterialization(t *testing.T) {
	const model = `
package test {
  private import ScalarValues::*;
  attribute def Sig {
    attribute a : Integer;
  }
}
`
	ctx, idx := libraryShapeContext(t, model)
	matches := idx.LookupQualified("test::Sig")
	if len(matches) != 1 {
		t.Fatalf("LookupQualified(test::Sig) returned %d matches, want 1", len(matches))
	}
	msg := Message{
		SignalType: "test::Sig",
		Signal:     matches[0],
		Payload:    map[string]Value{"a": integerValue(4)},
	}
	for i := 0; i < 200; i++ {
		if _, err := ctx.materializeMessage(msg); err != nil {
			t.Fatalf("materializeMessage #%d failed: %v", i, err)
		}
	}
	if len(ctx.writtenFeatures) != 0 {
		t.Fatalf("writtenFeatures retained %d entries after signal materialization, want 0", len(ctx.writtenFeatures))
	}
}

func TestOrderCyclicCalcOutputsReturnTypedError(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "direct_dotted",
			src: `package P {
	private import ScalarValues::*;
	action def Run {
		attribute shared : Integer := 1;
		calc measure {
			out reading : Integer = measure.reading;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then step;
		first f then bump;
		action step { assign y := measure.reading; }
		action bump { assign shared := 2; }
		join j;
		first step then j;
		first bump then j;
		first j then done;
	}
}`,
		},
		{
			name: "direct_qualified",
			src: `package P {
	private import ScalarValues::*;
	action def Run {
		attribute shared : Integer := 1;
		calc measure {
			out reading : Integer = measure::reading;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then step;
		first f then bump;
		action step { assign y := measure::reading; }
		action bump { assign shared := 2; }
		join j;
		first step then j;
		first bump then j;
		first j then done;
	}
}`,
		},
		{
			name: "mutual_dotted",
			src: `package P {
	private import ScalarValues::*;
	action def Run {
		attribute shared : Integer := 1;
		calc a {
			out reading : Integer = b.reading;
			return : Integer = 7;
		}
		calc b {
			out reading : Integer = a.reading;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then step;
		first f then bump;
		action step { assign y := a.reading; }
		action bump { assign shared := 2; }
		join j;
		first step then j;
		first bump then j;
		first j then done;
	}
}`,
		},
		{
			name: "mutual_qualified",
			src: `package P {
	private import ScalarValues::*;
	action def Run {
		attribute shared : Integer := 1;
		calc a {
			out reading : Integer = b::reading;
			return : Integer = 7;
		}
		calc b {
			out reading : Integer = a::reading;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then step;
		first f then bump;
		action step { assign y := a::reading; }
		action bump { assign shared := 2; }
		join j;
		first step then j;
		first bump then j;
		first j then done;
	}
}`,
		},
		{
			name: "bare_self_reference",
			src: `package P {
	private import ScalarValues::*;
	action def Run {
		attribute shared : Integer := 1;
		calc measure {
			out reading : Integer = reading;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then step;
		first f then bump;
		action step { assign y := measure.reading; }
		action bump { assign shared := 2; }
		join j;
		first step then j;
		first bump then j;
		first j then done;
	}
}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, idx := libraryShapeContext(t, tc.src)
			matches := idx.LookupQualified("P::Run")
			if len(matches) != 1 {
				t.Fatalf("LookupQualified(P::Run) returned %d matches, want 1", len(matches))
			}
			_, err := ctx.ExecuteAction(matches[0])
			if !errors.Is(err, errCyclicOutput) {
				t.Fatalf("%s: ExecuteAction err = %v, want errors.Is(_, errCyclicOutput)", tc.name, err)
			}
		})
	}
}

func TestOrderPartOwnedRedefinitionOnSpecializingHost(t *testing.T) {
	for _, tc := range []struct {
		name string
		expr string
	}{
		{name: "dotted_output", expr: "child.measure.reading"},
		{name: "bare_calc", expr: "child.measure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
	private import ScalarValues::*;
	part def Base {
		attribute x : Integer := 0;
		calc measure {
			out reading : Integer = 7;
			return : Integer = 7;
		}
	}
	part def Child :> Base {
		calc :>> measure {
			out reading : Integer = x;
			return : Integer = x;
		}
	}
	action def Host :> Base {
		part child : Child;
		out y : Integer;
		fork f;
		first start then f;
		first f then w1;
		first f then w2;
		action w1 { assign child.x := 1; }
		action w2 { assign child.x := 2; }
		join j;
		first w1 then j;
		first w2 then j;
		first j then r;
		action r { assign y := ` + tc.expr + `; }
		first r then done;
	}
}`
			ctx, idx := libraryShapeContext(t, src)
			matches := idx.LookupQualified("P::Host")
			if len(matches) != 1 {
				t.Fatalf("LookupQualified(P::Host) returned %d matches, want 1", len(matches))
			}
			if _, err := ctx.ExecuteAction(matches[0]); err != nil {
				t.Fatalf("ExecuteAction: %v", err)
			}
			if got := ctx.OrderDependent("y"); got == 0 {
				t.Fatalf("%s: OrderDependent(y) = 0, want > 0", tc.name)
			}
		})
	}
}

func TestOrderCalcChainTailDistinctPartOvermark(t *testing.T) {
	for _, form := range []struct {
		name string
		expr string
	}{
		{name: "qualified", expr: "Host::measure.target.level"},
		{name: "unqualified", expr: "measure.target.level"},
	} {
		for _, tc := range []struct {
			name     string
			target   string
			wantMark bool
		}{
			{name: "writes_to_box_level_marked", target: "box.level", wantMark: true},
			{name: "writes_to_other_level_conservative_overmark", target: "other.level", wantMark: true},
			{name: "writes_to_unrelated_x_static", target: "x", wantMark: false},
		} {
			t.Run(form.name+"/"+tc.name, func(t *testing.T) {
				src := `package P {
	part def Box { attribute level : Integer := 7; }
	action def Host {
		part box : Box;
		part other : Box;
		attribute x : Integer := 0;
		calc measure {
			out target : Box = box;
			return : Integer = 7;
		}
		out y : Integer;
		fork f;
		first start then f;
		first f then w1;
		first f then w2;
		action w1 { assign ` + tc.target + ` := 1; }
		action w2 { assign ` + tc.target + ` := 2; }
		join j;
		first w1 then j;
		first w2 then j;
		first j then r;
		action r { assign y := ` + form.expr + `; }
		first r then done;
	}
}`
				ctx, idx := libraryShapeContext(t, src)
				matches := idx.LookupQualified("P::Host")
				if len(matches) != 1 {
					t.Fatalf("LookupQualified(P::Host) returned %d matches, want 1", len(matches))
				}
				if _, err := ctx.ExecuteAction(matches[0]); err != nil {
					t.Fatalf("ExecuteAction: %v", err)
				}
				got := ctx.OrderDependent("y")
				if tc.wantMark && got == 0 {
					t.Fatalf("%s/%s: OrderDependent(y) = 0, want > 0", form.name, tc.name)
				}
				if !tc.wantMark && got != 0 {
					t.Fatalf("%s/%s: OrderDependent(y) = %d, want 0", form.name, tc.name, got)
				}
			})
		}
	}
}

func TestOrderNestedReceiverCalcDistinctWrapperOvermark(t *testing.T) {
	for _, tc := range []struct {
		name     string
		target   string
		expr     string
		wantMark bool
	}{
		{name: "distinct_nested_child_conservative_overmark", target: "other.child.x", expr: "wrapper.child.measure.reading", wantMark: true},
		{name: "real_nested_child_write_marked", target: "wrapper.child.x", expr: "wrapper.child.measure.reading", wantMark: true},
		{name: "unrelated_feature_static", target: "u", expr: "wrapper.child.measure.reading", wantMark: false},
		{name: "one_hop_distinct_child_control_static", target: "otherChild.x", expr: "child.measure.reading", wantMark: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package P {
	part def Base {
		attribute x : Integer := 0;
		calc measure {
			out reading : Integer = x;
			return : Integer = x;
		}
	}
	part def Child :> Base;
	part def Wrapper {
		part child : Child;
	}
	action def Host {
		part wrapper : Wrapper;
		part other : Wrapper;
		part child : Child;
		part otherChild : Child;
		attribute u : Integer := 0;
		out y : Integer;
		fork f;
		first start then f;
		first f then w1;
		first f then w2;
		action w1 { assign ` + tc.target + ` := 1; }
		action w2 { assign ` + tc.target + ` := 2; }
		join j;
		first w1 then j;
		first w2 then j;
		first j then r;
		action r { assign y := ` + tc.expr + `; }
		first r then done;
	}
}`
			ctx, idx := libraryShapeContext(t, src)
			matches := idx.LookupQualified("P::Host")
			if len(matches) != 1 {
				t.Fatalf("LookupQualified(P::Host) returned %d matches, want 1", len(matches))
			}
			if _, err := ctx.ExecuteAction(matches[0]); err != nil {
				t.Fatalf("ExecuteAction: %v", err)
			}
			got := ctx.OrderDependent("y")
			if tc.wantMark && got == 0 {
				t.Fatalf("%s: OrderDependent(y) = 0, want > 0", tc.name)
			}
			if !tc.wantMark && got != 0 {
				t.Fatalf("%s: OrderDependent(y) = %d, want 0", tc.name, got)
			}
		})
	}
}

func TestOrderNestedReceiverCalcDistinctWrapperStateMachineOvermark(t *testing.T) {
	for _, tc := range []struct {
		name     string
		target   string
		expr     string
		wantMark bool
	}{
		{name: "distinct_nested_child_conservative_overmark", target: "other.child.x", expr: "wrapper.child.measure.reading", wantMark: true},
		{name: "real_nested_child_write_marked", target: "wrapper.child.x", expr: "wrapper.child.measure.reading", wantMark: true},
		{name: "unrelated_feature_static", target: "Host::u", expr: "wrapper.child.measure.reading", wantMark: false},
		{name: "one_hop_distinct_child_control_static", target: "otherChild.x", expr: "child.measure.reading", wantMark: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package test {
	private import ScalarValues::*;
	attribute def Go;
	part def Base {
		attribute x : Integer := 0;
		calc measure {
			out reading : Integer = 7;
			return : Integer = 7;
		}
	}
	part def Child :> Base {
		attribute :>> x : Integer := 0;
		calc :>> measure {
			out reading : Integer = x;
			return : Integer = x;
		}
	}
	part def Wrapper {
		part child : Child;
	}
	part def Host :> Base {
		part wrapper : Wrapper;
		part other : Wrapper;
		part child : Child;
		part otherChild : Child;
		attribute u : Integer := 0;
		attribute y : Integer := 0;
		exhibit state machine {
			entry; then idle;
			state idle;
			junction split;
			state left;
			state right;
			state done;
			transition first idle accept Go then split;
			transition first split do assign ` + tc.target + ` := 1 then left;
			transition first split do assign ` + tc.target + ` := 2 then right;
			transition first left do assign Host::y := ` + tc.expr + ` then done;
			transition first right do assign Host::y := ` + tc.expr + ` then done;
		}
	}
	part host : Host;
}
`
			m := parseExploreModel(t, src)
			ctx, err := m.fresh()
			if err != nil {
				t.Fatal(err)
			}
			self, err := ctx.Instantiate(oneSymbol(t, m.idx, "test::host"))
			if err != nil {
				t.Fatalf("Instantiate: %v", err)
			}
			if _, err := ctx.performStateWithEvents(m.state(t, "Host::machine"), self, []QueuedEvent{{Signal: "Go"}}); err != nil {
				t.Fatalf("PerformState: %v", err)
			}
			gotObj := ctx.OrderDependentFeature(self, self.FeatureValues["y"])
			gotName := ctx.OrderDependent("this.y")
			if tc.wantMark && (gotObj == 0 || gotName == 0) {
				t.Fatalf("%s: OrderDependentFeature(host, y)=%d OrderDependent(this.y)=%d, want both > 0", tc.name, gotObj, gotName)
			}
			if !tc.wantMark && (gotObj != 0 || gotName != 0) {
				t.Fatalf("%s: OrderDependentFeature(host, y)=%d OrderDependent(this.y)=%d, want both 0", tc.name, gotObj, gotName)
			}
		})
	}
}

func TestOrderShadowingMachineQualifiedPerformerWriteContract(t *testing.T) {
	const src = `package test {
	private import ScalarValues::*;
	attribute def Go;
	part def Holder {
		attribute x : Integer = 7;
		exhibit state machine {
			attribute x : Integer = 0;
			entry; then idle;
			state idle;
			junction split;
			state left;
			state right;
			transition first idle accept Go then split;
			transition first split do assign Holder::x := 1 then left;
			transition first split do assign Holder::x := 2 then right;
		}
	}
	part holder : Holder;
}
`
	m := parseExploreModel(t, src)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	self, err := ctx.Instantiate(oneSymbol(t, m.idx, "test::holder"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, err := ctx.performStateWithEvents(m.state(t, "Holder::machine"), self, []QueuedEvent{{Signal: "Go"}}); err != nil {
		t.Fatalf("PerformState: %v", err)
	}
	if n := ctx.OrderDependent("x"); n != 0 {
		t.Errorf("OrderDependent(x) = %d, want 0 (bare x is the shadowing machine's own feature)", n)
	}
	if n := ctx.OrderDependent("this.x"); n != 1 {
		t.Errorf("OrderDependent(this.x) = %d, want 1 (this.x is the performing Holder's feature)", n)
	}
	if n := ctx.OrderDependent("Holder::x"); n != 0 {
		t.Errorf("OrderDependent(Holder::x) = %d, want 0 (qualified :: name is not a placeNamed lookup key)", n)
	}
	if n := ctx.OrderDependentFeature(self, self.FeatureValues["x"]); n != 1 {
		t.Errorf("OrderDependentFeature(holder, x) = %d, want 1", n)
	}
}

func TestOrderMarkRewriteFleetCostAndAliasAttribution(t *testing.T) {
	const fleetParts = 1024
	var b strings.Builder
	b.WriteString("package FleetCost {\n")
	b.WriteString("\tprivate import ScalarValues::*;\n")
	b.WriteString("\tpart def Unit { attribute mass : Real; attribute scale : Real = mass * 2; }\n")
	b.WriteString("\tpart fleet {\n")
	for i := range fleetParts {
		fmt.Fprintf(&b, "\t\tpart u%d : Unit { attribute :>> mass = %d; }\n", i, i)
	}
	b.WriteString("\t\tref part alias : Unit = u0;\n")
	b.WriteString("\t}\n}\n")

	ctx, idx := libraryShapeContext(t, b.String())
	fleetSym := oneSymbol(t, idx, "FleetCost::fleet")
	fleet, err := ctx.Instantiate(fleetSym)
	if err != nil {
		t.Fatalf("Instantiate fleet: %v", err)
	}
	done := ctx.PreserveRun()
	defer done()
	for i := range fleetParts {
		fv, err := fleet.GetFeatureValue(ctx, fmt.Sprintf("u%d", i))
		if err != nil {
			t.Fatalf("GetFeatureValue(u%d): %v", i, err)
		}
		id, ok := fv.Value.Object()
		if !ok {
			t.Fatalf("u%d did not hold an object: %#v", i, fv.Value)
		}
		unit, ok := ctx.instances[id]
		if !ok {
			t.Fatalf("u%d object #%d not in ctx.instances", i, id)
		}
		if _, err := unit.GetFeatureValue(ctx, "mass"); err != nil {
			t.Fatalf("GetFeatureValue(u%d.mass): %v", i, err)
		}
		if _, err := unit.GetFeatureValue(ctx, "scale"); err != nil {
			t.Fatalf("GetFeatureValue(u%d.scale): %v", i, err)
		}
	}
	if _, err := fleet.GetFeatureValue(ctx, "alias"); err != nil {
		t.Fatalf("GetFeatureValue(alias): %v", err)
	}
	if len(ctx.featureSlotsBySymbol) == 0 {
		t.Fatalf("featureSlotsBySymbol was not populated during fleet mark rewrites (entries=%d, u0.heldBy=%v)", len(ctx.run.marks.entries), ctx.instances[fleet.FeatureValues["u0"].Value.Instance].heldBy())
	}
	// Each mark rewrite compares against existing entries for the same feature;
	// indexed lookup inspects O(1) slot per entry (O(fleetParts^2) total, ~525k)
	// rather than rescanning all held instances per entry (O(fleetParts^3), >1e9).
	const maxFleetSlotScans = fleetParts * fleetParts
	if ctx.featureSlotScans == 0 {
		t.Fatalf("expected indexed slot scans during fleet mark rewrites, got 0")
	}
	if ctx.featureSlotScans > maxFleetSlotScans {
		t.Fatalf("materializing %d-part fleet scanned %d feature slots, want <= %d (mark rewrite must not rescan all instances)", fleetParts, ctx.featureSlotScans, maxFleetSlotScans)
	}
	if fleet.FeatureValues["u0"] == nil || fleet.FeatureValues["u1"] == nil || fleet.FeatureValues["alias"] == nil {
		t.Fatalf("missing expected fleet features u0/u1/alias")
	}
	u0Sym := fleet.FeatureValues["u0"].Feature.Symbol
	u1Sym := fleet.FeatureValues["u1"].Feature.Symbol
	aliasSym := fleet.FeatureValues["alias"].Feature.Symbol
	if !ctx.partsKnownToShareObject(u0Sym, aliasSym) {
		t.Errorf("partsKnownToShareObject(u0, alias) = false, want true")
	}
	if ctx.partsKnownToShareObject(u0Sym, u1Sym) {
		t.Errorf("partsKnownToShareObject(u0, u1) = true, want false")
	}
	if n := ctx.OrderDependent("mass"); n != 0 {
		t.Errorf("OrderDependent(mass) = %d, want 0", n)
	}
}

func TestOrderMarkIndexReleasesAbandonedCheckObjects(t *testing.T) {
	ctx, idx := libraryShapeContext(t, checkObjectsModel)
	ctx.ensureFeatureSlotsBySymbol()

	countIndexedSlots := func() (total, dead int) {
		for _, slots := range ctx.featureSlotsBySymbol {
			total += len(slots)
			for slot := range slots {
				if slot.inst == nil || ctx.instances[slot.inst.ID] != slot.inst {
					dead++
				}
			}
		}
		return total, dead
	}

	sym := oneSymbol(t, idx, "test::Constructed")
	if _, err := ctx.CheckRequirementOn(sym, sym.OwnerScope, nil); err != nil {
		t.Fatalf("initial CheckRequirementOn(Constructed): %v", err)
	}
	baseTotal, baseDead := countIndexedSlots()
	if baseDead != 0 {
		t.Fatalf("after first check, featureSlotsBySymbol retained %d dead slots (total=%d), want 0", baseDead, baseTotal)
	}
	for i := range 20 {
		if _, err := ctx.CheckRequirementOn(sym, sym.OwnerScope, nil); err != nil {
			t.Fatalf("CheckRequirementOn(Constructed) iteration %d: %v", i, err)
		}
	}
	afterTotal, afterDead := countIndexedSlots()
	if afterDead != 0 {
		t.Fatalf("after 20 checks, featureSlotsBySymbol retained %d dead slots (total=%d), want 0", afterDead, afterTotal)
	}
	if afterTotal != baseTotal {
		t.Fatalf("featureSlotsBySymbol grew from %d to %d slots across repeated checks, want flat", baseTotal, afterTotal)
	}
}

func TestOrderMarkIndexReindexesNestedRedefinition(t *testing.T) {
	const src = `package NestedRedefIndex {
	private import ScalarValues::*;
	part def Leaf { attribute x : Integer = 1; }
	part def Mid { part leaf : Leaf; }
	part def Base { part mid : Mid; }
	part def Refined :> Base { part :>> mid.leaf : Leaf; }
	part host : Base {
		ref part alias : Leaf = mid.leaf;
	}
}`
	ctx, idx := libraryShapeContext(t, src)
	host := mustInstantiate(t, ctx, oneSymbol(t, idx, "NestedRedefIndex::host"))
	midFV, err := host.GetFeatureValue(ctx, "mid")
	if err != nil {
		t.Fatalf("GetFeatureValue(mid): %v", err)
	}
	midID, ok := midFV.Value.Object()
	if !ok {
		t.Fatalf("mid did not hold an object: %#v", midFV.Value)
	}
	mid := ctx.instances[midID]
	if _, err := mid.GetFeatureValue(ctx, "leaf"); err != nil {
		t.Fatalf("GetFeatureValue(mid.leaf): %v", err)
	}
	if _, err := host.GetFeatureValue(ctx, "alias"); err != nil {
		t.Fatalf("GetFeatureValue(alias): %v", err)
	}
	origLeafSym := mid.FeatureValues["leaf"].Feature.Symbol
	aliasSym := host.FeatureValues["alias"].Feature.Symbol

	// Warm the index before nested redefinition runs via Classify.
	if !ctx.partsKnownToShareObject(origLeafSym, aliasSym) {
		t.Fatalf("before Classify: partsKnownToShareObject(mid.leaf, alias) = false, want true")
	}

	refinedSym := oneSymbol(t, idx, "NestedRedefIndex::Refined")
	if err := ctx.classify(host, refinedSym); err != nil {
		t.Fatalf("classify(host, Refined): %v", err)
	}
	newLeafSym := mid.FeatureValues["leaf"].Feature.Symbol
	if newLeafSym == origLeafSym {
		t.Fatalf("classify(host, Refined) did not refine mid.leaf symbol (still %v)", origLeafSym)
	}
	if len(ctx.featureSlotsBySymbol[origLeafSym]) != 0 {
		t.Fatalf("after classify: stale entries remained under old symbol %v: %d", origLeafSym, len(ctx.featureSlotsBySymbol[origLeafSym]))
	}
	if !ctx.partsKnownToShareObject(newLeafSym, aliasSym) {
		t.Fatalf("after classify: partsKnownToShareObject(redefined mid.leaf, alias) = false, want true")
	}
	if got := ctx.materializedFeatureObjects(newLeafSym); len(got) == 0 {
		t.Fatalf("after classify: materializedFeatureObjects(redefined mid.leaf) is empty, want leaf object")
	}
	// Verify rewriteAlikeFor treats the redefined slot and its alias as the same object
	// so a mark written through the redefined nested feature is rewritten via the alias.
	leafPlace := lower.Place{Name: "x", Via: newLeafSym}
	aliasPlace := lower.Place{Name: "x", Via: aliasSym}
	if !ctx.rewriteAlikeFor(aliasPlace)(leafPlace, aliasPlace) {
		t.Fatalf("rewriteAlikeFor(alias)(redefined mid.leaf, alias) = false, want true")
	}
	marks := orderMarks{
		seeds: map[int64]markSeed{
			42: {at: 0, clocked: true, touched: []lower.Place{aliasPlace}},
		},
	}
	marks.rewriteWithActive(leafPlace, []int64{42}, 0, nil, ctx.rewriteAlikeFor(leafPlace))
	kept := marks.rewriteWithActive(aliasPlace, nil, 0, nil, ctx.rewriteAlikeFor(aliasPlace))
	if len(kept) != 1 || kept[0] != 42 {
		t.Fatalf("rewriteWithActive(alias) after nested redefinition kept %v, want [42]", kept)
	}
}

func TestOrderMarkIndexAliasReplacementNoRetention(t *testing.T) {
	const src = `package AliasReplace {
	private import ScalarValues::*;
	part def Leaf { attribute x : Integer = 1; }
	part def Base { part leaf : Leaf; }
	part def Refined :> Base { part renamed :>> leaf : Leaf; }
}`
	ctx, idx := libraryShapeContext(t, src)
	ctx.ensureFeatureSlotsBySymbol()

	baseSym := oneSymbol(t, idx, "AliasReplace::Base")
	refinedSym := oneSymbol(t, idx, "AliasReplace::Refined")

	for i := range 100 {
		mark := len(ctx.created)
		host := mustInstantiate(t, ctx, baseSym)
		if err := ctx.classify(host, refinedSym); err != nil {
			t.Fatalf("iteration %d classify(host, Refined): %v", i, err)
		}
		ctx.forgetAbandoned(ctx.dropInstances(mark, len(ctx.created), func(*Instance) bool { return true }))
	}
	var total, dead int
	for _, slots := range ctx.featureSlotsBySymbol {
		total += len(slots)
		for slot := range slots {
			if slot.inst == nil || ctx.instances[slot.inst.ID] != slot.inst {
				dead++
			}
		}
	}
	if total != 0 || dead != 0 {
		t.Fatalf("after 100 classify+alias+drop cycles with 0 live instances: retained %d slots (%d dead), want 0", total, dead)
	}
}

func TestOrderMarkIndexWideRedefinitionLinearCost(t *testing.T) {
	const width = 5000
	var b strings.Builder
	b.WriteString("package WideRedef {\n")
	b.WriteString("\tprivate import ScalarValues::*;\n")
	b.WriteString("\tpart def Base {\n")
	for i := range width {
		fmt.Fprintf(&b, "\t\tattribute a%d : Integer = %d;\n", i, i)
	}
	b.WriteString("\t}\n\tpart def Refined :> Base {\n")
	for i := range width {
		fmt.Fprintf(&b, "\t\tattribute :>> a%d = %d;\n", i, i+1)
	}
	b.WriteString("\t}\n}\n")

	ctx, idx := libraryShapeContext(t, b.String())
	baseSym := oneSymbol(t, idx, "WideRedef::Base")
	refinedSym := oneSymbol(t, idx, "WideRedef::Refined")

	median3 := func(d [3]time.Duration) time.Duration {
		if d[0] > d[1] {
			d[0], d[1] = d[1], d[0]
		}
		if d[1] > d[2] {
			d[1], d[2] = d[2], d[1]
		}
		if d[0] > d[1] {
			d[0], d[1] = d[1], d[0]
		}
		return d[1]
	}

	var coldRuns [3]time.Duration
	for i := range coldRuns {
		host := mustInstantiate(t, ctx, baseSym)
		ctx.featureSlotsBySymbol = nil
		start := time.Now()
		if err := ctx.classify(host, refinedSym); err != nil {
			t.Fatalf("cold classify %d(host, Refined): %v", i, err)
		}
		coldRuns[i] = time.Since(start)
	}
	coldMedian := median3(coldRuns)

	var warmRuns [3]time.Duration
	for i := range warmRuns {
		host := mustInstantiate(t, ctx, baseSym)
		ctx.ensureFeatureSlotsBySymbol()
		scansBefore := ctx.featureSlotScans
		start := time.Now()
		if err := ctx.classify(host, refinedSym); err != nil {
			t.Fatalf("warm classify %d(host, Refined): %v", i, err)
		}
		warmRuns[i] = time.Since(start)
		scans := ctx.featureSlotScans - scansBefore
		if scans < width || scans > 2*width {
			t.Fatalf("warm classify %d reindexed %d slots for %d features, want in [%d, %d]", i, scans, width, width, 2*width)
		}
	}
	warmMedian := median3(warmRuns)

	limit := max(10*coldMedian, 30*time.Millisecond)
	if warmMedian > limit {
		t.Fatalf("classifying %d-feature object with warm index took median %v (cold median=%v, limit=%v); reindex must be O(1) per slot, not O(N)", width, warmMedian, coldMedian, limit)
	}
}

func TestOrderMarkIndexSurvivingAliasRetained(t *testing.T) {
	const src = `package SurvivingAlias {
	private import ScalarValues::*;
	part def Leaf { attribute x : Integer = 1; }
	part def A {
		part a : Leaf;
		part b :>> a : Leaf;
		part c : Leaf;
		part d :>> c : Leaf;
		ref part refA : Leaf = a;
		ref part refD : Leaf = d;
	}
	part def B {
		part b : Leaf;
		part c :>> b : Leaf;
	}
}`
	ctx, idx := libraryShapeContext(t, src)
	aType := oneSymbol(t, idx, "SurvivingAlias::A")
	bType := oneSymbol(t, idx, "SurvivingAlias::B")
	host := mustInstantiate(t, ctx, aType)
	for _, name := range []string{"a", "b", "c", "d", "refA", "refD"} {
		if _, err := host.GetFeatureValue(ctx, name); err != nil {
			t.Fatalf("GetFeatureValue(%s): %v", name, err)
		}
	}
	if host.FeatureValues["a"] != host.FeatureValues["b"] {
		t.Fatalf("precondition: a and b should share a FeatureValue")
	}
	if host.FeatureValues["c"] != host.FeatureValues["d"] {
		t.Fatalf("precondition: c and d should share a FeatureValue")
	}
	if host.FeatureValues["a"] == host.FeatureValues["c"] {
		t.Fatalf("precondition: a and c should be distinct FeatureValues")
	}

	// Warm the index before classify replaces one name of one of the two shared pairs.
	aSym := host.FeatureValues["a"].Feature.Symbol
	dSym := host.FeatureValues["d"].Feature.Symbol
	refASym := host.FeatureValues["refA"].Feature.Symbol
	refDSym := host.FeatureValues["refD"].Feature.Symbol
	if !ctx.partsKnownToShareObject(aSym, refASym) || !ctx.partsKnownToShareObject(dSym, refDSym) {
		t.Fatalf("before classify: expected a/refA and d/refD to share objects")
	}

	if err := ctx.classify(host, bType); err != nil {
		t.Fatalf("classify(host, B): %v", err)
	}
	if host.FeatureValues["b"] != host.FeatureValues["c"] {
		t.Fatalf("after classify: b and c should share a FeatureValue")
	}
	if host.FeatureValues["a"] == host.FeatureValues["d"] {
		t.Fatalf("after classify: a and d should still be distinct FeatureValues")
	}

	// Whichever of (a,b) or (c,d) had one name replaced, its surviving alias must stay indexed.
	aSym = host.FeatureValues["a"].Feature.Symbol
	dSym = host.FeatureValues["d"].Feature.Symbol
	if !ctx.partsKnownToShareObject(aSym, refASym) {
		t.Fatalf("after classify: partsKnownToShareObject(a, refA) = false, want true (surviving alias unindexed)")
	}
	if !ctx.partsKnownToShareObject(dSym, refDSym) {
		t.Fatalf("after classify: partsKnownToShareObject(d, refD) = false, want true (surviving alias unindexed)")
	}
	for _, pair := range []struct {
		name                string
		partPlace, refPlace lower.Place
	}{
		{"a", lower.Place{Name: "x", Via: aSym}, lower.Place{Name: "x", Via: refASym}},
		{"d", lower.Place{Name: "x", Via: dSym}, lower.Place{Name: "x", Via: refDSym}},
	} {
		marks := orderMarks{
			seeds: map[int64]markSeed{
				42: {at: 0, clocked: true, touched: []lower.Place{pair.refPlace}},
			},
		}
		marks.rewriteWithActive(pair.partPlace, []int64{42}, 0, nil, ctx.rewriteAlikeFor(pair.partPlace))
		kept := marks.rewriteWithActive(pair.refPlace, nil, 0, nil, ctx.rewriteAlikeFor(pair.refPlace))
		if len(kept) != 1 || kept[0] != 42 {
			t.Fatalf("after classify: rewriteWithActive(ref for %s) kept %v, want [42]", pair.name, kept)
		}
	}
}
