package runtime

import (
	"fmt"
	goruntime "runtime"
	"testing"
)

// forkLoopModel passes n times through a fork whose two branches write one attribute.
func forkLoopModel(n int) string {
	return fmt.Sprintf(`package test {
	private import ScalarValues::*;

	action def Use {
		out attribute r : Integer := 0;
		attribute i : Integer := 0;
		first start;
		then merge m;
		then fork f;
		then s1;
		then s2;
		action s1 { assign r := 1; }
		action s2 { assign r := 2; }
		join j;
		first s1 then j;
		first s2 then j;
		first j then inc;
		action inc { assign i := i + 1; }
		then decide d;
		if i < %[1]d then m;
		if i >= %[1]d then done;
	}
}`, n)
}

// forkLoopBytes is what a run of n passes through the fork allocates, in bytes.
func forkLoopBytes(t *testing.T, n int) uint64 {
	t.Helper()
	m := parseLibraryModel(t, forkLoopModel(n))
	sym := m.action(t, "Use")
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	if _, err := ctx.ExecuteAction(sym); err != nil {
		t.Fatal(err)
	}
	goruntime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A step that lists its token order ahead of its move's choices moves them where
// they are, so a pass through a fork costs the same however many came before it.
func TestListingAStepsOrderFirstCostsTheSameOnEveryPass(t *testing.T) {
	const passes, times, bound = 250, 4, 1.5
	short, long := forkLoopBytes(t, passes), forkLoopBytes(t, passes*times)
	got := float64(long) / float64(short) / times
	t.Logf("%d passes allocate %d bytes, %d allocate %d: %.2f times as much a pass", passes, short, passes*times, long, got)
	if got > bound {
		t.Errorf("a pass of the longer run allocates %.2f times what one of the shorter does, want at most %.1f", got, bound)
	}
}

// A snapshot taken before a step shares its choices' array with the run after it.
// Restored after that run listed a step's order first, it holds what it held.
func TestSnapshotBeforeAStepHoldsItsChoicesAfterTheStepListedItsOrder(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, nestedForkModel)
	sym := m.action(t, "Use")
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	run := func(witness string) (outcome, choices string) {
		t.Helper()
		w, err := ParseChoices(witness)
		if err != nil {
			t.Fatal(err)
		}
		mustSchedule(t, ctx, ReplayPolicy(w))
		outputs, err := ctx.ExecuteAction(sym)
		if err != nil {
			t.Fatal(err)
		}
		return ctx.ActionOutcome(outputs).String(), FormatChoices(ctx.choicesTaken())
	}
	const (
		before = "step 3: 2@s1 first of 2@s1, 3@s2; step 3: 3@t2 first of 2@t1, 3@t2"
		after  = "step 3: 2@s1 first of 2@s1, 3@s2; step 3: 2@t1 first of 2@t1, 3@t2"
	)
	var held string
	for range 3 {
		_, held = run(before)
	}
	if len(ctx.choices) == cap(ctx.choices) {
		t.Fatalf("the %d choices fill their array, so the next run shares none of it", len(ctx.choices))
	}
	snapshot, err := ctx.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	outcome, choices := run(after)
	snapshot.Restore()
	if got := FormatChoices(ctx.choicesTaken()); got != held {
		t.Errorf("the restored context holds %s, want %s", got, held)
	}
	if again, taken := run(after); again != outcome || taken != choices {
		t.Errorf("the run from the snapshot reached %s by %s, want %s by %s",
			again, taken, outcome, choices)
	}
}
