package grpc

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const exploreModel = `
package Race {
  private import ScalarValues::*;

  action race {
    attribute x : Integer = 0;
    first start;
    fork split;
    action a { assign x := 1; }
    action b { assign x := 2; }
    action c { assign x := 3; }
    join sync;
    done;
    succession first start then split;
    succession first split then a;
    succession first split then b;
    succession first split then c;
    succession first a then sync;
    succession first b then sync;
    succession first c then sync;
    succession first sync then done;
  }

  action straight {
    attribute n : Integer = 0;
    first start;
    action inc { assign n := n + 1; }
    done;
    succession first start then inc;
    succession first inc then done;
  }

  action def Race {
    out r : Integer = 0;
    first start;
    fork split;
    action a { assign r := 1; }
    action b { assign r := 2; }
    join sync;
    done;
    succession first start then split;
    succession first split then a;
    succession first split then b;
    succession first a then sync;
    succession first b then sync;
    succession first sync then done;
  }

  analysis raced {
    out r : Integer[1];
    perform action race : Race;
    return : Integer = r;
  }
}
`

const exploreSetupFailureModel = `
package Setup {
  action Broken {
    action a;
    action b;
    succession first a then b;
    succession first b then a;
  }

  state def NoInitial {
    state idle;
  }
}
`

const weightedExploreModel = `
package Weighted {
  private import ScalarValues::*;
  private import Stochastic::*;

  action choose {
    attribute selected : Integer = 0;
    first start;
    then decide select;
    first select then one { @Probability { p = 0.3; } }
    first select then two { @Probability { p = 0.7; } }
    action one { assign selected := 1; }
    then done;
    action two { assign selected := 2; }
    then done;
  }
}
`

func outcomeInts(t *testing.T, outcomes []*pb.Outcome, name string) []int64 {
	t.Helper()
	got := make([]int64, 0, len(outcomes))
	for _, o := range outcomes {
		val, ok := o.Outputs[name]
		if !ok {
			t.Fatalf("outcome %v carries no %q", o, name)
		}
		got = append(got, val.GetIntValue())
	}
	return got
}

// Under explore an action answers with every distinct outcome, its linearization
// count and a witness, in canonical order, and an ordinary run's fields stay empty.
func TestExploreActionOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, exploreModel, "explore-action")

	var first *pb.ExecuteActionResponse
	for i := 0; i < 2; i++ {
		resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Race::race", Schedule: "explore"})
		if err != nil || resp.Error != "" {
			t.Fatalf("ExecuteAction under explore: %v %q", err, resp.GetError())
		}
		if first == nil {
			first = resp
		} else if resp.String() != first.String() {
			t.Fatalf("second exploration answered\n%v\nthe first\n%v", resp, first)
		}
	}
	if len(first.Outputs) != 0 || len(first.Diagnostics) != 0 {
		t.Errorf("an explored run answered a single run's outputs %v / diagnostics %v", first.Outputs, first.Diagnostics)
	}
	x := first.Exploration
	if x == nil || !x.Complete || x.Runs != 6 || len(x.BudgetsHit) != 0 || x.RunsBudget != 1024 || x.DepthBudget != 64 {
		t.Fatalf("exploration status %v, want complete after 6 runs under the default budget", x)
	}
	if got := outcomeInts(t, first.Outcomes, "x"); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("outcomes x = %v, want [1 2 3]", got)
	}
	for _, o := range first.Outcomes {
		if o.Linearizations != 2 {
			t.Errorf("outcome x=%d reached by %d linearizations, want 2", o.Outputs["x"].GetIntValue(), o.Linearizations)
		}
		if len(o.Witness) == 0 || !strings.Contains(o.Witness[0], "first of") {
			t.Errorf("outcome x=%d witness %v, want token-order choices", o.Outputs["x"].GetIntValue(), o.Witness)
		}
		if o.Error != "" || o.FinalState != "" || len(o.StatesVisited) != 0 {
			t.Errorf("action outcome carries state or error fields: %v", o)
		}
		if o.Probability != 0 || o.ProbabilityRange != nil {
			t.Errorf("unweighted scheduler outcome carries probability fields: %v", o)
		}
		if choices := choiceDiagnostics(o.Diagnostics); len(choices) != len(o.Witness) {
			t.Errorf("outcome reports %d choice diagnostics for %d witness choices", len(choices), len(o.Witness))
		}
	}
	if x.FailedLinearizations != 0 || x.ProbabilitiesLowerBound {
		t.Errorf("unweighted exploration status = %v, want zero failures and no bounded probabilities", x)
	}
}

