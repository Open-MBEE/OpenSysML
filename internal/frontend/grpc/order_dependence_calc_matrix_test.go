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
	}
}
