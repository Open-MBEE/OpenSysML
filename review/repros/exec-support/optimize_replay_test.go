//go:build review_repro

package repro

import (
	"context"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
)

// fakeOptimizeSolver answers the optimizing dialogue with one model, x = 1e16,
// claiming it attains the maximum of x.
const fakeOptimizeSolver = `#!/bin/sh
count=0
while IFS= read -r line; do
  case "$line" in
    *"(exit)"*) exit 0 ;;
    "(check-sat)")
      count=$((count + 1))
      if [ "$count" -eq 1 ]; then printf 'sat\n'; else printf 'unsat\n'; fi ;;
    "(get-objectives)")
      printf '(objectives (|P::x| 10000000000000000))\n' ;;
    *"(get-value"*)
      printf '((|P::x| 10000000000000000))\n' ;;
  esac
done
`

// TestOptimizeSkipsEvaluatorReplay: Solve replays every sat witness through the
// evaluator's binary64 arithmetic and downgrades a witness it rejects; Optimize
// calls s.solve directly and never replays. Here x + 1.0 > x holds over exact
// reals (so the solver's model is sat) but evaluates false at x = 1e16 in
// binary64. Optimize reports a sat optimum whose own witness q.Confirm rejects.
func TestOptimizeSkipsEvaluatorReplay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-solver")
	if err := os.WriteFile(path, []byte(fakeOptimizeSolver), 0o755); err != nil {
		t.Fatal(err)
	}
	solver := &solve.Solver{
		Name:     "fake",
		Path:     path,
		Declared: solve.DeclaredCapabilities("fake", solve.CapModels, solve.CapOptimization, solve.CapOptimizationPriority),
	}
	x := &solve.Var{Name: "P::x", Sort: solve.Real, Binary64: true}
	term := solve.Binary(solve.OpGt, solve.Bool,
		solve.Binary(solve.OpAdd, solve.Real, solve.VarTerm(x), solve.RealTerm(big.NewRat(1, 1))),
		solve.VarTerm(x))
	q := &solve.Query{
		Kind:    "constraint",
		Element: "C",
		Vars:    []*solve.Var{x},
		Assertions: []solve.Assertion{{
			Term: term,
			From: solve.Provenance{Kind: "constraint", Element: "C", Condition: "x + 1.0 > x", Role: solve.RoleRequired},
		}},
		Objectives: []solve.Objective{{
			Direction:  solve.Maximize,
			Term:       solve.VarTerm(x),
			Name:       "max",
			Expression: "x",
		}},
	}
	ok, why := q.Confirm(map[string]solve.ModelValue{
		"P::x": {Kind: solve.SortReal, Number: new(big.Rat).SetInt64(10000000000000000)},
	})
	if ok {
		t.Fatalf("q.Confirm accepted x = 1e16 (%s); expected the binary64 replay to reject it", why)
	}
	result, err := solver.Optimize(context.Background(), q)
	if err != nil {
		t.Fatalf("Optimize: %v", err)
	}
	if result.Status == solve.StatusSat && len(result.Optima) == 1 && result.Optima[0].Status == solve.OptimumAttained {
		t.Fatalf("Optimize reported sat/attained for a witness the evaluator rejects (%s); it must replay the witness like Solve", why)
	}
}
