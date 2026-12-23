package grpc

import (
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// calcFootprintMatrixCases exercises calc inheritance shapes, argument styles,
// rename depths, and result sources against constant and live-read counts.
func calcFootprintMatrixCases() []orderMatrixCase {
	return []orderMatrixCase{
		{
			name: "calc_multiparent_positional_binding_order_both_slots",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute firstSupplied : Integer = 0;
    attribute secondDefaultLive : Integer = 0;
    attribute reverseFirstSupplied : Integer = 0;
    attribute bothSupplied : Integer = 0;
    calc def Left {
      in a : Integer default = x + 1;
    }
    calc def Right {
      in b : Integer default = 9;
    }
    calc def LeftLive {
      in a : Integer default = 9;
    }
    calc def RightLive {
      in b : Integer default = x + 1;
    }
    calc def PickFirst :> Left, Right {
      return result : Integer = a;
    }
    calc def PickSecond :> LeftLive, RightLive {
      return result : Integer = b;
    }
    calc def ReverseFirst :> RightLive, LeftLive {
      return result : Integer = b;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign firstSupplied := PickFirst(5);
        assign secondDefaultLive := PickSecond(5);
        assign reverseFirstSupplied := ReverseFirst(5);
        assign bothSupplied := PickSecond(5, 6);
      } then done;
      transition first s1b accept Step do action {
        assign firstSupplied := PickFirst(5);
        assign secondDefaultLive := PickSecond(5);
        assign reverseFirstSupplied := ReverseFirst(5);
        assign bothSupplied := PickSecond(5, 6);
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "firstSupplied", wantCount: 0},
				{root: 0, path: "secondDefaultLive", wantCount: 1},
				{root: 0, path: "reverseFirstSupplied", wantCount: 0},
				{root: 0, path: "bothSupplied", wantCount: 0},
			},
		},
		{
			name: "calc_shared_base_sibling_call_vs_true_recursion",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute siblingConst : Integer = 0;
    attribute siblingLive : Integer = 0;
    calc def Base {
      return result : Integer = x + 1;
    }
    calc def HelperConst :> Base {
      return :>> result = 7;
    }
    calc def HelperLive :> Base {
      return :>> result = x + 2;
    }
    calc def CallerConst :> Base {
      return :>> result = HelperConst();
    }
    calc def CallerLive :> Base {
      return :>> result = HelperLive();
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign siblingConst := CallerConst();
        assign siblingLive := CallerLive();
      } then done;
      transition first s1b accept Step do action {
        assign siblingConst := CallerConst();
        assign siblingLive := CallerLive();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "siblingConst", wantCount: 0},
				{root: 0, path: "siblingLive", wantCount: 1},
			},
		},
		{
			name: "calc_result_initializer_over_inherited_constant_stays_constant",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute initOverConst : Integer = 0;
    attribute initOverLive : Integer = 0;
    attribute usageInitOverConst : Integer = 0;
    calc def ConstBase {
      return result : Integer = 7;
    }
    calc def InitOverConst :> ConstBase {
      return :>> result := x + 1;
    }
    calc def LiveBase {
      return result : Integer = x + 1;
    }
    calc def InitOverLive :> LiveBase {
      return :>> result := 0;
    }
    calc usageOverConst : ConstBase {
      return :>> result := x + 1;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign initOverConst := InitOverConst();
        assign initOverLive := InitOverLive();
        assign usageInitOverConst := usageOverConst();
      } then done;
      transition first s1b accept Step do action {
        assign initOverConst := InitOverConst();
        assign initOverLive := InitOverLive();
        assign usageInitOverConst := usageOverConst();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "initOverConst", wantCount: 0},
				{root: 0, path: "initOverLive", wantCount: 1},
				{root: 0, path: "usageInitOverConst", wantCount: 0},
			},
		},
		{
			name: "calc_named_arg_renamed_input_one_and_two_steps",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute oneStepNamed : Integer = 0;
    attribute oneStepDefault : Integer = 0;
    attribute twoStepNamed : Integer = 0;
    attribute twoStepDefault : Integer = 0;
    attribute twoStepPositional : Integer = 0;
    calc def Base {
      in p : Integer default = x + 1;
      return result : Integer = p;
    }
    calc def Mid :> Base {
      in q :>> p;
    }
    calc def Leaf :> Mid {
      in r :>> q;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign oneStepNamed := Mid(q = 7);
        assign oneStepDefault := Mid();
        assign twoStepNamed := Leaf(r = 7);
        assign twoStepDefault := Leaf();
        assign twoStepPositional := Leaf(7);
      } then done;
      transition first s1b accept Step do action {
        assign oneStepNamed := Mid(q = 7);
        assign oneStepDefault := Mid();
        assign twoStepNamed := Leaf(r = 7);
        assign twoStepDefault := Leaf();
        assign twoStepPositional := Leaf(7);
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "oneStepNamed", wantCount: 0},
				{root: 0, path: "oneStepDefault", wantCount: 1},
				{root: 0, path: "twoStepNamed", wantCount: 0},
				{root: 0, path: "twoStepDefault", wantCount: 1},
				{root: 0, path: "twoStepPositional", wantCount: 0},
			},
		},
		{
			name: "calc_transitive_member_rename_constant_and_live",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute leafConst : Integer = 0;
    attribute leafLive : Integer = 0;
    attribute diamondTransitiveConst : Integer = 0;
    attribute diamondTransitiveLive : Integer = 0;
    calc def Base {
      attribute a : Integer = x + 1;
      return result : Integer = a;
    }
    calc def Mid :> Base {
      attribute b :>> a;
    }
    calc def LeafConst :> Mid {
      attribute c :>> b = 7;
    }
    calc def LeafLive :> Mid {
      attribute c :>> b = x + 3;
    }
    calc def Side :> Base {
      attribute d : Integer = 1;
    }
    calc def DiamondConst :> Side, LeafConst {
    }
    calc def DiamondLive :> Side, LeafLive {
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign leafConst := LeafConst();
        assign leafLive := LeafLive();
        assign diamondTransitiveConst := DiamondConst();
        assign diamondTransitiveLive := DiamondLive();
      } then done;
      transition first s1b accept Step do action {
        assign leafConst := LeafConst();
        assign leafLive := LeafLive();
        assign diamondTransitiveConst := DiamondConst();
        assign diamondTransitiveLive := DiamondLive();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "leafConst", wantCount: 0},
				{root: 0, path: "leafLive", wantCount: 1},
				{root: 0, path: "diamondTransitiveConst", wantCount: 0},
				{root: 0, path: "diamondTransitiveLive", wantCount: 1},
			},
		},
		{
			name: "calc_chained_input_defaults_named_and_positional",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute bothDefaults : Integer = 0;
    attribute supplyOuter : Integer = 0;
    attribute supplyInner : Integer = 0;
    calc def Chained {
      in p : Integer default = x + 1;
      in r : Integer default = p + 1;
      return result : Integer = r;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign bothDefaults := Chained();
        assign supplyOuter := Chained(r = 5);
        assign supplyInner := Chained(p = 5);
      } then done;
      transition first s1b accept Step do action {
        assign bothDefaults := Chained();
        assign supplyOuter := Chained(r = 5);
        assign supplyInner := Chained(p = 5);
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "bothDefaults", wantCount: 1},
				{root: 0, path: "supplyOuter", wantCount: 0},
				{root: 0, path: "supplyInner", wantCount: 0},
			},
		},
		{
			name: "calc_unrelated_qualified_read_does_not_trigger_unused_default",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Peer {
    attribute p : Integer = 7;
  }
  part def Host {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    part peer : Peer;
    calc def Leaf {
      in p : Integer default = x + 1;
      return result : Integer = peer.p;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do assign fixed := Leaf() then done;
      transition first s1b accept Step do assign fixed := Leaf() then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "fixed", wantCount: 0},
			},
		},
		{
			name: "calc_colliding_short_name_does_not_mask_live_default",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute liveNamed : Integer = 0;
    attribute suppliedNamed : Integer = 0;
    attribute suppliedBoth : Integer = 0;
    calc def Base {
      in <slot> a : Integer default = x + 1;
      in b : Integer default = 2;
      return result : Integer = a;
    }
    calc def Leaf :> Base {
      in slot :>> b;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign liveNamed := Leaf(slot = 5);
        assign suppliedNamed := Leaf(a = 5);
        assign suppliedBoth := Leaf(5, 6);
      } then done;
      transition first s1b accept Step do action {
        assign liveNamed := Leaf(slot = 5);
        assign suppliedNamed := Leaf(a = 5);
        assign suppliedBoth := Leaf(5, 6);
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "liveNamed", wantCount: 1},
				{root: 0, path: "suppliedNamed", wantCount: 0},
				{root: 0, path: "suppliedBoth", wantCount: 0},
			},
		},
		{
			name: "calc_recursive_if_branch_does_not_overflow_and_stays_dynamic",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute val : Integer = 0;
    calc def Walk {
      in n : Integer = 0;
      attribute tmp : Integer = 7;
      if n > 0 {
        assign tmp := Walk(n - 1);
      }
      return result : Integer = tmp;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do assign val := Walk(0) then done;
      transition first s1b accept Step do assign val := Walk(0) then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "val", wantCount: 1},
			},
		},
		{
			name: "calc_bound_out_parameter_keeps_order_dependence",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute outLive : Integer = 0;
    attribute outConst : Integer = 0;
    calc def OutLive {
      out y : Integer = x + 1;
    }
    calc def OutConst {
      out y : Integer = 7;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign outLive := OutLive();
        assign outConst := OutConst();
      } then done;
      transition first s1b accept Step do action {
        assign outLive := OutLive();
        assign outConst := OutConst();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "outLive", wantCount: 1},
				{root: 0, path: "outConst", wantCount: 0},
			},
		},
		{
			name: "calc_body_write_to_enclosing_feature_keeps_conflict",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def Mutate {
      assign x := 2;
      return result : Integer = 7;
    }
    exhibit state machine parallel {
      state left {
        entry; then l0;
        state l0; state l1;
        transition first l0 accept Go do assign fixed := Mutate() then l1;
      }
      state right {
        entry; then r0;
        state r0; state r1;
        transition first r0 accept Go do assign x := 1 then r1;
      }
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 2},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "fixed", wantCount: 0},
			},
		},
		{
			name: "calc_unused_out_binding_vs_read_and_returned_out",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute unusedOut : Integer = 0;
    attribute readOut : Integer = 0;
    attribute soleOut : Integer = 0;
    calc def ConstUnusedOut {
      out aux : Integer = x + 1;
      return result : Integer = 7;
    }
    calc def ReadAuxOut {
      out aux : Integer = x + 1;
      return result : Integer = aux;
    }
    calc def SoleOut {
      out y : Integer = x + 1;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign unusedOut := ConstUnusedOut();
        assign readOut := ReadAuxOut();
        assign soleOut := SoleOut();
      } then done;
      transition first s1b accept Step do action {
        assign unusedOut := ConstUnusedOut();
        assign readOut := ReadAuxOut();
        assign soleOut := SoleOut();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "unusedOut", wantCount: 0},
				{root: 0, path: "readOut", wantCount: 1},
				{root: 0, path: "soleOut", wantCount: 1},
			},
		},
		{
			name: "calc_local_write_shadowing_enclosing_feature_no_false_conflict",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def LocalShadow {
      attribute x : Integer = 0;
      assign x := 6;
      return result : Integer = 7;
    }
    exhibit state machine parallel {
      state left {
        entry; then l0;
        state l0; state l1;
        transition first l0 accept Go do assign fixed := LocalShadow() then l1;
      }
      state right {
        entry; then r0;
        state r0; state r1;
        transition first r0 accept Go do assign x := 1 then r1;
      }
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 2},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 0},
				{root: 0, path: "fixed", wantCount: 0},
			},
		},
		{
			name: "calc_output_selection_fallthrough_table",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute condNoElseLive : Integer = 0;
    attribute condNoElseEarlyReturnOverMark : Integer = 0;
    attribute condNoElseConst : Integer = 0;
    attribute bothArmsReturnConst : Integer = 0;
    attribute bothArmsOneLive : Integer = 0;
    attribute oneArmFallthroughLive : Integer = 0;
    attribute nestedBothReturnConst : Integer = 0;
    attribute loopFallthroughLive : Integer = 0;
    attribute forLoopFallthroughLive : Integer = 0;
    attribute postTestLoopAlwaysReturnConst : Integer = 0;
    attribute postTestLoopIfElseReturnConst : Integer = 0;
    attribute postTestLoopFallthroughLive : Integer = 0;
    attribute postTestLoopLiveReturn : Integer = 0;
    attribute postTestLoopUnreachableUntilGuard : Integer = 0;
    attribute postTestLoopLiveUntilGuard : Integer = 0;
    attribute readAfterUnconditionalReturn : Integer = 0;
    attribute unorderedCompoundReturnRead : Integer = 0;
    attribute sequencedCompoundReturnRead : Integer = 0;
    attribute nestedIfThenSequenced : Integer = 0;
    attribute nestedElseThenSequenced : Integer = 0;
    attribute nestedWhileThenSequenced : Integer = 0;
    attribute nestedForThenSequenced : Integer = 0;
    attribute nestedLoopUntilThenSequenced : Integer = 0;
    attribute deepNestedThenSequenced : Integer = 0;
    attribute declBarrierDirectLive : Integer = 0;
    attribute declBarrierInterveningAssign : Integer = 0;
    attribute nestedIfDeclBarrier : Integer = 0;
    attribute nestedLoopDeclBarrier : Integer = 0;
    attribute recThenSelf : Integer = 0;
    attribute recThenMutual : Integer = 0;
    attribute analysisThenConst : Integer = 0;
    attribute analysisThenLive : Integer = 0;
    attribute ifTrueReturnConst : Integer = 0;
    attribute ifFalseElseReturnConst : Integer = 0;
    attribute whileFalseDeadLiveBody : Integer = 0;
    attribute whileTrueReturnConst : Integer = 0;
    attribute ifConstExprOverMark : Integer = 0;
    attribute liveLocalInitUnusedOverMark : Integer = 0;
    attribute liveLocalInitUsed : Integer = 0;
    attribute inheritedFallthroughLive : Integer = 0;
    calc def CondNoElseLive {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      if n > 0 {
        return : Integer = 7;
      }
    }
    calc def CondNoElseConst {
      in n : Integer = 0;
      out aux : Integer = 7;
      if n > 0 {
        return : Integer = 8;
      }
    }
    calc def BothArmsReturnConst {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      if n > 0 {
        return : Integer = 7;
      } else {
        return : Integer = 8;
      }
    }
    calc def BothArmsOneLive {
      in n : Integer = 0;
      out aux : Integer = 7;
      if n > 0 {
        return : Integer = 7;
      } else {
        return : Integer = x + 1;
      }
    }
    calc def OneArmFallthroughLive {
      in n : Integer = 0;
      attribute t : Integer = 0;
      out aux : Integer = x + 1;
      if n > 0 {
        return : Integer = 7;
      } else {
        assign t := 1;
      }
    }
    calc def NestedBothReturnConst {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      if n > 0 {
        if n > 1 {
          return : Integer = 7;
        } else {
          return : Integer = 8;
        }
      } else {
        return : Integer = 9;
      }
    }
    calc def LoopFallthroughLive {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      while n > 0 {
        return : Integer = 7;
      }
    }
    calc def ForLoopFallthroughLive {
      out aux : Integer = x + 1;
      for i in (1, 2) {
        if i > 10 {
          return : Integer = 7;
        }
      }
    }
    calc def PostTestLoopAlwaysReturnConst {
      out aux : Integer = x + 1;
      loop {
        return : Integer = 7;
      } until true;
    }
    calc def PostTestLoopIfElseReturnConst {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      loop {
        if n > 0 {
          return : Integer = 7;
        } else {
          return : Integer = 8;
        }
      } until true;
    }
    calc def PostTestLoopFallthroughLive {
      in n : Integer = 0;
      out aux : Integer = x + 1;
      loop {
        if n > 0 {
          return : Integer = 7;
        }
      } until true;
    }
    calc def PostTestLoopLiveReturn {
      out aux : Integer = 7;
      loop {
        return : Integer = x + 1;
      } until true;
    }
    calc def PostTestLoopUnreachableUntilGuard {
      loop {
        return : Integer = 7;
      } until x > 0;
    }
    calc def PostTestLoopLiveUntilGuard {
      attribute i : Integer := 0;
      loop {
        assign i := i + 1;
      } until i >= x;
      return : Integer = i;
    }
    calc def ReadAfterUnconditionalReturn {
      in n : Integer = 0;
      attribute t : Integer = 0;
      if n > 0 {
        return : Integer = 7;
        assign t := x + 1;
      } else {
        return : Integer = 8;
      }
    }
    calc def UnorderedCompoundReturnRead {
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      assign q := x;
    }
    calc def SequencedCompoundReturnRead {
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      then assign q := x;
    }
    calc def NestedIfThenSequenced {
      attribute q : Integer := 0;
      if true {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        then assign q := x;
      }
    }
    calc def NestedElseThenSequenced {
      attribute q : Integer := 0;
      if false {
        return : Integer = 0;
      } else {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        then assign q := x;
      }
    }
    calc def NestedWhileThenSequenced {
      attribute q : Integer := 0;
      while true {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        then assign q := x;
      }
    }
    calc def NestedForThenSequenced {
      attribute q : Integer := 0;
      for i in 1..1 {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        then assign q := x;
      }
      return : Integer = 7;
    }
    calc def NestedLoopUntilThenSequenced {
      attribute q : Integer := 0;
      loop {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        then assign q := x;
      } until x > 0;
    }
    calc def DeepNestedThenSequenced {
      attribute q : Integer := 0;
      if true {
        while true {
          if q > 0 {
            return : Integer = q;
          } else {
            return : Integer = 7;
          }
          then assign q := x;
        }
      }
    }
    calc def DeclBarrierDirectLive {
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      attribute dead : Integer := x;
    }
    calc def DeclBarrierInterveningAssign {
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      attribute barrier : Integer := 0;
      assign q := x;
    }
    calc def NestedIfDeclBarrier {
      attribute q : Integer := 0;
      if true {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        attribute dead : Integer := x;
      }
    }
    calc def NestedLoopDeclBarrier {
      attribute q : Integer := 0;
      loop {
        if q > 0 {
          return : Integer = q;
        } else {
          return : Integer = 7;
        }
        attribute barrier : Integer := 0;
        assign q := x;
      } until x > 0;
    }
    calc def RecThenSelf {
      in n : Integer = 0;
      attribute t : Integer := 0;
      if n > 0 {
        assign t := 1;
        then assign t := RecThenSelf(n - 1);
      } else {
        assign t := x;
      }
      return : Integer = t;
    }
    calc def MutAThen {
      in n : Integer = 0;
      attribute t : Integer := 0;
      if n > 0 {
        assign t := 1;
        then assign t := MutBThen(n - 1);
      } else {
        assign t := x;
      }
      return : Integer = t;
    }
    calc def MutBThen {
      in n : Integer = 0;
      attribute t : Integer := 0;
      if n > 0 {
        assign t := 1;
        then assign t := MutAThen(n - 1);
      } else {
        assign t := 7;
      }
      return : Integer = t;
    }
    analysis def AnalysisThenConst {
      attribute t : Integer := 0;
      if true {
        assign t := 1;
        then if false {
          assign t := x + 1;
        }
      }
      return : Integer = 7;
    }
    analysis def AnalysisThenLive {
      attribute t : Integer := 0;
      if true {
        assign t := 1;
        then if true {
          assign t := x + 1;
        }
      }
      return : Integer = t;
    }
    calc def IfTrueReturnConst {
      out aux : Integer = x + 1;
      if true {
        return : Integer = 7;
      }
    }
    calc def IfFalseElseReturnConst {
      if false {
        return : Integer = x + 1;
      } else {
        return : Integer = 7;
      }
    }
    calc def WhileFalseDeadLiveBody {
      attribute t : Integer := 0;
      while false {
        assign t := x + 1;
      }
      return : Integer = 7;
    }
    calc def WhileTrueReturnConst {
      out aux : Integer = x + 1;
      while true {
        return : Integer = 7;
      }
    }
    calc def IfConstExprOverMark {
      out aux : Integer = x + 1;
      if 1 > 0 {
        return : Integer = 7;
      }
    }
    calc def LiveLocalInitUnusedOverMark {
      attribute q : Integer := x + 1;
      return : Integer = 7;
    }
    calc def LiveLocalInitUsed {
      attribute q : Integer := x + 1;
      return : Integer = q;
    }
    calc def BaseLiveOut {
      out aux : Integer = x + 1;
    }
    calc def InheritedFallthroughLive :> BaseLiveOut {
      in n : Integer = 0;
      if n > 0 {
        return : Integer = 7;
      }
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign condNoElseLive := CondNoElseLive(0);
        assign condNoElseEarlyReturnOverMark := CondNoElseLive(2);
        assign condNoElseConst := CondNoElseConst(0);
        assign bothArmsReturnConst := BothArmsReturnConst(0);
        assign bothArmsOneLive := BothArmsOneLive(0);
        assign oneArmFallthroughLive := OneArmFallthroughLive(0);
        assign nestedBothReturnConst := NestedBothReturnConst(0);
        assign loopFallthroughLive := LoopFallthroughLive(0);
        assign forLoopFallthroughLive := ForLoopFallthroughLive();
        assign postTestLoopAlwaysReturnConst := PostTestLoopAlwaysReturnConst();
        assign postTestLoopIfElseReturnConst := PostTestLoopIfElseReturnConst(0);
        assign postTestLoopFallthroughLive := PostTestLoopFallthroughLive(0);
        assign postTestLoopLiveReturn := PostTestLoopLiveReturn();
        assign postTestLoopUnreachableUntilGuard := PostTestLoopUnreachableUntilGuard();
        assign postTestLoopLiveUntilGuard := PostTestLoopLiveUntilGuard();
        assign readAfterUnconditionalReturn := ReadAfterUnconditionalReturn(1);
        assign unorderedCompoundReturnRead := UnorderedCompoundReturnRead();
        assign sequencedCompoundReturnRead := SequencedCompoundReturnRead();
        assign nestedIfThenSequenced := NestedIfThenSequenced();
        assign nestedElseThenSequenced := NestedElseThenSequenced();
        assign nestedWhileThenSequenced := NestedWhileThenSequenced();
        assign nestedForThenSequenced := NestedForThenSequenced();
        assign nestedLoopUntilThenSequenced := NestedLoopUntilThenSequenced();
        assign deepNestedThenSequenced := DeepNestedThenSequenced();
        assign declBarrierDirectLive := DeclBarrierDirectLive();
        assign declBarrierInterveningAssign := DeclBarrierInterveningAssign();
        assign nestedIfDeclBarrier := NestedIfDeclBarrier();
        assign nestedLoopDeclBarrier := NestedLoopDeclBarrier();
        assign recThenSelf := RecThenSelf(1);
        assign recThenMutual := MutAThen(2);
        assign analysisThenConst := AnalysisThenConst();
        assign analysisThenLive := AnalysisThenLive();
        assign ifTrueReturnConst := IfTrueReturnConst();
        assign ifFalseElseReturnConst := IfFalseElseReturnConst();
        assign whileFalseDeadLiveBody := WhileFalseDeadLiveBody();
        assign whileTrueReturnConst := WhileTrueReturnConst();
        assign ifConstExprOverMark := IfConstExprOverMark();
        assign liveLocalInitUnusedOverMark := LiveLocalInitUnusedOverMark();
        assign liveLocalInitUsed := LiveLocalInitUsed();
        assign inheritedFallthroughLive := InheritedFallthroughLive(0);
      } then done;
      transition first s1b accept Step do action {
        assign condNoElseLive := CondNoElseLive(0);
        assign condNoElseEarlyReturnOverMark := CondNoElseLive(2);
        assign condNoElseConst := CondNoElseConst(0);
        assign bothArmsReturnConst := BothArmsReturnConst(0);
        assign bothArmsOneLive := BothArmsOneLive(0);
        assign oneArmFallthroughLive := OneArmFallthroughLive(0);
        assign nestedBothReturnConst := NestedBothReturnConst(0);
        assign loopFallthroughLive := LoopFallthroughLive(0);
        assign forLoopFallthroughLive := ForLoopFallthroughLive();
        assign postTestLoopAlwaysReturnConst := PostTestLoopAlwaysReturnConst();
        assign postTestLoopIfElseReturnConst := PostTestLoopIfElseReturnConst(0);
        assign postTestLoopFallthroughLive := PostTestLoopFallthroughLive(0);
        assign postTestLoopLiveReturn := PostTestLoopLiveReturn();
        assign postTestLoopUnreachableUntilGuard := PostTestLoopUnreachableUntilGuard();
        assign postTestLoopLiveUntilGuard := PostTestLoopLiveUntilGuard();
        assign readAfterUnconditionalReturn := ReadAfterUnconditionalReturn(1);
        assign unorderedCompoundReturnRead := UnorderedCompoundReturnRead();
        assign sequencedCompoundReturnRead := SequencedCompoundReturnRead();
        assign nestedIfThenSequenced := NestedIfThenSequenced();
        assign nestedElseThenSequenced := NestedElseThenSequenced();
        assign nestedWhileThenSequenced := NestedWhileThenSequenced();
        assign nestedForThenSequenced := NestedForThenSequenced();
        assign nestedLoopUntilThenSequenced := NestedLoopUntilThenSequenced();
        assign deepNestedThenSequenced := DeepNestedThenSequenced();
        assign declBarrierDirectLive := DeclBarrierDirectLive();
        assign declBarrierInterveningAssign := DeclBarrierInterveningAssign();
        assign nestedIfDeclBarrier := NestedIfDeclBarrier();
        assign nestedLoopDeclBarrier := NestedLoopDeclBarrier();
        assign recThenSelf := RecThenSelf(1);
        assign recThenMutual := MutAThen(2);
        assign analysisThenConst := AnalysisThenConst();
        assign analysisThenLive := AnalysisThenLive();
        assign ifTrueReturnConst := IfTrueReturnConst();
        assign ifFalseElseReturnConst := IfFalseElseReturnConst();
        assign whileFalseDeadLiveBody := WhileFalseDeadLiveBody();
        assign whileTrueReturnConst := WhileTrueReturnConst();
        assign ifConstExprOverMark := IfConstExprOverMark();
        assign liveLocalInitUnusedOverMark := LiveLocalInitUnusedOverMark();
        assign liveLocalInitUsed := LiveLocalInitUsed();
        assign inheritedFallthroughLive := InheritedFallthroughLive(0);
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "condNoElseLive", wantCount: 1},
				// Documented static over-mark: CondNoElseLive(2) takes the constant early return,
				// but static call-site footprints cannot evaluate `n > 0` and keep the live fallback.
				{root: 0, path: "condNoElseEarlyReturnOverMark", wantCount: 1},
				{root: 0, path: "condNoElseConst", wantCount: 0},
				{root: 0, path: "bothArmsReturnConst", wantCount: 0},
				{root: 0, path: "bothArmsOneLive", wantCount: 1},
				{root: 0, path: "oneArmFallthroughLive", wantCount: 1},
				{root: 0, path: "nestedBothReturnConst", wantCount: 0},
				{root: 0, path: "loopFallthroughLive", wantCount: 1},
				{root: 0, path: "forLoopFallthroughLive", wantCount: 1},
				{root: 0, path: "postTestLoopAlwaysReturnConst", wantCount: 0},
				{root: 0, path: "postTestLoopIfElseReturnConst", wantCount: 0},
				{root: 0, path: "postTestLoopFallthroughLive", wantCount: 1},
				{root: 0, path: "postTestLoopLiveReturn", wantCount: 1},
				{root: 0, path: "postTestLoopUnreachableUntilGuard", wantCount: 0},
				{root: 0, path: "postTestLoopLiveUntilGuard", wantCount: 1},
				// Direct Return keeps its place, so dead reads after it stay exact (0).
				{root: 0, path: "readAfterUnconditionalReturn", wantCount: 0},
				// Unordered sibling after a compound always-returning statement can run first under explore (1).
				{root: 0, path: "unorderedCompoundReturnRead", wantCount: 1},
				// Explicitly `then`-sequenced successor of a compound always-returning statement is unreachable (0), at root and nested in every block/loop form.
				{root: 0, path: "sequencedCompoundReturnRead", wantCount: 0},
				{root: 0, path: "nestedIfThenSequenced", wantCount: 0},
				{root: 0, path: "nestedElseThenSequenced", wantCount: 0},
				{root: 0, path: "nestedWhileThenSequenced", wantCount: 0},
				{root: 0, path: "nestedForThenSequenced", wantCount: 0},
				{root: 0, path: "nestedLoopUntilThenSequenced", wantCount: 0},
				{root: 0, path: "deepNestedThenSequenced", wantCount: 0},
				// Fixed-position declaration barriers after an always-returning statement make the barrier and tail unreachable (0).
				{root: 0, path: "declBarrierDirectLive", wantCount: 0},
				{root: 0, path: "declBarrierInterveningAssign", wantCount: 0},
				{root: 0, path: "nestedIfDeclBarrier", wantCount: 0},
				{root: 0, path: "nestedLoopDeclBarrier", wantCount: 0},
				// Self- and mutually-recursive calcs inside `then`-sequenced branches terminate and stay marked (1).
				{root: 0, path: "recThenSelf", wantCount: 1},
				{root: 0, path: "recThenMutual", wantCount: 1},
				// Invoked analysis defs (`PerformsSteps`, nil block.Order) with `then`-sequenced branches prune dead bare-bool reads (0) and keep live ones (1).
				{root: 0, path: "analysisThenConst", wantCount: 0},
				{root: 0, path: "analysisThenLive", wantCount: 1},
				// Bare boolean literal conditions are folded without evaluating expressions (0).
				{root: 0, path: "ifTrueReturnConst", wantCount: 0},
				{root: 0, path: "ifFalseElseReturnConst", wantCount: 0},
				{root: 0, path: "whileFalseDeadLiveBody", wantCount: 0},
				{root: 0, path: "whileTrueReturnConst", wantCount: 0},
				// Documented static over-mark: non-literal condition expressions (`1 > 0`) are not evaluated (1).
				{root: 0, path: "ifConstExprOverMark", wantCount: 1},
				// Documented static over-mark: live calc-local declaration initializer reads stay marked (1).
				{root: 0, path: "liveLocalInitUnusedOverMark", wantCount: 1},
				{root: 0, path: "liveLocalInitUsed", wantCount: 1},
				{root: 0, path: "inheritedFallthroughLive", wantCount: 1},
			},
		},
		{
			name: "calc_output_selection_unbound_result_ordering_table",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;
  part def Host {
    attribute x : Integer = 0;
    attribute liveBeforeUnbound : Integer = 0;
    attribute constBeforeUnbound : Integer = 0;
    attribute liveBeforeBoundConst : Integer = 0;
    attribute constBeforeBoundLive : Integer = 0;
    attribute boundConstBeforeLive : Integer = 0;
    attribute boundLiveBeforeConst : Integer = 0;
    attribute bodyLiveBeforeUnbound : Integer = 0;
    attribute bodyConstBeforeUnbound : Integer = 0;
    attribute transitiveOutputChain : Integer = 0;
    attribute soleConstOut : Integer = 0;
    calc def LiveBeforeUnbound {
      out a : Integer = x + 1;
      return result : Integer;
      out b : Integer = 7;
    }
    calc def ConstBeforeUnbound {
      out a : Integer = 7;
      return result : Integer;
      out b : Integer = x + 1;
    }
    calc def LiveBeforeBoundConst {
      out a : Integer = x + 1;
      return result : Integer = 7;
      out b : Integer = x + 2;
    }
    calc def ConstBeforeBoundLive {
      out a : Integer = 7;
      return result : Integer = x + 1;
      out b : Integer = 8;
    }
    calc def BoundConstBeforeLive {
      return result : Integer = 7;
      out a : Integer = x + 1;
    }
    calc def BoundLiveBeforeConst {
      return result : Integer = x + 1;
      out a : Integer = 7;
    }
    calc def BodyLiveBeforeUnbound {
      out a : Integer;
      return result : Integer;
      out b : Integer = 7;
      assign a := x + 1;
    }
    calc def BodyConstBeforeUnbound {
      out a : Integer;
      return result : Integer;
      out b : Integer = x + 1;
      assign a := 7;
    }
    calc def TransitiveOutputChain {
      out b : Integer = x + 1;
      out a : Integer = b + 1;
      return result : Integer = a;
    }
    calc def SoleConstOut {
      out a : Integer = 7;
    }
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state done;
      transition first s0 accept Go then split;
      transition first split do assign x := 1 then s1a;
      transition first split do assign x := 2 then s1b;
      transition first s1a accept Step do action {
        assign liveBeforeUnbound := LiveBeforeUnbound();
        assign constBeforeUnbound := ConstBeforeUnbound();
        assign liveBeforeBoundConst := LiveBeforeBoundConst();
        assign constBeforeBoundLive := ConstBeforeBoundLive();
        assign boundConstBeforeLive := BoundConstBeforeLive();
        assign boundLiveBeforeConst := BoundLiveBeforeConst();
        assign bodyLiveBeforeUnbound := BodyLiveBeforeUnbound();
        assign bodyConstBeforeUnbound := BodyConstBeforeUnbound();
        assign transitiveOutputChain := TransitiveOutputChain();
        assign soleConstOut := SoleConstOut();
      } then done;
      transition first s1b accept Step do action {
        assign liveBeforeUnbound := LiveBeforeUnbound();
        assign constBeforeUnbound := ConstBeforeUnbound();
        assign liveBeforeBoundConst := LiveBeforeBoundConst();
        assign constBeforeBoundLive := ConstBeforeBoundLive();
        assign boundConstBeforeLive := BoundConstBeforeLive();
        assign boundLiveBeforeConst := BoundLiveBeforeConst();
        assign bodyLiveBeforeUnbound := BodyLiveBeforeUnbound();
        assign bodyConstBeforeUnbound := BodyConstBeforeUnbound();
        assign transitiveOutputChain := TransitiveOutputChain();
        assign soleConstOut := SoleConstOut();
      } then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "liveBeforeUnbound", wantCount: 1},
				{root: 0, path: "constBeforeUnbound", wantCount: 0},
				{root: 0, path: "liveBeforeBoundConst", wantCount: 0},
				{root: 0, path: "constBeforeBoundLive", wantCount: 1},
				{root: 0, path: "boundConstBeforeLive", wantCount: 0},
				{root: 0, path: "boundLiveBeforeConst", wantCount: 1},
				{root: 0, path: "bodyLiveBeforeUnbound", wantCount: 1},
				{root: 0, path: "bodyConstBeforeUnbound", wantCount: 0},
				{root: 0, path: "transitiveOutputChain", wantCount: 1},
				{root: 0, path: "soleConstOut", wantCount: 0},
			},
		},
		{
			name: "redefinition_alias_and_diamond_dispatch",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step;

  part def BaseConst {
    attribute x : Integer = 0;
    calc sample { return : Integer = 7; }
  }
  part def BaseLive {
    attribute x : Integer = 0;
    calc sample { return : Integer = x; }
  }

  alias QualBaseConst for BaseConst::sample;
  alias QualBaseLive for BaseLive::sample;

  // Unnamed redefinition: live over const (all 3 call forms -> 1)
  part def SubLive :> BaseConst {
    calc :>> sample { return : Integer = x; }
    alias LocalSample for BaseConst::sample;
    attribute byLocal : Integer = 0;
    attribute byQualAlias : Integer = 0;
    attribute byBaseQual : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign byLocal := LocalSample();
          assign byQualAlias := QualBaseConst();
          assign byBaseQual := BaseConst::sample();
        } then b;
      }
    }
  }

  // Unnamed redefinition: const over live (all 3 call forms -> 0)
  part def SubConst :> BaseLive {
    calc :>> sample { return : Integer = 7; }
    alias LocalSample for BaseLive::sample;
    attribute byLocal : Integer = 0;
    attribute byQualAlias : Integer = 0;
    attribute byBaseQual : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign byLocal := LocalSample();
          assign byQualAlias := QualBaseLive();
          assign byBaseQual := BaseLive::sample();
        } then b;
      }
    }
  }

  // Named redefinition: does NOT dispatch through base alias (runs base: BaseLive -> 1, BaseConst -> 0)
  part def SubNamedOverLive :> BaseLive {
    calc mySample :>> sample { return : Integer = 7; }
    attribute byQualAlias : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign byQualAlias := QualBaseLive() then b;
      }
    }
  }

  // Part-owned diamond: live over const (-> 1) and const over live (-> 0)
  part def MidConstLeft :> BaseConst;
  part def MidConstRight :> BaseConst;
  part def DiamondLive :> MidConstLeft, MidConstRight {
    calc :>> sample { return : Integer = x; }
    calc helper { return : Integer = QualBaseConst(); }
    attribute outVal : Integer = 0;
    attribute viaCalc : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign outVal := QualBaseConst();
          assign viaCalc := helper();
        } then b;
      }
    }
  }

  part def MidLiveLeft :> BaseLive;
  part def MidLiveRight :> BaseLive;
  part def DiamondConst :> MidLiveLeft, MidLiveRight {
    calc :>> sample { return : Integer = 7; }
    calc helper { return : Integer = QualBaseLive(); }
    attribute outVal : Integer = 0;
    attribute viaCalc : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign outVal := QualBaseLive();
          assign viaCalc := helper();
        } then b;
      }
    }
  }

  // Named redefinition over const: does NOT dispatch through alias (runs const base -> 0)
  part def SubNamedOverConst :> BaseConst {
    calc mySample :>> sample { return : Integer = x; }
    attribute byQualAlias : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign byQualAlias := QualBaseConst() then b;
      }
    }
  }

  // Part-owned multilevel (and nested running-calc multilevel): both directions
  part def LeafLive :> MidConstLeft {
    calc :>> sample { return : Integer = x; }
    calc helper { return : Integer = QualBaseConst(); }
    attribute outVal : Integer = 0;
    attribute viaCalc : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign outVal := QualBaseConst();
          assign viaCalc := helper();
        } then b;
      }
    }
  }

  part def LeafConst :> MidLiveLeft {
    calc :>> sample { return : Integer = 7; }
    calc helper { return : Integer = QualBaseLive(); }
    attribute outVal : Integer = 0;
    attribute viaCalc : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign outVal := QualBaseLive();
          assign viaCalc := helper();
        } then b;
      }
    }
  }
}`,
			roots: []string{
				"Test::SubLive",
				"Test::SubConst",
				"Test::SubNamedOverLive",
				"Test::DiamondLive",
				"Test::DiamondConst",
				"Test::SubNamedOverConst",
				"Test::LeafLive",
				"Test::LeafConst",
			},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
				{target: 1, signal: "Test::Go", advance: 0},
				{target: 1, signal: "Test::Step", advance: 1},
				{target: 2, signal: "Test::Go", advance: 0},
				{target: 2, signal: "Test::Step", advance: 1},
				{target: 3, signal: "Test::Go", advance: 0},
				{target: 3, signal: "Test::Step", advance: 1},
				{target: 4, signal: "Test::Go", advance: 0},
				{target: 4, signal: "Test::Step", advance: 1},
				{target: 5, signal: "Test::Go", advance: 0},
				{target: 5, signal: "Test::Step", advance: 1},
				{target: 6, signal: "Test::Go", advance: 0},
				{target: 6, signal: "Test::Step", advance: 1},
				{target: 7, signal: "Test::Go", advance: 0},
				{target: 7, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "byLocal", wantCount: 1},
				{root: 0, path: "byQualAlias", wantCount: 1},
				{root: 0, path: "byBaseQual", wantCount: 1},
				{root: 1, path: "byLocal", wantCount: 0},
				{root: 1, path: "byQualAlias", wantCount: 0},
				{root: 1, path: "byBaseQual", wantCount: 0},
				{root: 2, path: "byQualAlias", wantCount: 1},
				{root: 3, path: "outVal", wantCount: 1},
				{root: 3, path: "viaCalc", wantCount: 1},
				{root: 4, path: "outVal", wantCount: 0},
				{root: 4, path: "viaCalc", wantCount: 0},
				{root: 5, path: "byQualAlias", wantCount: 0},
				{root: 6, path: "outVal", wantCount: 1},
				{root: 6, path: "viaCalc", wantCount: 1},
				{root: 7, path: "outVal", wantCount: 0},
				{root: 7, path: "viaCalc", wantCount: 0},
			},
		},
		{
			name: "library_callback_user_calc_bodies",
			content: `
