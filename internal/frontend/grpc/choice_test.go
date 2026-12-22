package grpc

import (
	"context"
	"maps"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// choiceDiagnostics keeps the choice-point diagnostics of a response.
func choiceDiagnostics(diags []*pb.Diagnostic) []*pb.Diagnostic {
	var out []*pb.Diagnostic
	for _, d := range diags {
		if strings.HasPrefix(d.Message, "choice point: ") {
			out = append(out, d)
		}
	}
	return out
}

// A run that chose among unordered alternatives reports each choice as an
// informational diagnostic located at the declaration it was made at; a run
// with one possible order reports none.
func TestExecuteAction_ChoicePointDiagnostics(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  action tally {
    attribute leftCount : Integer = 0;
    attribute rightCount : Integer = 0;

    first start;
    fork split;
    action left { assign leftCount := leftCount + 1; }
    action right { assign rightCount := rightCount + 10; }
    join sync;
    done;

    succession first start then split;
    succession first split then left;
    succession first split then right;
    succession first left then sync;
    succession first right then sync;
    succession first sync then done;
  }

  action single {
    attribute n : Integer = 0;
    first start;
    then action one { assign n := 1; }
    then done;
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	resp, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::tally",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("execution error: %s", resp.Error)
	}
	choices := choiceDiagnostics(resp.Diagnostics)
	if len(choices) != 1 {
		t.Fatalf("choice diagnostics = %v, want one", resp.Diagnostics)
	}
	d := choices[0]
	if d.Severity != "info" {
		t.Errorf("severity = %q, want info", d.Severity)
	}
	want := "choice point: step 3: tokens 2@left, 3@right (unordered; took 3@right first; independent)"
	if d.Message != want {
		t.Errorf("message = %q, want %q", d.Message, want)
	}
	if d.Span == nil || d.Span.StartLine == 0 {
		t.Errorf("choice diagnostic carries no location: %v", d.Span)
	}

	resp, err = srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::single",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("execution error: %s", resp.Error)
	}
	if got := choiceDiagnostics(resp.Diagnostics); len(got) != 0 {
		t.Errorf("a run with one order reported choices: %v", got)
	}
}

// A run that fails in a step one token had already taken reports the order the
// two tokens went in alongside the error: the failure may depend on that order.
func TestExecuteAction_ChoicePointDiagnosticsOnFailure(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  action race {
    attribute x : Integer = 0;
    attribute n : Integer = 0;
    first start;
    fork split;
    action safe { assign x := 1; }
    action failing { assign x := 1 / n; }
    join sync;
    done;
    succession first start then split;
    succession first split then failing;
    succession first split then safe;
    succession first safe then sync;
    succession first failing then sync;
    succession first sync then done;
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	resp, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::race",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if !strings.Contains(resp.Error, "division by zero") {
		t.Fatalf("error = %q, want the failing token's error", resp.Error)
	}
	choices := choiceDiagnostics(resp.Diagnostics)
	want := "choice point: step 3: tokens 2@failing, 3@safe (unordered; took 3@safe first; order-dependent: x)"
	if len(choices) != 1 || choices[0].Message != want || choices[0].Severity != "info" {
		t.Fatalf("choice diagnostics = %v, want one info %q", choices, want)
	}
}

// An analysis whose performed action forked reports the order the executor
// took among the branches and between their writes, with the case's outputs.
func TestRunAnalysis_ChoicePointDiagnostics(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, `
package An {
	private import ScalarValues::*;

	action def Tally {
		out r : Integer = 0;
		first start;
		fork split;
		action left { assign r := r + 1; }
		action right { assign r := r + 10; }
		join sync;
		done;
		succession first start then split;
		succession first split then left;
		succession first split then right;
		succession first left then sync;
		succession first right then sync;
		succession first sync then done;
	}

	analysis forked {
		out r : Integer;
		perform action tally : Tally;
		return : Integer = r;
	}
}
`, "analysis-choices")

	resp := runAnalysis(t, srv, &pb.RunAnalysisRequest{ModelHash: hash, SymbolId: "An::forked"})
	if resp.Error != "" {
		t.Fatalf("RunAnalysis reported %q", resp.Error)
	}
	choices := choiceDiagnostics(resp.Diagnostics)
	want := []string{
		"choice point: step 3: writes r := 11 by token 2, r := 10 by token 3 (unordered; r := 11 by token 2 stood; order-dependent: r)",
		"choice point: step 3: tokens 2@left, 3@right (unordered; took 3@right first; order-dependent: r)",
	}
	if len(choices) != len(want) {
		t.Fatalf("choice diagnostics = %v, want %d", resp.Diagnostics, len(want))
	}
	for i, d := range choices {
		if d.Message != want[i] || d.Severity != "info" {
			t.Errorf("diagnostic %d = %s %q, want info %q", i, d.Severity, d.Message, want[i])
		}
	}
}

