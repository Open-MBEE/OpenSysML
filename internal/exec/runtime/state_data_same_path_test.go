package runtime

import (
	"errors"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"maps"
	"slices"
	"testing"
)

// Two states written with one path share a key of the state data. The first
// declared keeps it on every call, whichever order the states are held in.
func TestStateDataIsTheSameOnEveryCallForStatesWrittenWithOnePath(t *testing.T) {
	exec := stateExecutorForSource(t, "M", `package test {
		private import ScalarValues::*;
		state def M parallel {
			state r { entry; then s; state s { attribute v : Integer = 1; } }
			state r { entry; then s; state s { attribute v : Integer = 2; attribute w : Integer = 3; } }
		}
	}`)
	for call := range 200 {
		data, err := exec.StateDataWithError()
		if err != nil {
			t.Fatalf("call %d: %v", call, err)
		}
		if got := FormatValue(data["r.s.v"]); got != "1" {
			t.Fatalf("call %d: r.s.v = %s, want the first declared state's 1", call, got)
		}
		if got := FormatValue(data["r.s.w"]); got != "3" {
			t.Fatalf("call %d: r.s.w = %s, want the 3 only the second state holds", call, got)
		}
	}
}

// The error reported of several states whose values cannot be derived is the
// first declared state's, on every call.
func TestStateDataReportsTheFirstDeclaredStatesDerivationError(t *testing.T) {
	exec := stateExecutorForSource(t, "M", `package test {
		private import ScalarValues::*;
		state def M {
			entry; then a;
			state a { attribute v : Integer = 1; }
			state b { attribute v : Integer = 2; }
			state c { attribute v : Integer = 3; }
			state d { attribute v : Integer = 4; }
		}
	}`)
	states := slices.Sorted(maps.Keys(exec.stateAttrs))
	if len(states) < 4 {
		t.Fatalf("states holding attributes = %d, want the four declared", len(states))
	}
	for _, state := range states {
		name := exec.nameOfState(state)
		exec.stateAttrs[state] = map[string]Value{}
		exec.stateAttrCells[state] = &bodyCells{
			vars:  map[string]Value{},
			cells: map[string]*bodyCell{name: {name: name, binding: &bodyBinding{}}},
			order: []string{name},
		}
	}
	first := exec.nameOfState(states[0])
	for call := range 200 {
		_, err := exec.StateDataWithError()
		if err == nil {
			t.Fatalf("call %d: no derivation error", call)
		}
		if want := "body binding " + first + " has no evaluation context"; err.Error() != want {
			t.Fatalf("call %d: error = %q, want %q", call, err, want)
		}
	}
}

// A released machine refuses every step with ErrExecutorReleased, takes no
// event, counts as finished, and stays released however often it is let go of.
func TestRuntimeRobustnessReleasedStateExecutor(t *testing.T) {
	const src = `package test {
		state def M { entry; then init; state init; state waiting; transition first init accept after 10 then waiting; }
	}`
	t.Run("steps are refused", func(t *testing.T) {
		exec := stateExecutorForSource(t, "M", src)
		exec.Release()
		exec.Release()
		steps := map[string]func() error{
			"RunToCompletion":  exec.RunToCompletion,
			"RunToQuiescence":  exec.RunToQuiescence,
			"ProcessNextEvent": exec.ProcessNextEvent,
			"RunDoRound":       func() error { _, err := exec.RunDoRound(); return err },
			"PollChangeEvents": func() error { _, err := exec.PollChangeEvents(); return err },
		}
		for name, step := range steps {
			if err := step(); !errors.Is(err, ErrExecutorReleased) {
				t.Errorf("%s after Release = %v, want ErrExecutorReleased", name, err)
			}
		}
		if !exec.finished() {
			t.Error("a released machine is not finished")
		}
	})
	t.Run("events are dropped", func(t *testing.T) {
		exec := stateExecutorForSource(t, "M", src)
		queued := exec.EventQueue().Len()
		exec.Release()
		exec.SendSignal("x", nil)
		exec.invokeOperation("op", nil)
		if got := exec.EventQueue().Len(); got != queued {
			t.Errorf("events queued = %d after sending to a released machine, want the %d from before", got, queued)
		}
	})
	t.Run("nothing reaches it from outside", func(t *testing.T) {
		exec := stateExecutorForSource(t, "M", `package test {
			private import ScalarValues::*;
			state def M { attribute n : Integer = 0; entry; then init; state init; }
		}`)
		exec.SendSignal("x", nil)
		if !exec.HasPendingWork() {
			t.Fatal("a machine with a signal queued reports no pending work")
		}
		state := exec.State()
		exec.Release()
		if exec.HasPendingWork() {
			t.Error("a released machine reports pending work")
		}
		value := Value{Kind: ValConst, Const: semantics.IntValue(1)}
		if err := exec.Enqueue(QueuedEvent{Signal: "x", Value: &value}); !errors.Is(err, ErrExecutorReleased) {
			t.Errorf("Enqueue after Release = %v, want ErrExecutorReleased", err)
		}
		if err := exec.WriteAttribute("n", value); !errors.Is(err, ErrExecutorReleased) {
			t.Errorf("WriteAttribute after Release = %v, want ErrExecutorReleased", err)
		}
		if exec.Suspend() || exec.Resume() || exec.State() != state {
			t.Errorf("Suspend or Resume moved a released machine from %v to %v", state, exec.State())
		}
	})
	t.Run("a snapshot restores the release", func(t *testing.T) {
		exec := stateExecutorForSource(t, "M", src)
		snap, err := exec.snapshot()
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		exec.Release()
		snap.Restore()
		if err := exec.RunToCompletion(); err != nil {
			t.Errorf("RunToCompletion after restoring to before Release = %v", err)
		}
	})
}