func TestExploreSetupFailureIsReturnedInTheResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, exploreSetupFailureModel, "explore-setup-failure")

	action, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "Setup::Broken", Schedule: "explore",
	})
	if err != nil || action == nil || action.Error == "" ||
		len(action.Outcomes) != 0 || action.Exploration != nil {
		t.Errorf("ExecuteAction setup failure = %v, %v; want response error without outcomes/status", action, err)
	}

	state, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
		ModelHash: hash, StateMachineSymbolId: "Setup::NoInitial", Schedule: "explore",
	})
	if err != nil || state == nil || state.Error == "" ||
		len(state.Outcomes) != 0 || state.Exploration != nil {
		t.Errorf("ExecuteState setup failure = %v, %v; want response error without outcomes/status", state, err)
	}
}

func TestExploreWeightedProbabilitiesAreCarriedOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, weightedExploreModel, "explore-weighted")

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "Weighted::choose", Schedule: "explore",
	})
	if err != nil || resp.Error != "" || resp.Exploration == nil || len(resp.Outcomes) != 2 {
		t.Fatalf("ExecuteAction weighted explore: %v %q", err, resp.GetError())
	}
	for i, want := range []float64{0.3, 0.7} {
		outcome := resp.Outcomes[i]
		if outcome.ProbabilityRange == nil ||
			math.Abs(outcome.ProbabilityRange.Min-want) > 1e-12 ||
			math.Abs(outcome.ProbabilityRange.Max-want) > 1e-12 ||
			math.Abs(outcome.Probability-want) > 1e-12 {
			t.Errorf("outcome %d = %v, want exact model probability %v", i, outcome, want)
		}
	}
}

// A behavior with no choice point explores in one run; a budget hit is reported
// as incomplete, naming the budget, never as an error.
func TestExploreBudgetsOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, exploreModel, "explore-budget")

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Race::straight", Schedule: "explore"})
	if err != nil || resp.Error != "" {
		t.Fatalf("ExecuteAction straight: %v %q", err, resp.GetError())
	}
	if x := resp.Exploration; !x.Complete || x.Runs != 1 || len(resp.Outcomes) != 1 || len(resp.Outcomes[0].Witness) != 0 {
		t.Errorf("no-choice exploration: %v, outcomes %v; want one complete run with an empty witness", x, resp.Outcomes)
	}

	for _, test := range []struct {
		schedule, budget string
		runs             int32
	}{
		{"explore:runs=2", "runs", 2},
		{"explore:depth=0", "depth", 1},
		{"explore:depth=1,runs=1", "runs,depth", 1},
	} {
		resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Race::race", Schedule: test.schedule})
		if err != nil || resp.Error != "" {
			t.Fatalf("ExecuteAction under %q: %v %q", test.schedule, err, resp.GetError())
		}
		x := resp.Exploration
		if x.Complete || x.Runs != test.runs || strings.Join(x.BudgetsHit, ",") != test.budget {
			t.Errorf("under %q status %v, want incomplete on %s after %d runs", test.schedule, x, test.budget, test.runs)
		}
		if len(resp.Outcomes) == 0 {
			t.Errorf("under %q no outcome of the runs made was reported", test.schedule)
		}
	}
}

// A state machine's outcomes carry the state it rests in and the states entered.
func TestExploreStateOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, scheduleModel, "explore-state")

	resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
		ModelHash: hash, StateMachineSymbolId: "Sched::Dispatcher", Events: []string{"Go"}, Schedule: "explore",
	})
	if err != nil || resp.Error != "" {
		t.Fatalf("ExecuteState under explore: %v %q", err, resp.GetError())
	}
	if x := resp.Exploration; !x.Complete || x.Runs != 2 {
		t.Fatalf("exploration status %v, want complete after 2 runs", x)
	}
	if len(resp.FinalContext) != 0 || len(resp.StatesVisited) != 0 || len(resp.Diagnostics) != 0 {
		t.Errorf("an explored run answered a single run's fields: %v", resp)
	}
	want := []struct{ final, visited, witness string }{
		{"high", "idle,high", "state idle on accept Go -> 2->high"},
		{"low", "idle,low", "state idle on accept Go -> 1->low"},
	}
	if len(resp.Outcomes) != len(want) {
		t.Fatalf("outcomes %v, want %d", resp.Outcomes, len(want))
	}
	for i, o := range resp.Outcomes {
		if o.FinalState != want[i].final || strings.Join(o.StatesVisited, ",") != want[i].visited || o.Linearizations != 1 {
			t.Errorf("outcome %d = %v, want final %s visiting %s once", i, o, want[i].final, want[i].visited)
		}
		if strings.Join(o.Witness, "; ") != want[i].witness {
			t.Errorf("outcome %d witness %q, want %q", i, strings.Join(o.Witness, "; "), want[i].witness)
		}
		if o.Outputs["level"].GetIntValue() != 8 {
			t.Errorf("outcome %d outputs %v, want level 8", i, o.Outputs)
		}
	}
}