// Two transitions out of one state enabled by one event are reported on the
// state response; the first declared still fires.
func TestExecuteState_ChoicePointDiagnostics(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  item def Go;
  state Dispatcher {
    attribute level : Integer = 8;
    entry; then idle;
    state idle;
    state low;
    state high;
    transition first idle accept Go if level > 5 then low;
    transition first idle accept Go if level > 7 then high;
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	resp, err := srv.ExecuteState(context.Background(), &pb.ExecuteStateRequest{
		ModelHash:            parseResp.ModelHash,
		StateMachineSymbolId: "Test::Dispatcher",
		Events:               []string{"Go"},
	})
	if err != nil {
		t.Fatalf("ExecuteState failed: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("execution error: %s", resp.Error)
	}
	if got := strings.Join(resp.StatesVisited, ","); got != "idle,low" {
		t.Fatalf("states visited %q, want idle,low", got)
	}
	choices := choiceDiagnostics(resp.Diagnostics)
	if len(choices) != 1 {
		t.Fatalf("choice diagnostics = %v, want one", resp.Diagnostics)
	}
	want := "choice point: state idle on accept Go: transitions 1->low, 2->high (unordered; took 1->low; order-dependent)"
	if choices[0].Message != want || choices[0].Severity != "info" {
		t.Errorf("diagnostic = %s %q, want info %q", choices[0].Severity, choices[0].Message, want)
	}
}

// One event enabling a transition in each of two regions draws the entry order and the
// firings' unit order on the state response under the default policy; `seed:1` takes another.
func TestExecuteState_RegionOrderChoiceDiagnostics(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  state Machine {
    attribute last : Integer = 0;
    entry; then work;
    state work parallel {
      state a { entry; then a1; state a1; state a2; transition first a1 accept Go do assign last := 1 then a2; }
      state b { entry; then b1; state b1; state b2; transition first b1 accept Go do assign last := 2 then b2; }
    }
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	execute := func(schedule, wantVisited string, wantChoices ...string) {
		t.Helper()
		resp, err := srv.ExecuteState(context.Background(), &pb.ExecuteStateRequest{
			ModelHash:            parseResp.ModelHash,
			StateMachineSymbolId: "Test::Machine",
			Events:               []string{"Go"},
			Schedule:             schedule,
		})
		if err != nil {
			t.Fatalf("ExecuteState failed: %v", err)
		}
		if resp.Error != "" {
			t.Fatalf("execution error: %s", resp.Error)
		}
		if got := strings.Join(resp.StatesVisited, ","); got != wantVisited {
			t.Fatalf("%q: states visited %q, want %s", schedule, got, wantVisited)
		}
		choices := choiceDiagnostics(resp.Diagnostics)
		if len(choices) != len(wantChoices) {
			t.Fatalf("%q: choice diagnostics = %v, want %d", schedule, resp.Diagnostics, len(wantChoices))
		}
		for i, want := range wantChoices {
			if choices[i].Message != want || choices[i].Severity != "info" {
				t.Errorf("%q: diagnostic %d = %s %q, want info %q", schedule, i, choices[i].Severity, choices[i].Message, want)
			}
		}
	}
	execute("", "work,a1,b1,a2,b2",
		"choice point: entering work: next a1(entry), b1(entry) (unordered; took a1(entry) first; independent)",
		"choice point: on accept Go: next a1(exit), b1(exit) (unordered; took a1(exit) first; order-dependent: last)")
	execute("seed:1", "work,b1,a1,a2,b2",
		"choice point: entering work: next a1(entry), b1(entry) (unordered; took b1(entry) first; independent)",
		"choice point: on accept Go: next a1(exit), b1(exit) (unordered; took a1(exit) first; order-dependent: last)")
}

// A guard the run read only to report a choice and could not evaluate is an
// informational diagnostic naming the decision, the branch and the failure; the
// run itself is unchanged, and a first guard's failure still fails it.
func TestExecuteAction_UnevaluableGuardDiagnostics(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  action route {
    attribute level : Integer = 75;
    attribute handler : Integer = 0;
    first start;
    then decide select;
      if level > 50 then warn;
      if 1 / (level - 75) > 0 then alarm;
    action warn { assign handler := 1; }
    then done;
    action alarm { assign handler := 2; }
    then done;
  }
  action broken {
    attribute level : Integer = 75;
    first start;
    then decide select;
      if 1 / (level - 75) > 0 then alarm;
      if level > 50 then warn;
    action warn;
    then done;
    action alarm;
    then done;
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	resp, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::route",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("execution error: %s", resp.Error)
	}
	if got := choiceDiagnostics(resp.Diagnostics); len(got) != 0 {
		t.Errorf("an unevaluable guard was reported as a choice: %v", got)
	}
	var unevaluable []*pb.Diagnostic
	for _, d := range resp.Diagnostics {
		if strings.HasPrefix(d.Message, "guard not evaluable: ") {
			unevaluable = append(unevaluable, d)
		}
	}
	if len(unevaluable) != 1 {
		t.Fatalf("unevaluable-guard diagnostics = %v, want one", resp.Diagnostics)
	}
	want := "guard not evaluable: step 2: decision select branch 2->alarm: division by zero (not selected)"
	if unevaluable[0].Message != want || unevaluable[0].Severity != "info" {
		t.Errorf("diagnostic = %s %q, want info %q", unevaluable[0].Severity, unevaluable[0].Message, want)
	}
	if unevaluable[0].Span == nil || unevaluable[0].Span.StartLine != 9 {
		t.Errorf("diagnostic is not located at the guard: %v", unevaluable[0].Span)
	}

	resp, err = srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::broken",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if !strings.Contains(resp.Error, "division by zero") {
		t.Fatalf("error = %q, want the first guard's evaluation failure", resp.Error)
	}
	for _, d := range resp.Diagnostics {
		if strings.HasPrefix(d.Message, "guard not evaluable: ") {
			t.Errorf("the first guard's failure was reported as unevaluable: %q", d.Message)
		}
	}
}

// A value computed from an order-dependent one is reported order-dependent on
// the same typed field, standing on the same choice points; a value computed
// from nothing order-dependent is not, and the choice's own diagnostic still
// names what the choice itself touched.
func TestExecuteAction_OrderDependentFollowsTheData(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	content := `
package Test {
  action race {
    attribute x : Integer = 0;
    attribute y : Integer = 0;
    attribute z : Integer = 0;
    first start;
    fork split;
    action a { assign x := 1; }
    action b { assign x := 2; }
    join sync;
    action derive { assign y := x + 1; assign z := 5; }
    done;
    succession first start then split;
    succession first split then a;
    succession first split then b;
    succession first a then sync;
    succession first b then sync;
    succession first sync then derive;
    succession first derive then done;
  }
}
`
	parseResp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	resp, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash:      parseResp.ModelHash,
		ActionSymbolId: "Test::race",
	})
	if err != nil {
		t.Fatalf("ExecuteAction failed: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("error = %q, want none", resp.Error)
	}
	if got, want := resp.OrderDependent, map[string]int32{"x": 2, "y": 2}; !maps.Equal(got, want) {
		t.Errorf("order_dependent = %v, want %v: y was computed from x, z from a literal", got, want)
	}
	for _, name := range []string{"x", "y", "z"} {
		if resp.Outputs[name] == nil {
			t.Fatalf("output %s missing from %v", name, resp.Outputs)
		}
	}
	choices := choiceDiagnostics(resp.Diagnostics)
	want := []string{
		"choice point: step 3: writes x := 1 by token 2, x := 2 by token 3 (unordered; x := 1 by token 2 stood; order-dependent: x)",
		"choice point: step 3: tokens 2@a, 3@b (unordered; took 3@b first; order-dependent: x)",
	}
	if len(choices) != len(want) {
		t.Fatalf("choice diagnostics = %v, want %d", resp.Diagnostics, len(want))
	}
	for i, d := range choices {
		if d.Message != want[i] {
			t.Errorf("diagnostic %d = %q, want %q", i, d.Message, want[i])
		}
		if d.Independent || len(d.OrderDependent) != 1 || d.OrderDependent[0] != "x" {
			t.Errorf("diagnostic %d standing = independent %v, order_dependent %v; want x alone: the choice touched x, y was computed from it", i, d.Independent, d.OrderDependent)
		}
	}
}

func TestInstanceGraphToProto_OrderDependent(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Child {
    attribute x : Integer = 9;
  }
  part def Host {
    attribute x : Integer = 0;
    attribute z : Integer = 5;
    part child : Child;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	preOtherID, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate pre-trigger second Host failed: %v", err)
	}
	acc, err := ss.Send(id, "Test::Go", nil)
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if !acc.Accepted {
		t.Fatalf("Send Go was not accepted: %+v", acc)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst, err := ss.object(id)
	if err != nil {
		t.Fatalf("object failed: %v", err)
	}

	graph := srv.instanceGraphToProto(ss.rt, inst, ss.cached)
	root := graph.Root
	if got := root.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("root x order_dependent = %d, want 1", got)
	}
	if got := root.FeatureValues["z"].GetOrderDependent(); got != 0 {
		t.Errorf("root z order_dependent = %d, want 0", got)
	}
	preOtherInst, err := ss.object(preOtherID)
	if err != nil {
		t.Fatalf("object pre-trigger second Host failed: %v", err)
	}
	preOtherRoot := srv.instanceGraphToProto(ss.rt, preOtherInst, ss.cached).Root
	if got := preOtherRoot.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("pre-trigger untriggered Host x order_dependent = %d, want 0", got)
	}
	var child *pb.Instance
	for _, candidate := range graph.All {
		if candidate.TypeSymbolId == "Test::Child" {
			child = candidate
			break
		}
	}
	if child == nil {
		t.Fatalf("expected Test::Child in graph, got %d instances", len(graph.All))
	}
	if got := child.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("child x order_dependent = %d, want 0", got)
	}

	otherID, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate second Host failed: %v", err)
	}
	otherInst, err := ss.object(otherID)
	if err != nil {
		t.Fatalf("object second Host failed: %v", err)
	}
	otherRoot := srv.instanceGraphToProto(ss.rt, otherInst, ss.cached).Root
	if got := otherRoot.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("unexecuted second Host x order_dependent = %d, want 0", got)
	}

	withheld, err := NewServiceWithUnavailableCapabilitiesForTesting(10, "test", []string{CapabilityOrderDependence})
	if err != nil {
		t.Fatalf("NewServiceWithUnavailableCapabilitiesForTesting failed: %v", err)
	}
	filtered := withheld.instanceGraphToProto(ss.rt, inst, ss.cached).Root
	for _, name := range []string{"x", "z"} {
		if got := filtered.FeatureValues[name].GetOrderDependent(); got != 0 {
			t.Errorf("withheld %s order_dependent = %d, want 0", name, got)
		}
	}
}