package Test {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  attribute def Go;
  attribute def Step;

  part def Host {
    attribute x : Integer = 0;
    attribute fromCollectLive : Integer = 0;
    attribute fromReduceLive : Integer = 0;
    attribute fromMinimizeLive : Integer = 0;
    attribute fromMaximizeLive : Integer = 0;
    attribute fromSelectInline : Integer = 0;
    attribute fromRejectInline : Integer = 0;
    attribute fromSelectOneInline : Integer = 0;
    attribute fromForAllInline : Boolean = false;
    attribute fromExistsInline : Boolean = false;

    calc def MapLive { in v : Integer; return : Integer = v + x; }
    calc def FoldLive { in a : Integer; in b : Integer; return : Integer = a + b + x; }

    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign fromCollectLive := collect((10, 20), MapLive)#(1);
          assign fromReduceLive := reduce((10, 20), FoldLive);
          assign fromMinimizeLive := minimize((1, 2), { in v; v + x });
          assign fromMaximizeLive := maximize((1, 2), { in v; v + x });
          assign fromSelectInline := select((1, 2), { in v; v == x })#(1);
          assign fromRejectInline := reject((1, 2), { in v; v == x })#(1);
          assign fromSelectOneInline := selectOne((1, 2), { in v; v == x });
          assign fromForAllInline := forAll((1, 2), { in v; v == x });
          assign fromExistsInline := exists((1, 2), { in v; v == x });
        } then b;
      }
    }
  }

  part def HostConst {
    attribute x : Integer = 0;
    attribute fromCollectConst : Integer = 0;
    attribute fromReduceConst : Integer = 0;
    calc def MapConst { in v : Integer; return : Integer = v + 7; }
    calc def FoldConst { in a : Integer; in b : Integer; return : Integer = a + b; }
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state rConst {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign fromCollectConst := collect((10, 20), MapConst)#(1);
          assign fromReduceConst := reduce((10, 20), FoldConst);
        } then b;
      }
    }
  }
}`,
			roots: []string{"Test::Host", "Test::HostConst"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
				{target: 1, signal: "Test::Go", advance: 0},
				{target: 1, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "fromCollectLive", wantCount: 1},
				{root: 1, path: "fromCollectConst", wantCount: 0},
				{root: 1, path: "fromReduceConst", wantCount: 0},
				{root: 0, path: "fromReduceLive", wantCount: 1},
				{root: 0, path: "fromMinimizeLive", wantCount: 1},
				{root: 0, path: "fromMaximizeLive", wantCount: 1},
				{root: 0, path: "fromSelectInline", wantCount: 1},
				{root: 0, path: "fromRejectInline", wantCount: 1},
				{root: 0, path: "fromSelectOneInline", wantCount: 1},
				{root: 0, path: "fromForAllInline", wantCount: 1},
				{root: 0, path: "fromExistsInline", wantCount: 1},
			},
		},
		{
			name: "qa_redefinition_and_callback_edge_cases",
			content: `