// pairModel is two parts of one assembly talking through a connector: the
// ground hails the craft on creation, which only a craft made inside the pair hears.
const pairModel = `
package Wire {
  private import ScalarValues::*;
  item def Ping;
  port def Link { in item ping : Ping; }
  part def Ground {
    port p : ~Link;
    exhibit state hail { entry; then go; state go { entry send new Ping() via p; } }
  }
  part def Craft {
    port p : Link;
    attribute pinged : Boolean = false;
    exhibit state modes {
      entry; then waiting;
      state waiting;
      transition first waiting accept Ping via p then active;
      state active { entry assign pinged := true; }
    }
    action look { out seen : Boolean[1]; first start; then action read assign seen := pinged; then done; }
  }
  part def Pair {
    part ground : Ground;
    part craft : Craft;
    part spares : Craft[2];
    connect craft.p to ground.p;
  }
  part pair : Pair;
}
`

// A behavior performed on an object named by a path from a declaration runs on the
// object the path reaches inside an object of the declaration, so its assembly's
// connectors reach it; a machine the object exhibits is the one run. Under explore
// each run makes the object anew. A path naming no object fails the call, or the run.
func TestPerformOnANestedObjectOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, pairModel, "nested-performer")

	for _, tc := range []struct{ performer, final string }{
		{"Wire::pair.craft", "active"},
		{"Wire::pair::craft", "active"},
		{"Wire::pair.spares[1]", "waiting"},
		{"Wire::Pair::craft", "waiting"},
		{"Wire::Craft", "waiting"},
		{"", "waiting"},
	} {
		resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: "Wire::Craft::modes", PerformerSymbolId: tc.performer,
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("ExecuteState on %q: %v %q", tc.performer, err, resp.GetError())
		}
		if got := resp.StatesVisited; got[len(got)-1] != tc.final {
			t.Errorf("on %q visited %v, want to end in %s", tc.performer, got, tc.final)
		}
		x, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: "Wire::Craft::modes", PerformerSymbolId: tc.performer, Schedule: "explore",
		})
		if err != nil || x.Error != "" {
			t.Fatalf("explore on %q: %v %q", tc.performer, err, x.GetError())
		}
		if len(x.Outcomes) != 1 || x.Outcomes[0].FinalState != tc.final || !x.Exploration.Complete {
			t.Errorf("explored on %q: %v, want one outcome ending in %s", tc.performer, x.Outcomes, tc.final)
		}
		if tc.performer == "" {
			continue
		}
		if pinged, held := x.Outcomes[0].Outputs["this.pinged"]; !held || pinged.GetBoolValue() != (tc.final == "active") {
			t.Errorf("explored on %q outputs %v, want this.pinged = %v", tc.performer, x.Outcomes[0].Outputs, tc.final == "active")
		}
	}

	act, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "Wire::Craft::look", PerformerSymbolId: "Wire::pair.craft",
	})
	if err != nil || act.Error != "" || !act.Outputs["seen"].GetBoolValue() {
		t.Errorf("look on pair.craft: %v %q %v, want seen = true", err, act.GetError(), act.GetOutputs())
	}
	x, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "Wire::Craft::look", PerformerSymbolId: "Wire::pair.craft", Schedule: "explore",
	})
	if err != nil || x.Error != "" || len(x.Outcomes) != 1 || !x.Outcomes[0].Outputs["seen"].GetBoolValue() {
		t.Errorf("explored look on pair.craft: %v %q %v, want one outcome with seen = true", err, x.GetError(), x.GetOutcomes())
	} else if !x.Outcomes[0].Outputs["this.pinged"].GetBoolValue() {
		t.Errorf("explored look on pair.craft outputs %v, want this.pinged = true", x.Outcomes[0].Outputs)
	}

	for path, want := range map[string]string{
		"Wire::pair.tug":       `Wire::pair has no feature "tug"`,
		"Wire::pair.spares":    "spares of Wire::pair holds 2 objects: pick one by index",
		"Wire::pair.spares[3]": "spares[3] names none",
		"#1":                   "performer #1 names an object by id",
		"Wire::nobody.craft":   "symbol not found: Wire::nobody",
	} {
		resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: "Wire::Craft::modes", PerformerSymbolId: path,
		})
		if err != nil || !strings.Contains(resp.Error, want) {
			t.Errorf("on %s: %v %q, want %q", path, err, resp.GetError(), want)
		}
		x, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: "Wire::Craft::modes", PerformerSymbolId: path, Schedule: "explore",
		})
		if err != nil || len(x.Outcomes) != 1 || !strings.Contains(x.Outcomes[0].Error, want) {
			t.Errorf("explored on %s: %v %v, want the one failed outcome %q", path, err, x.GetOutcomes(), want)
		}
	}
}