func TestInstanceGraphToProto_OrderDependentQualifiedWrite(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    exhibit state machine {
      attribute x : Integer = 9;
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign Host::x := 1 then left;
      transition first split do assign Host::x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	acc, err := ss.Send(id, "Test::Go", nil)
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if !acc.Accepted {
		t.Fatalf("Send Go was not accepted: %+v", acc)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst, err := ss.object(id)
	if err != nil {
		t.Fatalf("object failed: %v", err)
	}

	graph := srv.instanceGraphToProto(ss.rt, inst, ss.cached)
	if got := graph.Root.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host x order_dependent = %d, want 1", got)
	}
	for _, candidate := range graph.All {
		if candidate.Id == graph.Root.Id {
			continue
		}
		if fv, ok := candidate.FeatureValues["x"]; ok && fv.GetOrderDependent() != 0 {
			t.Errorf("non-host (%s) x order_dependent = %d, want 0", candidate.TypeSymbolId, fv.GetOrderDependent())
		}
	}
}

func TestInstanceGraphToProto_OrderDependentMachineLocalWrite(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    exhibit state machine {
      attribute x : Integer = 9;
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign x := 1 then left;
      transition first split do assign x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	acc, err := ss.Send(id, "Test::Go", nil)
	if err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst, err := ss.object(id)
	if err != nil {
		t.Fatalf("object failed: %v", err)
	}

	graph := srv.instanceGraphToProto(ss.rt, inst, ss.cached)
	if got := graph.Root.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("host x order_dependent = %d, want 0", got)
	}
	foundMachine := false
	for _, candidate := range graph.All {
		if candidate.Id == graph.Root.Id {
			continue
		}
		if fv, ok := candidate.FeatureValues["x"]; ok {
			foundMachine = true
			if got := fv.GetOrderDependent(); got != 1 {
				t.Errorf("machine (%s) x order_dependent = %d, want 1", candidate.TypeSymbolId, got)
			}
		}
	}
	if !foundMachine {
		t.Fatalf("expected machine occurrence with x in graph")
	}
}

func TestInstanceGraphToProto_OrderDependentDerivedFromChild(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  part def Worker {
    attribute x : Integer = 0;
    exhibit state machine {
      entry; then split;
      junction split;
      state left;
      state right;
      transition first split do assign x := 1 then left;
      transition first split do assign x := 2 then right;
    }
  }
  part def Host {
    part worker : Worker;
    attribute x : Integer = worker.x + 1;
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	inst, err := ss.object(id)
	if err != nil {
		t.Fatalf("object failed: %v", err)
	}

	graph := srv.instanceGraphToProto(ss.rt, inst, ss.cached)
	if got := graph.Root.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host derived x order_dependent = %d, want 1", got)
	}
	var worker *pb.Instance
	for _, candidate := range graph.All {
		if candidate.TypeSymbolId == "Test::Worker" {
			worker = candidate
			break
		}
	}
	if worker == nil {
		t.Fatalf("expected Worker instance in graph")
	}
	if got := worker.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("worker x order_dependent = %d, want 1", got)
	}
}

