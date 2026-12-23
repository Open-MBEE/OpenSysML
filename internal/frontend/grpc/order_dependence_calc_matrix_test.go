package grpc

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
	}
}