// performerRaceModel is an object whose behaviors race two assignments to its own
// attribute and produce nothing else: only the object tells their outcomes apart.
const performerRaceModel = `
package Tank {
  private import ScalarValues::*;
  part def Tank {
    attribute level : Integer = 0;
    action fill {
      first start;
      fork split;
      action a { assign this.level := 1; }
      action b { assign this.level := 2; }
      join sync;
      done;
      succession first start then split;
      succession first split then a;
      succession first split then b;
      succession first a then sync;
      succession first b then sync;
      succession first sync then done;
    }
    state modes {
      entry; then filling;
      state filling { entry perform fill; }
    }
  }
  part tank : Tank;
}
`

// An explored behavior's outcomes carry the performer's attributes under `this.`,
// so two runs leaving the object differently are two outcomes, as the CLI tables them.
func TestExploredOutcomesCarryThePerformersAttributesOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, performerRaceModel, "performer-race")

	levels := func(outcomes []*pb.Outcome) []int64 {
		var got []int64
		for _, o := range outcomes {
			if o.Error != "" {
				t.Fatalf("outcome failed: %s", o.Error)
			}
			got = append(got, o.Outputs["this.level"].GetIntValue())
		}
		return got
	}
	act, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "Tank::Tank::fill", PerformerSymbolId: "Tank::tank", Schedule: "explore",
	})
	if err != nil || act.Error != "" {
		t.Fatalf("explore fill on tank: %v %q", err, act.GetError())
	}
	if got := levels(act.Outcomes); len(got) != 2 || got[0] != 1 || got[1] != 2 || !act.Exploration.Complete {
		t.Errorf("explored fill on tank: this.level over %v, want [1 2] complete: %v", got, act.Outcomes)
	}
	state, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
		ModelHash: hash, StateMachineSymbolId: "Tank::Tank::modes", PerformerSymbolId: "Tank::tank", Schedule: "explore",
	})
	if err != nil || state.Error != "" {
		t.Fatalf("explore modes on tank: %v %q", err, state.GetError())
	}
	if got := levels(state.Outcomes); len(got) != 2 || got[0] != 1 || got[1] != 2 || !state.Exploration.Complete {
		t.Errorf("explored modes on tank: this.level over %v, want [1 2] complete: %v", got, state.Outcomes)
	}
	for _, o := range state.Outcomes {
		if o.FinalState != "filling" {
			t.Errorf("explored modes on tank ends in %q, want filling", o.FinalState)
		}
	}
}

const performedActionModel = `
package Pump {
  private import ScalarValues::*;
  action def Fill { out poured : Integer[1]; }
  part def Pump {
    attribute level : Integer = 0;
    perform action fill : Fill {
      first start;
      then action pour { assign level := level + 1; then assign poured := level; }
      then done;
    }
  }
  part pump : Pump;
  part def Twin { perform action morning : Fill; perform action evening : Fill; }
  part twin : Twin;
}
`