func TestInstanceGraphToProto_OrderDependentReassignedReference(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Target {
    attribute x : Integer = 0;
  }
  part def Host {
    part firstTarget : Target;
    part secondTarget : Target;
    ref target : Target = firstTarget;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do action { assign target.x := 1; assign target := secondTarget; } then left;
      transition first split do action { assign target.x := 2; assign target := secondTarget; } then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	acc, err := ss.Send(id, "Test::Go", nil)
	if err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst, err := ss.object(id)
	if err != nil {
		t.Fatalf("object failed: %v", err)
	}

	graph := srv.instanceGraphToProto(ss.rt, inst, ss.cached)
	firstID := graph.Root.FeatureValues["firstTarget"].GetValue().GetInstanceId()
	secondID := graph.Root.FeatureValues["secondTarget"].GetValue().GetInstanceId()
	byID := make(map[int64]*pb.Instance, len(graph.All))
	for _, candidate := range graph.All {
		byID[candidate.Id] = candidate
	}
	if got := byID[firstID].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("written firstTarget x order_dependent = %d, want 1", got)
	}
	if got := byID[secondID].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched secondTarget x order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentEarlierAssignThenUntakenChoice(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Step1;
  attribute def Step2;
  part def Host {
    attribute x : Integer = 0;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then s0;
      state s0;
      state s1;
      junction split;
      state left;
      state right;
      transition first s0 accept Step1 do assign x := 10 then s1;
      transition first s1 accept Step2 then split;
      transition first split do assign y := 1 then left;
      transition first split do assign x := 20 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	id2, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host2 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Step1", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Step1 failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance after Step1 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Step2", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Step2 failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance after Step2 failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	inst2, err := ss.object(id2)
	if err != nil {
		t.Fatalf("object host2 failed: %v", err)
	}
	root1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached).Root
	if got := root1.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1 x after earlier assign + later untaken choice = %d, want 1", got)
	}
	if got := root1.FeatureValues["y"].GetOrderDependent(); got != 1 {
		t.Errorf("host1 y = %d, want 1", got)
	}
	root2 := srv.instanceGraphToProto(ss.rt, inst2, ss.cached).Root
	if got := root2.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2 x = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentCompetingDistinctTargets(t *testing.T) {
	t.Parallel()
	content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Target {
    attribute x : Integer = 0;
  }
  part def Host {
    part a : Target;
    part b : Target;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign a.x := 1 then left;
      transition first split do assign b.x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	id2, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host2 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	inst2, err := ss.object(id2)
	if err != nil {
		t.Fatalf("object host2 failed: %v", err)
	}

	g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
	byID1 := make(map[int64]*pb.Instance, len(g1.All))
	for _, c := range g1.All {
		byID1[c.Id] = c
	}
	a1 := g1.Root.FeatureValues["a"].GetValue().GetInstanceId()
	b1 := g1.Root.FeatureValues["b"].GetValue().GetInstanceId()
	if got := byID1[a1].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.a.x order_dependent = %d, want 1", got)
	}
	if got := byID1[b1].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.b.x order_dependent = %d, want 1", got)
	}

	g2 := srv.instanceGraphToProto(ss.rt, inst2, ss.cached)
	byID2 := make(map[int64]*pb.Instance, len(g2.All))
	for _, c := range g2.All {
		byID2[c.Id] = c
	}
	a2 := g2.Root.FeatureValues["a"].GetValue().GetInstanceId()
	b2 := g2.Root.FeatureValues["b"].GetValue().GetInstanceId()
	if got := byID2[a2].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.a.x order_dependent = %d, want 0", got)
	}
	if got := byID2[b2].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.b.x order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentNestedOwner(t *testing.T) {
	t.Parallel()
	const content = `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Cell {
    attribute x : Integer = 0;
  }
  part def Inner {
    part cellA : Cell;
    part cellB : Cell;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign cellA.x := 1 then left;
      transition first split do assign cellB.x := 2 then right;
    }
  }
  part def Host {
    part inner1 : Inner;
    part inner2 : Inner;
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	hostID, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate Host failed: %v", err)
	}
	hostInst, err := ss.object(hostID)
	if err != nil {
		t.Fatalf("object Host failed: %v", err)
	}
	// Materialize both sibling Inner parts before triggering only inner1.
	gBefore := srv.instanceGraphToProto(ss.rt, hostInst, ss.cached)
	inner1ID := gBefore.Root.FeatureValues["inner1"].GetValue().GetInstanceId()
	inner2ID := gBefore.Root.FeatureValues["inner2"].GetValue().GetInstanceId()
	if inner1ID == 0 || inner2ID == 0 {
		t.Fatalf("expected inner1 and inner2 instance IDs, got %d and %d", inner1ID, inner2ID)
	}
	if acc, err := ss.Send(inner1ID, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go to inner1 failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	gAfter := srv.instanceGraphToProto(ss.rt, hostInst, ss.cached)
	byID := make(map[int64]*pb.Instance, len(gAfter.All))
	for _, c := range gAfter.All {
		byID[c.Id] = c
	}
	cellA1 := byID[inner1ID].FeatureValues["cellA"].GetValue().GetInstanceId()
	cellB1 := byID[inner1ID].FeatureValues["cellB"].GetValue().GetInstanceId()
	cellA2 := byID[inner2ID].FeatureValues["cellA"].GetValue().GetInstanceId()
	cellB2 := byID[inner2ID].FeatureValues["cellB"].GetValue().GetInstanceId()
	if got := byID[cellA1].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("inner1.cellA.x order_dependent = %d, want 1", got)
	}
	if got := byID[cellB1].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("inner1.cellB.x order_dependent = %d, want 1", got)
	}
	if got := byID[cellA2].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched inner2.cellA.x order_dependent = %d, want 0", got)
	}
	if got := byID[cellB2].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched inner2.cellB.x order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentCalcAndParams(t *testing.T) {
	t.Parallel()
	const content = `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  calc def Double {
    in v : Integer;
    return : Integer = v * 2;
  }
  part def Host {
    attribute x : Integer = 0;
    attribute doubled : Integer = Double(x);
    attribute derived : Integer = x + 10;
    attribute fixed : Integer = Double(5);
    attribute sumFixed : Integer = Double(5) + Double(6);
    attribute nestedFixed : Integer = Double(Double(5));
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign x := 1 then left;
      transition first split do assign x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	id2, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host2 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	inst2, err := ss.object(id2)
	if err != nil {
		t.Fatalf("object host2 failed: %v", err)
	}
	g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
	if got := g1.Root.FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.x order_dependent = %d, want 1", got)
	}
	if got := g1.Root.FeatureValues["doubled"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.doubled order_dependent = %d, want 1", got)
	}
	if got := g1.Root.FeatureValues["derived"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.derived order_dependent = %d, want 1", got)
	}
	if got := g1.Root.FeatureValues["fixed"].GetOrderDependent(); got != 0 {
		t.Errorf("host1.fixed order_dependent = %d, want 0", got)
	}
	if got := g1.Root.FeatureValues["sumFixed"].GetOrderDependent(); got != 0 {
		t.Errorf("host1.sumFixed order_dependent = %d, want 0", got)
	}
	if got := g1.Root.FeatureValues["nestedFixed"].GetOrderDependent(); got != 0 {
		t.Errorf("host1.nestedFixed order_dependent = %d, want 0", got)
	}
	g2 := srv.instanceGraphToProto(ss.rt, inst2, ss.cached)
	if got := g2.Root.FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.x order_dependent = %d, want 0", got)
	}
	if got := g2.Root.FeatureValues["doubled"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.doubled order_dependent = %d, want 0", got)
	}
	if got := g2.Root.FeatureValues["derived"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.derived order_dependent = %d, want 0", got)
	}
	if got := g2.Root.FeatureValues["fixed"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.fixed order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentIndexedCollection(t *testing.T) {
	t.Parallel()
	const content = `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Cell {
    attribute x : Integer = 0;
  }
  part def Host {
    part cells : Cell[2];
    ref part firstCell : Cell = cells#(1);
    attribute firstX : Integer = cells#(1).x;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign firstCell.x := 1 then left;
      transition first split do assign firstCell.x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	id2, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host2 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	inst2, err := ss.object(id2)
	if err != nil {
		t.Fatalf("object host2 failed: %v", err)
	}
	g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
	byID1 := make(map[int64]*pb.Instance, len(g1.All))
	for _, c := range g1.All {
		byID1[c.Id] = c
	}
	cells1 := g1.Root.FeatureValues["cells"].GetValues()
	if len(cells1) != 2 {
		t.Fatalf("host1.cells len = %d, want 2", len(cells1))
	}
	if got := byID1[cells1[0].GetInstanceId()].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.cells#(1).x order_dependent = %d, want 1", got)
	}
	if got := byID1[cells1[1].GetInstanceId()].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host1.cells#(2).x order_dependent = %d, want 0", got)
	}
	if got := g1.Root.FeatureValues["firstX"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.firstX order_dependent = %d, want 1", got)
	}
	g2 := srv.instanceGraphToProto(ss.rt, inst2, ss.cached)
	byID2 := make(map[int64]*pb.Instance, len(g2.All))
	for _, c := range g2.All {
		byID2[c.Id] = c
	}
	cells2 := g2.Root.FeatureValues["cells"].GetValues()
	if len(cells2) != 2 {
		t.Fatalf("host2.cells len = %d, want 2", len(cells2))
	}
	if got := byID2[cells2[0].GetInstanceId()].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.cells#(1).x order_dependent = %d, want 0", got)
	}
	if got := byID2[cells2[1].GetInstanceId()].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.cells#(2).x order_dependent = %d, want 0", got)
	}
	if got := g2.Root.FeatureValues["firstX"].GetOrderDependent(); got != 0 {
		t.Errorf("untouched host2.firstX order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentDerivedDeterministicSibling(t *testing.T) {
	t.Parallel()
	const content = `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Worker {
    attribute x : Integer = 0;
  }
  part def Host {
    part a : Worker;
    part b : Worker;
    attribute za : Integer = a.x + 1;
    attribute zb : Integer = b.x + 1;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign a.x := 1 then left;
      transition first split do assign a.x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
	if got := g1.Root.FeatureValues["za"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.za (a.x + 1) order_dependent = %d, want 1", got)
	}
	if got := g1.Root.FeatureValues["zb"].GetOrderDependent(); got != 0 {
		t.Errorf("host1.zb (b.x + 1) order_dependent = %d, want 0", got)
	}
}

func TestInstanceGraphToProto_OrderDependentDeterministicOverwrite(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		overwrite string
		advance   float64
	}{
		{name: "alias_same_instant", overwrite: "aliasA.x", advance: 0},
		{name: "same_path_same_instant", overwrite: "partA.x", advance: 0},
		{name: "alias_later_instant", overwrite: "aliasA.x", advance: 1},
		{name: "same_path_later_instant", overwrite: "partA.x", advance: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			content := `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Reset;
  part def Cell {
    attribute x : Integer = 0;
  }
  part def Host {
    part partA : Cell;
    ref part aliasA : Cell = partA;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state joined;
      state done;
      transition first idle accept Go then split;
      transition first split do assign partA.x := 1 then joined;
      transition first split do assign partA.x := 2 then joined;
      transition first joined accept Reset do action {
        assign ` + tc.overwrite + ` := 5;
        assign y := partA.x;
      } then done;
    }
  }
}
`
			srv := mustNewService(t, 10)
			parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
				Source: &pb.ParseFileRequest_Content{Content: content},
			})
			if err != nil {
				t.Fatalf("ParseFile failed: %v", err)
			}
			ss, err := srv.OpenSession(parsed.ModelHash)
			if err != nil {
				t.Fatalf("OpenSession failed: %v", err)
			}
			id1, err := ss.Instantiate("Test::Host")
			if err != nil {
				t.Fatalf("Instantiate host1 failed: %v", err)
			}
			if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
				t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
			}
			if _, err := ss.Advance(tc.advance); err != nil {
				t.Fatalf("Advance(%v) failed: %v", tc.advance, err)
			}
			if acc, err := ss.Send(id1, "Test::Reset", nil); err != nil || !acc.Accepted {
				t.Fatalf("Send Reset failed: acc=%+v err=%v", acc, err)
			}
			if _, err := ss.Advance(0); err != nil {
				t.Fatalf("Advance(0) after Reset failed: %v", err)
			}
			inst1, err := ss.object(id1)
			if err != nil {
				t.Fatalf("object host1 failed: %v", err)
			}
			g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
			byID := make(map[int64]*pb.Instance, len(g1.All))
			for _, c := range g1.All {
				byID[c.Id] = c
			}
			partAID := g1.Root.FeatureValues["partA"].GetValue().GetInstanceId()
			if got := byID[partAID].FeatureValues["x"].GetOrderDependent(); got != 0 {
				t.Errorf("partA.x after deterministic overwrite (%s) = %d, want 0", tc.name, got)
			}
			if got := g1.Root.FeatureValues["y"].GetOrderDependent(); got != 0 {
				t.Errorf("y after deterministic overwrite (%s) = %d, want 0", tc.name, got)
			}
		})
	}
}

