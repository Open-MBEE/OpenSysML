package runtime

import (
	"errors"
	"strings"
	"testing"
)

// TestRuntimeRobustnessForwardedOutputs covers an output forwarded by name out of a
// state behavior a part owns: no assignment names the part's same-named feature.
func TestRuntimeRobustnessForwardedOutputs(t *testing.T) {
	t.Run("unbound_node_output_on_no_object", testUnboundNodeOutputOnNoObject)
	t.Run("unbound_performed_output_on_no_object", testUnboundPerformedOutputOnNoObject)
	t.Run("nested_write_of_the_owner_feature_on_no_object", testNestedWriteOfTheOwnerFeatureOnNoObject)
	t.Run("write_after_an_unbound_performed_output_on_no_object", testWriteAfterAnUnboundPerformedOutputOnNoObject)
	t.Run("unbound_node_output_on_its_object", testUnboundNodeOutputOnItsObject)
}

const forwardedOutputTank = `
	package test {
		private import ScalarValues::*;
		action def Measure { out level : Integer; assign level := 7; }
		part def Tank {
			attribute level : Integer := 0;
			BEHAVIOR
		}
	}`

func forwardedOutputModel(behavior string) string {
	return strings.Replace(forwardedOutputTank, "BEHAVIOR", behavior, 1)
}

// runDetachedTankModes starts Tank::modes on behalf of no object.
func runDetachedTankModes(t *testing.T, behavior string) error {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, forwardedOutputModel(behavior)))
	_, err := ctx.CreateStateExecutor(oneSymbol(t, idx, "test::Tank::modes"))
	return err
}

// testUnboundNodeOutputOnNoObject: a node's unbound output that shares a name with
// the owning part's attribute is not a write of it, so the detached run goes on.
func testUnboundNodeOutputOnNoObject(t *testing.T) {
	err := runDetachedTankModes(t,
		`state modes { entry; then filling; state filling { entry action { action measure : Measure; } } }`)
	if err != nil {
		t.Fatalf("modes on no object: %v, want the unbound output left unforwarded", err)
	}
}

// testUnboundPerformedOutputOnNoObject: the same for the outputs a perform in
// statement form brings back.
func testUnboundPerformedOutputOnNoObject(t *testing.T) {
	err := runDetachedTankModes(t,
		`state modes { entry; then filling; state filling { entry action { action a { perform action measure : Measure; } } } }`)
	if err != nil {
		t.Fatalf("modes on no object: %v, want the unbound output left unforwarded", err)
	}
}

// testNestedWriteOfTheOwnerFeatureOnNoObject: an assignment a nested action writes
// does name the owning part's feature, and still needs the part.
func testNestedWriteOfTheOwnerFeatureOnNoObject(t *testing.T) {
	err := runDetachedTankModes(t,
		`state modes { entry; then filling; state filling { entry action { action a { assign level := 7; } } } }`)
	if !errors.Is(err, ErrNeedsObject) {
		t.Fatalf("modes on no object: error = %v, want ErrNeedsObject", err)
	}
	if !strings.Contains(err.Error(), "level") {
		t.Errorf("error = %v, want it to name the refused feature", err)
	}
}

// testWriteAfterAnUnboundPerformedOutputOnNoObject: the output left unforwarded is not
// held under the feature's name either, so an assignment after the perform still
// names the owning part's feature, in a state behavior and in an action alike.
func testWriteAfterAnUnboundPerformedOutputOnNoObject(t *testing.T) {
	err := runDetachedTankModes(t,
		`state modes { entry; then filling; state filling { entry action { action a { perform action measure : Measure; assign level := 9; } } } }`)
	if !errors.Is(err, ErrNeedsObject) {
		t.Errorf("modes on no object: error = %v, want ErrNeedsObject", err)
	}
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, forwardedOutputModel(
		`action fill { action a { perform action measure : Measure; assign level := 9; } }`)))
	if _, err := ctx.ExecuteAction(oneSymbol(t, idx, "test::Tank::fill")); !errors.Is(err, ErrNeedsObject) {
		t.Errorf("fill on no object: error = %v, want ErrNeedsObject", err)
	}
}

// testUnboundNodeOutputOnItsObject: on an object the forwarded output still reaches
// the feature of that name.
func testUnboundNodeOutputOnItsObject(t *testing.T) {
	src := forwardedOutputModel(
		`exhibit state modes { entry; then filling; state filling { entry action { action measure : Measure; } } }`)
	ctx, inst, err := instantiateWithLibraries(t, src, "test::Tank")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	fv, err := inst.GetFeatureValue(ctx, "level")
	if err != nil {
		t.Fatalf("read level: %v", err)
	}
	if got := fv.HeldValue(); got.Kind != ValConst || got.Const.AsReal() != 7 {
		t.Errorf("level = %v, want the 7 the node returned", FormatValue(got))
	}
}