// An action the performer already performs runs as that one performance, executed
// or explored, so it writes the object once; inputs for it are refused, as are
// objects performing it twice over.
func TestActionOnItsPerformerRunsOnceOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, performedActionModel, "performed-action")

	for _, action := range []string{"Pump::Pump::fill", "Pump::Fill"} {
		act, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: action, PerformerSymbolId: "Pump::pump",
		})
		if err != nil || act.Error != "" {
			t.Fatalf("%s on pump: %v %q", action, err, act.GetError())
		}
		if got := act.Outputs["poured"].GetIntValue(); got != 1 {
			t.Errorf("%s on pump poured %d, want 1: one performance", action, got)
		}
		x, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: action, PerformerSymbolId: "Pump::pump", Schedule: "explore",
		})
		if err != nil || x.Error != "" || len(x.Outcomes) != 1 || x.Outcomes[0].Error != "" {
			t.Fatalf("explored %s on pump: %v %q %v", action, err, x.GetError(), x.GetOutcomes())
		}
		if got := x.Outcomes[0].Outputs["this.level"].GetIntValue(); got != 1 {
			t.Errorf("explored %s on pump: this.level = %d, want 1: one performance", action, got)
		}
		if got := x.Outcomes[0].Outputs["poured"].GetIntValue(); got != 1 {
			t.Errorf("explored %s on pump: poured = %d, want 1", action, got)
		}
	}
	for _, tc := range []struct {
		action, performer, want string
		inputs                  map[string]*pb.Value
	}{
		{"Pump::Pump::fill", "Pump::pump", "inputs for a performed action", map[string]*pb.Value{"level": {Kind: &pb.Value_IntValue{IntValue: 3}}}},
		{"Pump::Fill", "Pump::twin", "ambiguous action: the object performs Fill as morning and evening", nil},
	} {
		act, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: tc.action, PerformerSymbolId: tc.performer, Inputs: tc.inputs,
		})
		if err != nil || !strings.Contains(act.Error, tc.want) {
			t.Errorf("%s on %s: %v %q, want %q", tc.action, tc.performer, err, act.GetError(), tc.want)
		}
		x, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: tc.action, PerformerSymbolId: tc.performer, Inputs: tc.inputs, Schedule: "explore",
		})
		if err != nil || len(x.Outcomes) != 1 || !strings.Contains(x.Outcomes[0].Error, tc.want) {
			t.Errorf("explored %s on %s: %v %v, want the one failed outcome %q", tc.action, tc.performer, err, x.GetOutcomes(), tc.want)
		}
	}
}

// An analysis case's outcomes carry its outputs and verdicts.
func TestExploreAnalysisOverTheWire(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, exploreModel, "explore-analysis")

	resp := runAnalysis(t, srv, &pb.RunAnalysisRequest{ModelHash: hash, SymbolId: "Race::raced", Schedule: "explore"})
	if resp.Error != "" {
		t.Fatalf("RunAnalysis under explore reported %q", resp.Error)
	}
	if x := resp.Exploration; !x.Complete || x.Runs != 2 {
		t.Fatalf("exploration status %v, want complete after 2 runs", x)
	}
	if len(resp.Outputs) != 0 || len(resp.Verdicts) != 0 || resp.Instances != nil {
		t.Errorf("an explored run answered a single run's fields: %v", resp)
	}
	if got := outcomeInts(t, resp.Outcomes, "r"); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("outcomes r = %v, want [1 2]", got)
	}
}

// A run that fails during exploration is an error outcome and counts toward
// the failed linearizations, without failing the RPC itself.
func TestExploreReportsAFailingRunAsAnOutcome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, `
package Fail {
  private import ScalarValues::*;
  action divide {
    attribute d : Integer = 1;
    attribute q : Rational = 0;
    first start;
    fork split;
    action zero { assign d := 0; }
    action one { assign d := 1; }
    join sync;
    action 'use' { assign q := 10 / d; }
    done;
    succession first start then split;
    succession first split then zero;
    succession first split then one;
    succession first zero then sync;
    succession first one then sync;
    succession first sync then 'use';
    succession first 'use' then done;
  }
}
`, "explore-error")

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Fail::divide", Schedule: "explore"})
	if err != nil || resp.Error != "" {
		t.Fatalf("ExecuteAction under explore: %v %q", err, resp.GetError())
	}
	if !resp.Exploration.Complete || resp.Exploration.Runs != 2 || len(resp.Outcomes) != 2 {
		t.Fatalf("exploration %v with outcomes %v, want 2 outcomes over 2 runs", resp.Exploration, resp.Outcomes)
	}
	if resp.Exploration.FailedLinearizations != 1 {
		t.Errorf("failed linearizations = %d, want 1", resp.Exploration.FailedLinearizations)
	}
	var failed, succeeded int
	for _, o := range resp.Outcomes {
		if o.Probability != 0 || o.ProbabilityRange != nil {
			t.Errorf("unweighted outcome carries probability fields: %v", o)
		}
		if o.Error != "" {
			failed++
			if !strings.Contains(o.Error, "action execution failed") || len(o.Outputs) != 0 {
				t.Errorf("error outcome %v, want the run's failure and no outputs", o)
			}
		} else {
			succeeded++
			if o.Outputs["q"].GetRealValue() != 10 {
				t.Errorf("outcome %v, want q = 10", o)
			}
		}
	}
	if failed != 1 || succeeded != 1 {
		t.Errorf("%d failed and %d succeeded outcomes, want one each: %v", failed, succeeded, resp.Outcomes)
	}
}

