package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// nestedForkModel forks Use into two branches, one of which invokes a calculation
// whose own fork writes one attribute in either order.
const nestedForkModel = `package test {
	private import ScalarValues::*;

	calc def K {
		return : Integer;
		attribute x : Integer := 1;
		first start;
		then fork f;
		then t1;
		then t2;
		action t1 { assign x := x * 10; }
		action t2 { assign x := x + 2; }
		join j;
		first t1 then j;
		first t2 then j;
		first j then done;
		x
	}

	action def Use {
		out attribute r : Integer := 0;
		out attribute q : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		action s1 { assign r := K(); }
		action s2 { assign q := q + 2; }
		join j;
		first s1 then j;
		first s2 then j;
		first j then done;
	}
}`

// A witness lists a step's token order ahead of the choices its move made. One
// written the other way round, as a checker wrote it before, replays the same.
func TestReplayFollowsAStepsOrderWrittenAfterItsMovesChoices(t *testing.T) {
	t.Parallel()
	bare, err := os.ReadFile(filepath.Join("testdata", "conformance", "action_order_independent_sibling_stays_bare.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, model, action, before, now, reaches string
	}{
		{
			name: "a flow the move invokes", model: nestedForkModel, action: "Use",
			before:  "step 3: 3@t2 first of 2@t1, 3@t2; step 3: 2@s1 first of 2@s1, 3@s2",
			now:     "step 3: 2@s1 first of 2@s1, 3@s2; step 3: 3@t2 first of 2@t1, 3@t2",
			reaches: "q = 3; r = 30",
		},
		{
			name: "the statements of the node moved", model: string(bare), action: "race",
			before: "step 3: statements in action node a: 2 assign p first of 1 assign x, 2 assign p; step 3: 2@a first of 2@a, 3@b; " +
				"step 4: 3@b first of 2@a, 3@b; step 7: statements in action node derive: 1 assign y first of 1 assign y, 2 assign q",
			now: "step 3: 2@a first of 2@a, 3@b; step 3: statements in action node a: 2 assign p first of 1 assign x, 2 assign p; " +
				"step 4: 3@b first of 2@a, 3@b; step 7: statements in action node derive: 1 assign y first of 1 assign y, 2 assign q",
			reaches: "p = 3; q = 4; x = 1; y = 2",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := parseLibraryModel(t, c.model)
			sym := m.action(t, c.action)
			run := func(ctx *Context) (Outcome, error) {
				outputs, err := ctx.ExecuteAction(sym)
				if err != nil {
					return Outcome{}, err
				}
				return ctx.ActionOutcome(outputs), nil
			}
			var noted []string
			for _, text := range []string{c.before, c.now} {
				w, err := ParseChoices(text)
				if err != nil {
					t.Fatal(err)
				}
				outcome, choices, err := replayed(t, m.fresh, run, w)
				if err != nil {
					t.Fatalf("%s: %v", text, err)
				}
				if got := outcome.String(); got != c.reaches {
					t.Errorf("%s reached %s, want %s", text, got, c.reaches)
				}
				noted = append(noted, FormatChoices(choices))
			}
			if noted[0] != noted[1] {
				t.Errorf("the two spellings made different choices:\n%s\n%s", noted[0], noted[1])
			}
		})
	}
}

// The witness the run itself takes lists a step's token order first.
func TestRunListsAStepsOrderAheadOfItsMovesChoices(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, nestedForkModel)
	sym := m.action(t, "Use")
	const witness = "step 3: 2@s1 first of 2@s1, 3@s2; step 3: 3@t2 first of 2@t1, 3@t2"
	w, err := ParseChoices(witness)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	mustSchedule(t, ctx, ReplayPolicy(w))
	if _, err := ctx.ExecuteAction(sym); err != nil {
		t.Fatal(err)
	}
	if got := FormatChoices(ctx.choicesTaken()); got != witness {
		t.Errorf("the run took %s, want %s", got, witness)
	}
}
