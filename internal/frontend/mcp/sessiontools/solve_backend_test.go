package sessiontools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// backendModel gives each solver tool an element to ask about: conditions to
// check, a family to configure, an analysis to optimize and one outside the subset.
const backendModel = `package Backend {
	private import ScalarValues::*;
	private import TradeStudies::*;

	constraint def Satisfiable {
		in i : Integer;
		assert constraint { i > 3 and i < 8 }
	}
	constraint def Exponential {
		in i : Integer;
		assert constraint { i ** 2 > 3 }
	}
	part def E;
	abstract part family {
		variation part engine : E { variant small : E; variant large : E; }
		assert constraint { engine == engine::small }
	}
	analysis def Bounded {
		attribute size : Integer;
		assert constraint { size >= 3 }
		assert constraint { size <= 9 }
		objective smallest : MinimizeObjective { subject :>> selectedAlternative; in calc :>> eval { size } }
	}
}
`

// solverQuestions is one call of every solver tool over backendModel.
var solverQuestions = []struct{ tool, name string }{
	{"check", "Backend::Satisfiable"},
	{"explain", "Backend::Satisfiable"},
	{"solve", "Backend::Satisfiable"},
	{"configure", "Backend::family"},
	{"optimize", "Backend::Bounded"},
}

// fakeSolver writes an executable answering every query with the script given.
func fakeSolver(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own executable
		t.Fatalf("write fake solver: %v", err)
	}
	return path
}

// With no backend every solver tool answers `unavailable` and says what to
// install: a report, never a verdict and never a failed call.
func TestSolverToolsReportAnAbsentBackend(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(solve.SolverEnv, "")
	cs := connect(t, t.TempDir())
	must(t, cs, "session_submit", args("text", backendModel), nil)

	for _, q := range solverQuestions {
		var res SolveResult
		must(t, cs, q.tool, args("name", q.name), &res)
		if len(res.Reports) != 1 {
			t.Fatalf("%s gave %d reports: %+v", q.tool, len(res.Reports), res)
		}
		r := res.Reports[0]
		if r.Status != "unavailable" || r.Satisfiable || r.Solver != "" {
			t.Errorf("%s without a backend = %+v, want unavailable with no verdict", q.tool, r)
		}
		if !strings.Contains(res.Text, "z3") {
			t.Errorf("%s does not name a solver to install:\n%s", q.tool, res.Text)
		}
	}
}

// wantNoAnswer checks a tool's one report is the status with no verdict, and that
// the report and the result both say why.
func wantNoAnswer(t *testing.T, tool string, res SolveResult, status string, reasons ...string) {
	t.Helper()
	if len(res.Reports) != 1 || res.Reports[0].Status != status || res.Reports[0].Satisfiable {
		t.Errorf("%s = %+v, want one %s report with no verdict", tool, res, status)
		return
	}
	for _, reason := range reasons {
		if !strings.Contains(res.Reports[0].Text, reason) || !strings.Contains(res.Text, reason) {
			t.Errorf("%s does not say %q in its report and its result: %+v", tool, reason, res)
		}
	}
}

// askEach submits backendModel and puts every solver tool's question to the solver.
func askEach(t *testing.T, solver string, check func(tool string, res SolveResult)) {
	t.Helper()
	t.Setenv(solve.SolverEnv, solver)
	cs := connect(t, t.TempDir())
	must(t, cs, "session_submit", args("text", backendModel), nil)
	for _, q := range solverQuestions {
		var res SolveResult
		must(t, cs, q.tool, args("name", q.name), &res)
		check(q.tool, res)
	}
}

// A backend answering `unknown` leaves each tool undecided with the solver's reason:
// neither satisfiable nor unsatisfiable is reported for a question it did not decide.
func TestSolverToolsReportAnUndecidedAnswer(t *testing.T) {
	undecided := fakeSolver(t, "#!/bin/sh\nprintf 'unknown\\n(:reason-unknown \"incomplete\")\\n'\nwhile read -r line; do :; done\n")
	askEach(t, undecided, func(tool string, res SolveResult) {
		wantNoAnswer(t, tool, res, "unknown", "Reason: incomplete")
	})
}