package Test {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  private import SequenceFunctions::*;
  attribute def Go;
  attribute def Step;

  // 1 & 2: Qualified callback (runs BASE) vs unqualified callback (runs OVERRIDE)
  part def BaseCB {
    attribute x : Integer = 0;
    calc Read { in v : Integer; return : Integer = v + x; }
  }
  part def SubQualCBConstOverride :> BaseCB {
    calc :>> Read { in v : Integer; return : Integer = v + 7; }
    attribute qualResult : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign qualResult := collect((10), BaseCB::Read)#(1) - 10 then b;
      }
    }
  }
  part def BaseCBConst {
    attribute x : Integer = 0;
    calc Read { in v : Integer; return : Integer = v + 7; }
  }
  part def SubQualCBLiveOverride :> BaseCBConst {
    calc :>> Read { in v : Integer; return : Integer = v + x; }
    attribute qualResult : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign qualResult := collect((10), BaseCBConst::Read)#(1) - 10 then b;
      }
    }
  }
  part def SubUnqualCBLiveOverride :> BaseCBConst {
    calc :>> Read { in v : Integer; return : Integer = v + x; }
    attribute unqualResult : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign unqualResult := collect((10), Read)#(1) - 10 then b;
      }
    }
  }

  // 3 & 4: Inherited helper & package-level helper do NOT borrow caller override (both directions)
  part def BaseHelperLive {
    attribute x : Integer = 0;
    calc sample { return : Integer = x; }
    alias a for sample;
    calc inhHelper { return : Integer = BaseHelperLive::sample(); }
  }
  calc def PkgHelperLive { return : Integer = BaseHelperLive::sample(); }
  part def SubHelperConstOverride :> BaseHelperLive {
    calc :>> sample { return : Integer = 7; }
    attribute viaInh : Integer = 0;
    attribute viaPkg : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign viaInh := inhHelper();
          assign viaPkg := PkgHelperLive();
        } then b;
      }
    }
  }
  part def SubMemberAliasConst :> BaseHelperLive {
    calc :>> sample { return : Integer = 7; }
    attribute viaMemberAlias : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do assign viaMemberAlias := BaseHelperLive::a() then b;
      }
    }
  }
  part def BaseHelperConst {
    attribute x : Integer = 0;
    calc sample { return : Integer = 7; }
    calc inhHelper { return : Integer = BaseHelperConst::sample(); }
  }
  calc def PkgHelperConst { return : Integer = BaseHelperConst::sample(); }
  part def SubHelperLiveOverride :> BaseHelperConst {
    calc :>> sample { return : Integer = x; }
    attribute viaInh : Integer = 0;
    attribute viaPkg : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign viaInh := inhHelper();
          assign viaPkg := PkgHelperConst();
        } then b;
      }
    }
  }

  // 5, 6, 7: ControlFunctions plain deferred exprs, live deferred bodies, callback defaults, empty collect
  part def ControlAndDefaultsConst {
    attribute x : Integer = 0;
    attribute ifConst : Integer = 0;
    attribute coalConst : Integer = 0;
    attribute andConst : Boolean = false;
    attribute orConst : Boolean = false;
    attribute impConst : Boolean = false;
    attribute mapDef : Integer = 0;
    attribute foldDef : Integer = 0;
    attribute emptyCol : Integer = 0;
    calc def MapLive { in v : Integer; return : Integer = v + x; }
    calc def MapDefault { in v : Integer default x; return : Integer = v; }
    calc def FoldDefault { in a : Integer default x; in b : Integer default x; return : Integer = a + b; }
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign ifConst := ControlFunctions::'if'(true, 3 + 4, 0);
          assign coalConst := ControlFunctions::'??'(null, 3 + 4);
          assign andConst := ControlFunctions::'and'(true, false);
          assign orConst := ControlFunctions::'or'(false, true);
          assign impConst := ControlFunctions::'implies'(true, false);
          assign mapDef := collect((10), MapDefault)#(1);
          assign foldDef := reduce((10, 20), FoldDefault);
          assign emptyCol := size(collect((), MapLive));
        } then b;
      }
    }
  }
  part def ControlLiveDeferred {
    attribute x : Integer = 0;
    attribute ifLive : Integer = 0;
    attribute coalLive : Integer = 0;
    exhibit state machine parallel {
      state w1 { entry; then a; state a; state b; transition first a accept Go do assign x := 1 then b; }
      state w2 { entry; then a; state a; state b; transition first a accept Go do assign x := 2 then b; }
      state r {
        entry; then a; state a; state b;
        transition first a accept Step do action {
          assign ifLive := ControlFunctions::'if'(true, { x + 1 }, { 0 });
          assign coalLive := ControlFunctions::'??'(null, { x });
        } then b;
      }
    }
  }
}`,
			roots: []string{
				"Test::SubQualCBConstOverride",
				"Test::SubQualCBLiveOverride",
				"Test::SubUnqualCBLiveOverride",
				"Test::SubHelperConstOverride",
				"Test::SubMemberAliasConst",
				"Test::SubHelperLiveOverride",
				"Test::ControlAndDefaultsConst",
				"Test::ControlLiveDeferred",
			},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go", advance: 0},
				{target: 0, signal: "Test::Step", advance: 1},
				{target: 1, signal: "Test::Go", advance: 0},
				{target: 1, signal: "Test::Step", advance: 1},
				{target: 2, signal: "Test::Go", advance: 0},
				{target: 2, signal: "Test::Step", advance: 1},
				{target: 3, signal: "Test::Go", advance: 0},
				{target: 3, signal: "Test::Step", advance: 1},
				{target: 4, signal: "Test::Go", advance: 0},
				{target: 4, signal: "Test::Step", advance: 1},
				{target: 5, signal: "Test::Go", advance: 0},
				{target: 5, signal: "Test::Step", advance: 1},
				{target: 6, signal: "Test::Go", advance: 0},
				{target: 6, signal: "Test::Step", advance: 1},
				{target: 7, signal: "Test::Go", advance: 0},
				{target: 7, signal: "Test::Step", advance: 1},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "qualResult", wantCount: 1},
				{root: 1, path: "qualResult", wantCount: 0},
				{root: 2, path: "unqualResult", wantCount: 1},
				{root: 3, path: "viaInh", wantCount: 1},
				{root: 3, path: "viaPkg", wantCount: 1},
				{root: 4, path: "viaMemberAlias", wantCount: 0},
				{root: 5, path: "viaInh", wantCount: 0},
				{root: 5, path: "viaPkg", wantCount: 0},
				{root: 6, path: "ifConst", wantCount: 0},
				{root: 6, path: "coalConst", wantCount: 0},
				{root: 6, path: "andConst", wantCount: 0},
				{root: 6, path: "orConst", wantCount: 0},
				{root: 6, path: "impConst", wantCount: 0},
				{root: 6, path: "mapDef", wantCount: 0},
				{root: 6, path: "foldDef", wantCount: 0},
				{root: 6, path: "emptyCol", wantCount: 0},
				{root: 7, path: "ifLive", wantCount: 1},
				{root: 7, path: "coalLive", wantCount: 1},
			},
		},
	}
}

func TestUnorderedCompoundReturnExplore(t *testing.T) {
	const model = `