func TestInstanceGraphToProto_OrderDependentAbsentOptionalUntakenBranch(t *testing.T) {
	t.Parallel()
	const content = `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Target {
    attribute x : Integer = 0;
  }
  part def Host {
    part a : Target;
    part opt : Target[0..1];
    part c : Target;
    exhibit state machine {
      entry; then idle;
      state idle;
      junction split;
      state left;
      state right;
      transition first idle accept Go then split;
      transition first split do assign a.x := 1 then left;
      transition first split do assign opt.x := 2 then right;
    }
  }
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	ss, err := srv.OpenSession(parsed.ModelHash)
	if err != nil {
		t.Fatalf("OpenSession failed: %v", err)
	}
	id1, err := ss.Instantiate("Test::Host")
	if err != nil {
		t.Fatalf("Instantiate host1 failed: %v", err)
	}
	if acc, err := ss.Send(id1, "Test::Go", nil); err != nil || !acc.Accepted {
		t.Fatalf("Send Go failed: acc=%+v err=%v", acc, err)
	}
	if _, err := ss.Advance(0); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	inst1, err := ss.object(id1)
	if err != nil {
		t.Fatalf("object host1 failed: %v", err)
	}
	g1 := srv.instanceGraphToProto(ss.rt, inst1, ss.cached)
	byID := make(map[int64]*pb.Instance, len(g1.All))
	for _, c := range g1.All {
		byID[c.Id] = c
	}
	aID := g1.Root.FeatureValues["a"].GetValue().GetInstanceId()
	cID := g1.Root.FeatureValues["c"].GetValue().GetInstanceId()
	if got := byID[aID].FeatureValues["x"].GetOrderDependent(); got != 1 {
		t.Errorf("host1.a.x order_dependent = %d, want 1", got)
	}
	if got := byID[cID].FeatureValues["x"].GetOrderDependent(); got != 0 {
		t.Errorf("unrelated host1.c.x order_dependent = %d, want 0", got)
	}
}