func TestExploreReportsActionStepMultiplicityRefusalAsOutcome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, `
package StepMultiplicity {
  action Rep {
    first start then a;
    action a[0..*];
    then done;
  }
}
`, "step-multiplicity")

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
		ModelHash: hash, ActionSymbolId: "StepMultiplicity::Rep", Schedule: "explore",
	})
	if err != nil {
		t.Fatalf("ExecuteAction under explore: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("response error = %q, want a run outcome", resp.Error)
	}
	if resp.Exploration == nil || !resp.Exploration.Complete || len(resp.Outcomes) != 1 ||
		resp.Exploration.FailedLinearizations != 1 {
		t.Fatalf("exploration %v with outcomes %v, want one failed outcome", resp.Exploration, resp.Outcomes)
	}
	if !strings.Contains(resp.Outcomes[0].Error, "unsupported action step multiplicity") {
		t.Errorf("outcome error = %q, want the action-step-multiplicity refusal", resp.Outcomes[0].Error)
	}
}

// Exploring needs the schedule_explore capability on every RPC carrying the
// field; the other policies need only schedule.
func TestExploreIsUnimplementedWithoutItsCapability(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewServiceWithout(t, CapabilityScheduleExplore)
	hash := mustVerifyModel(t, srv, scheduleModel, "explore-capability")

	calls := map[string]func(schedule string) error{
		"ExecuteAction": func(schedule string) error {
			_, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Sched::tally", Schedule: schedule})
			return err
		},
		"ExecuteState": func(schedule string) error {
			_, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{ModelHash: hash, StateMachineSymbolId: "Sched::Dispatcher", Schedule: schedule})
			return err
		},
		"RunAnalysis": func(schedule string) error {
			_, err := srv.RunAnalysis(ctx, &pb.RunAnalysisRequest{ModelHash: hash, SymbolId: "Sched::forked", Schedule: schedule})
			return err
		},
	}
	for name, call := range calls {
		for _, schedule := range []string{"explore", "explore:runs=3"} {
			err := call(schedule)
			if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), CapabilityScheduleExplore) {
				t.Errorf("%s under %q without %s: %v, want UNIMPLEMENTED naming it", name, schedule, CapabilityScheduleExplore, err)
			}
		}
		if err := call("seed:2"); err != nil {
			t.Errorf("%s under seed:2 without %s: %v", name, CapabilityScheduleExplore, err)
		}
	}
	info, err := srv.GetServerInfo(ctx, &pb.ServerInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range info.Capabilities {
		if c == CapabilityScheduleExplore {
			t.Errorf("capabilities %v advertise %s, which the service withholds", info.Capabilities, c)
		}
	}
}

// A caller that has gone away fails the call with its own error, whether the
// behavior was to run once or be explored; neither is a failed run or an unmet
// precondition.
func TestExecuteActionCanceledCallerFailsTheCall(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, exploreModel, "explore-canceled")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, schedule := range []string{"", "explore"} {
		resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Race::race", Schedule: schedule})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("schedule %q: err = %v; want context.Canceled", schedule, err)
		}
		if resp != nil {
			t.Errorf("schedule %q: a canceled call answered %v; want no response", schedule, resp)
		}
	}
}

// roadModel has two cars differing only in speed, each exhibiting a machine whose
// guards and entry actions read and write the car, and a truck performing the same
// machine definition through its `in ref` parameter.
const roadModel = `
package Road {
  private import ScalarValues::*;
  part def Vehicle {
    attribute speed : Integer default 0;
    attribute seen : Integer default -1;
    attribute shifted : Integer default -1;
    attribute logged : Integer default -1;
  }
  state def Mode {
    in ref vehicle : Vehicle[1];
    entry; then idle;
    state idle;
    transition first idle if vehicle.speed > 5 then fast;
    transition first idle if vehicle.speed <= 5 then slow;
    state fast { entry assign vehicle.seen := vehicle.speed * 10; }
    state slow { entry assign vehicle.seen := vehicle.speed; }
  }
  part def Car :> Vehicle {
    exhibit state gear {
      entry; then idle;
      state idle;
      transition first idle if speed > 5 then fast;
      transition first idle if speed <= 5 then slow;
      state fast { entry assign shifted := speed * 10; }
      state slow { entry assign shifted := speed; }
    }
    exhibit state mode : Mode;
    action rate {
      out rated : Integer;
      first start;
      then action read { assign rated := speed * 2; assign logged := speed + 1; }
      then done;
    }
  }
  part def Truck :> Vehicle;
  part slowCar : Car { attribute :>> speed = 2; }
  part fastCar : Car { attribute :>> speed = 9; }
  part truck : Truck { attribute :>> speed = 8; }
}
`