package Test {
  private import ScalarValues::*;
  action compoundExplore {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def Read {
      in v : Integer = 0;
      attribute q : Integer := 0;
      if q > 0 {
        return : Integer = q;
      } else {
        return : Integer = 7;
      }
      assign q := v;
    }
    first start;
    fork split;
    action w1 { assign x := 1; }
    action w2 { assign x := 2; }
    join sync;
    action call { assign fixed := Read(x); }
    done;
    succession first start then split;
    succession first split then w1;
    succession first split then w2;
    succession first w1 then sync;
    succession first w2 then sync;
    succession first sync then call;
    succession first call then done;
  }
  action directReturnExplore {
    attribute x : Integer = 0;
    attribute fixed : Integer = 0;
    calc def Read {
      in v : Integer = 0;
      attribute q : Integer := 0;
      return : Integer = 7;
      assign q := v;
    }
    first start;
    fork split;
    action w1 { assign x := 1; }
    action w2 { assign x := 2; }
    join sync;
    action call { assign fixed := Read(x); }
    done;
    succession first start then split;
    succession first split then w1;
    succession first split then w2;
    succession first w1 then sync;
    succession first w2 then sync;
    succession first sync then call;
    succession first call then done;
  }
}
`
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, model, "unordered-compound-return-explore")

	collectPairs := func(actionID string) map[[2]int64]bool {
		t.Helper()
		resp, err := srv.ExecuteAction(t.Context(), &pb.ExecuteActionRequest{
			ModelHash:      hash,
			ActionSymbolId: actionID,
			Schedule:       "explore",
		})
		if err != nil || resp.GetError() != "" {
			t.Fatalf("ExecuteAction(%s, explore): %v %q", actionID, err, resp.GetError())
		}
		got := make(map[[2]int64]bool, len(resp.Outcomes))
		for _, o := range resp.Outcomes {
			got[[2]int64{o.Outputs["x"].GetIntValue(), o.Outputs["fixed"].GetIntValue()}] = true
		}
		return got
	}

	gotCompound := collectPairs("Test::compoundExplore")
	wantCompound := map[[2]int64]bool{{1, 1}: true, {1, 7}: true, {2, 2}: true, {2, 7}: true}
	if len(gotCompound) != len(wantCompound) {
		t.Fatalf("compoundExplore outcomes = %v, want %v", gotCompound, wantCompound)
	}
	for k := range wantCompound {
		if !gotCompound[k] {
			t.Fatalf("compoundExplore missing outcome %v (got %v)", k, gotCompound)
		}
	}

	gotDirect := collectPairs("Test::directReturnExplore")
	wantDirect := map[[2]int64]bool{{1, 7}: true, {2, 7}: true}
	if len(gotDirect) != len(wantDirect) {
		t.Fatalf("directReturnExplore outcomes = %v, want %v", gotDirect, wantDirect)
	}
	for k := range wantDirect {
		if !gotDirect[k] {
			t.Fatalf("directReturnExplore missing outcome %v (got %v)", k, gotDirect)
		}
	}
}
