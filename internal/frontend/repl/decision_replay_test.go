package repl

import "testing"

func TestOptimizeReplaysFeasibilityAndObjective(t *testing.T) {
	requireOptimizingSolver(t)
	s := checkSession(t, `
package Trade {
 private import ScalarValues::*;
 private import TradeStudies::*;
 analysis def Pick {
  attribute x : Real[1];
  attribute cost : Integer[1];
  assert constraint { (cost == 1 and x > 1 and x < 1.0000000000000002) or (cost == 2 and x == 1 / 2) }
  objective smallest : MinimizeObjective { subject :>> selectedAlternative; in calc :>> eval { cost } }
 }
 analysis def Bound {
  attribute x : Real[1];
  assert constraint { x >= 1 / 10 }
  objective smallest : MinimizeObjective { subject :>> selectedAlternative; in calc :>> eval { x } }
 }
}`)
	wants(t, run(t, s, "%optimize Trade::Pick"), "undecided", "rejects the witness")
	wants(t, run(t, s, "%optimize Trade::Bound"), "undecided", "does not attain")
}

func TestConfigureAllReplaysBeforeProjecting(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, `
package Fam {
 private import ScalarValues::*;
 part def T;
 abstract part fam {
  attribute x : Real[1];
  variation part trans : T { variant man : T; variant auto : T; }
  assert constraint { x > 1 and x < 1.0000000000000002 and trans == trans::man }
 }
}`)
	wants(t, run(t, s, "%configure Fam::fam all"), "undecided", "rejects the witness")
}