// A machine run on a performer takes its guards against the performer's feature
// values and writes the performer, executed or explored; the final context, like
// an explored outcome's outputs, reports the performer's attributes under `this.`.
func TestStateMachineRunsOnItsPerformerOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, roadModel, "state-performer")

	for _, tc := range []struct {
		machine, performer, final, feature string
		want                               int64
	}{
		{"Road::Car::gear", "Road::slowCar", "slow", "shifted", 2},
		{"Road::Car::gear", "Road::fastCar", "fast", "shifted", 90},
		{"Road::Mode", "Road::slowCar", "slow", "seen", 2},
		{"Road::Mode", "Road::fastCar", "fast", "seen", 90},
		{"Road::Car::mode", "Road::fastCar", "fast", "seen", 90},
		{"Road::Mode", "Road::truck", "fast", "seen", 80},
	} {
		resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: tc.machine, PerformerSymbolId: tc.performer,
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("%s on %s: %v %q", tc.machine, tc.performer, err, resp.GetError())
		}
		if got := resp.StatesVisited; len(got) == 0 || got[len(got)-1] != tc.final {
			t.Errorf("%s on %s visited %v, want to end in %s", tc.machine, tc.performer, got, tc.final)
		}
		if got, held := resp.FinalContext["this."+tc.feature]; !held || got.GetIntValue() != tc.want {
			t.Errorf("%s on %s final context %v, want this.%s = %d", tc.machine, tc.performer, resp.FinalContext, tc.feature, tc.want)
		}
		x, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
			ModelHash: hash, StateMachineSymbolId: tc.machine, PerformerSymbolId: tc.performer, Schedule: "explore",
		})
		if err != nil || x.Error != "" || len(x.Outcomes) != 1 {
			t.Fatalf("explored %s on %s: %v %q %v", tc.machine, tc.performer, err, x.GetError(), x.GetOutcomes())
		}
		outcome := x.Outcomes[0]
		if outcome.FinalState != tc.final {
			t.Errorf("explored %s on %s rests in %q, want %s", tc.machine, tc.performer, outcome.FinalState, tc.final)
		}
		if len(outcome.Outputs) != len(resp.FinalContext) {
			t.Errorf("explored %s on %s outputs %v, want the executed final context %v", tc.machine, tc.performer, outcome.Outputs, resp.FinalContext)
		}
		for name, value := range resp.FinalContext {
			if got, held := outcome.Outputs[name]; !held || !proto.Equal(got, value) {
				t.Errorf("explored %s on %s: %s = %v, want the executed %v", tc.machine, tc.performer, name, got, value)
			}
		}
	}

	resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{ModelHash: hash, StateMachineSymbolId: "Road::Mode"})
	if err != nil || resp.Error != "" {
		t.Fatalf("Road::Mode alone: %v %q", err, resp.GetError())
	}
	for name := range resp.FinalContext {
		if strings.HasPrefix(name, "this.") {
			t.Errorf("Road::Mode alone reports %s: no object performs it", name)
		}
	}
}