// A backend still deciding at OPENSYSML_SMT_TIMEOUT is undecided too, the reason
// naming the time it was given: running out of time is not a failure to run.
func TestSolverToolsReportATimeout(t *testing.T) {
	t.Setenv(solve.TimeoutEnv, "300ms")
	askEach(t, fakeSolver(t, "#!/bin/sh\nexec sleep 60\n"), func(tool string, res SolveResult) {
		wantNoAnswer(t, tool, res, "unknown", "Reason: the solver ran out of time after 300ms")
	})
}

// A backend that fails to answer is no verdict either, and is told apart from
// an absent one by the failure it reports. It reads up to the question first.
func TestSolverToolsReportABackendFailure(t *testing.T) {
	failing := "#!/bin/sh\nwhile read -r line; do case \"$line\" in *check-sat*) exit 3 ;; esac; done\nexit 3\n"
	askEach(t, fakeSolver(t, failing), func(tool string, res SolveResult) {
		wantNoAnswer(t, tool, res, "unavailable", "the SMT solver did not answer", "it stopped without answering")
	})
}

// An element outside the translated subset is refused by name whether or not a
// backend is installed: no script is sent, so none can answer for it.
func TestSolverToolsRefuseAnElementOutsideTheSubset(t *testing.T) {
	t.Setenv(solve.SolverEnv, fakeSolver(t, "#!/bin/sh\nprintf 'sat\\n'\nwhile read -r line; do :; done\n"))
	cs := connect(t, t.TempDir())
	must(t, cs, "session_submit", args("text", backendModel), nil)

	for _, tool := range []string{"check", "explain", "solve"} {
		var res SolveResult
		must(t, cs, tool, args("name", "Backend::Exponential"), &res)
		if len(res.Reports) != 1 || res.Reports[0].Status != "unavailable" || res.Reports[0].Satisfiable {
			t.Errorf("%s of an untranslatable element = %+v, want unavailable", tool, res)
		}
		if !strings.Contains(res.Text, "not translatable for solving") {
			t.Errorf("%s does not name the refusal:\n%s", tool, res.Text)
		}
	}
}

// requireSolver skips a test that needs a real backend where none is installed,
// unless OPENSYSML_REQUIRE_SMT makes that a failure.
func requireSolver(t *testing.T) *solve.Solver {
	t.Helper()
	solver, err := solve.Discover()
	if err != nil {
		testgate.Missing(t, "OPENSYSML_REQUIRE_SMT", fmt.Sprintf("no SMT solver installed: %v", err))
	}
	return solver
}

// Over a real backend every tool answers its question; `optimize` answers only
// where the backend optimizes, and elsewhere refuses by naming what it lacks.
func TestSolverToolsAnswerOverABackend(t *testing.T) {
	solver := requireSolver(t)
	cs := connect(t, t.TempDir())
	must(t, cs, "session_submit", args("text", backendModel), nil)

	wants := map[string]string{
		"check":     "Backend::Satisfiable::i = ",
		"explain":   "no conditions conflict",
		"solve":     "Synthesised:",
		"configure": "Backend::family::engine = Backend::family::engine::small",
	}
	for _, q := range solverQuestions[:4] {
		var res SolveResult
		must(t, cs, q.tool, args("name", q.name), &res)
		if len(res.Reports) != 1 || res.Reports[0].Status != "sat" || !res.Reports[0].Satisfiable || res.Reports[0].Solver != solver.Name {
			t.Errorf("%s = %+v, want sat by %s", q.tool, res, solver.Name)
		}
		if !strings.Contains(res.Text, wants[q.tool]) {
			t.Errorf("%s lacks %q:\n%s", q.tool, wants[q.tool], res.Text)
		}
	}

	caps, err := solver.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("probe %s: %v", solver.Name, err)
	}
	var res SolveResult
	must(t, cs, "optimize", args("name", "Backend::Bounded"), &res)
	if len(res.Reports) != 1 {
		t.Fatalf("optimize gave %d reports: %+v", len(res.Reports), res)
	}
	r := res.Reports[0]
	if caps.Supports(solve.CapOptimization) {
		if r.Status != "sat" || !strings.Contains(res.Text, "minimize smallest = `size`: 3") {
			t.Errorf("optimize by %s = %+v, want the optimum 3", solver.Name, res)
		}
	} else if r.Status != "unavailable" || r.Satisfiable || !strings.Contains(res.Text, "does not implement optimization") {
		t.Errorf("optimize by %s = %+v, want a refusal naming the missing extension", solver.Name, res)
	}
}