// An action run on a performer reads and writes the performer's features and,
// executed, reports the performer's attributes in performer_attributes keyed as
// its explored outcome's outputs key them, leaving outputs its parameters alone.
func TestActionRunReportsItsPerformerOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, roadModel, "action-performer")

	for _, tc := range []struct {
		performer     string
		rated, logged int64
	}{
		{"Road::slowCar", 4, 3},
		{"Road::fastCar", 18, 10},
	} {
		resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: "Road::Car::rate", PerformerSymbolId: tc.performer,
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("rate on %s: %v %q", tc.performer, err, resp.GetError())
		}
		if soleElement(t, "rated", resp.Outputs["rated"]).GetIntValue() != tc.rated {
			t.Errorf("rate on %s outputs %v, want rated = [%d]", tc.performer, resp.Outputs, tc.rated)
		}
		for name := range resp.Outputs {
			if strings.HasPrefix(name, "this.") {
				t.Errorf("rate on %s reports %s among its outputs", tc.performer, name)
			}
		}
		if got, held := resp.PerformerAttributes["this.logged"]; !held || got.GetIntValue() != tc.logged {
			t.Errorf("rate on %s performer attributes %v, want this.logged = %d", tc.performer, resp.PerformerAttributes, tc.logged)
		}
		x, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: "Road::Car::rate", PerformerSymbolId: tc.performer, Schedule: "explore",
		})
		if err != nil || x.Error != "" || len(x.Outcomes) != 1 {
			t.Fatalf("explored rate on %s: %v %q %v", tc.performer, err, x.GetError(), x.GetOutcomes())
		}
		if len(x.PerformerAttributes) != 0 {
			t.Errorf("explored rate on %s reports performer attributes %v beside its outcomes", tc.performer, x.PerformerAttributes)
		}
		outcome := x.Outcomes[0]
		if len(outcome.Outputs) != len(resp.Outputs)+len(resp.PerformerAttributes) {
			t.Errorf("explored rate on %s outputs %v, want the executed %v and %v", tc.performer, outcome.Outputs, resp.Outputs, resp.PerformerAttributes)
		}
		for _, run := range []map[string]*pb.Value{resp.Outputs, resp.PerformerAttributes} {
			for name, value := range run {
				if got, held := outcome.Outputs[name]; !held || !proto.Equal(got, value) {
					t.Errorf("explored rate on %s: %s = %v, want the executed %v", tc.performer, name, got, value)
				}
			}
		}
	}

	resp, err := srv.ExecuteAction(ctx, &pb.ExecuteActionRequest{ModelHash: hash, ActionSymbolId: "Road::Car::rate"})
	if err != nil || !strings.Contains(resp.GetError(), "needs an object of Road::Vehicle") {
		t.Fatalf("rate alone: %v %q, want it refused for writing a car's logged with no car", err, resp.GetError())
	}
	if len(resp.PerformerAttributes) != 0 {
		t.Errorf("rate alone reports performer attributes %v: no object performs it", resp.PerformerAttributes)
	}
	for name := range resp.Outputs {
		if strings.HasPrefix(name, "this.") {
			t.Errorf("rate alone reports %s", name)
		}
	}
}

// coverageModel is a machine whose two orders reach one outcome through viaA
// and through viaB; the witness enters viaA, the coverage carries viaB too.
const coverageModel = `
package Cov {
  part def M {
    exhibit state run {
      entry; then s0;
      state s0;
      transition first s0 then viaA;
      transition first s0 then viaB;
      state viaA;
      transition first viaA then fin;
      state viaB;
      transition first viaB then fin;
      state fin;
    }
  }
  part def Sys {
    part m : M;
    exhibit state judge { entry; then watching; state watching; }
  }
  part sys : Sys;
}
`

func TestExploreCoverageOverTheWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, coverageModel, "explore-coverage")

	advance := 5.0
	resp, err := srv.ExecuteState(ctx, &pb.ExecuteStateRequest{
		ModelHash: hash, StateMachineSymbolId: "Cov::Sys::judge", PerformerSymbolId: "Cov::sys", Schedule: "explore", Advance: &advance,
	})
	if err != nil || resp.Error != "" {
		t.Fatalf("ExecuteState under explore: %v %q", err, resp.GetError())
	}
	x := resp.Exploration
	if !x.Complete || x.Runs != 2 || len(resp.Outcomes) != 1 || resp.Outcomes[0].Linearizations != 2 {
		t.Fatalf("exploration status %v with %d outcomes, want one outcome of 2 runs", x, len(resp.Outcomes))
	}
	states := coverageTexts(x.Coverage.States)
	wantStates := []string{
		"Cov::sys#1.judge: watching (Cov::Sys::judge::watching) 2",
		"Cov::sys#1.m.run: fin (Cov::M::run::fin) 2",
		"Cov::sys#1.m.run: s0 (Cov::M::run::s0) 2",
		"Cov::sys#1.m.run: viaA (Cov::M::run::viaA) 1",
		"Cov::sys#1.m.run: viaB (Cov::M::run::viaB) 1",
	}
	if !slices.Equal(states, wantStates) {
		t.Errorf("states entered %q\nwant %q", states, wantStates)
	}
	transitions := coverageTexts(x.Coverage.Transitions)
	wantTransitions := []string{
		"Cov::sys#1.m.run: s0 -> viaA (Cov::M::run::s0 -> viaA) 1",
		"Cov::sys#1.m.run: s0 -> viaB (Cov::M::run::s0 -> viaB) 1",
		"Cov::sys#1.m.run: viaA -> fin (Cov::M::run::viaA -> fin) 1",
		"Cov::sys#1.m.run: viaB -> fin (Cov::M::run::viaB -> fin) 1",
	}
	if !slices.Equal(transitions, wantTransitions) {
		t.Errorf("transitions taken %q\nwant %q", transitions, wantTransitions)
	}
}

func coverageTexts(entries []*pb.CoverageEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, fmt.Sprintf("%s (%s) %d", e.Path, e.Declaration, e.Runs))
	}
	return out
}
