package runtime

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A transition out of the `start` shot a state inherits names the state the machine starts
// in whatever its effect, and the effect is performed once as the machine starts.
func TestStartTransitionStartsTheMachineAndRunsItsEffect(t *testing.T) {
	const bump = `
		action def Bump {
			inout counter : Integer;
			first start;
			action bumping { assign counter := counter + 10; }
			done;
			succession first start then bumping;
			succession first bumping then done;
		}`
	for name, tc := range map[string]struct {
		effect  string
		body    string
		assigns int
		want    int64
	}{
		"empty effect":            {effect: "do", want: 1},
		"anonymous action":        {effect: "do action", want: 1},
		"anonymous action's body": {effect: "do action { assign counter := counter + 10; }", assigns: 1, want: 11},
		"performed action":        {effect: "do bump", assigns: 1, want: 11},
		// The transition's body runs after its effect, as on any other transition.
		"effect and body": {effect: "do assign counter := counter + 10", body: "assign counter := counter * 3;", assigns: 2, want: 33},
		"body alone":      {body: "assign counter := counter * 3;", assigns: 1, want: 3},
	} {
		t.Run(name, func(t *testing.T) {
			end := ";"
			if tc.body != "" {
				end = "{ " + tc.body + " }"
			}
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
				private import ScalarValues::*;`+bump+`
				state Machine {
					attribute counter : Integer = 1;
					action bump : Bump;
					state idle;
					transition first start `+tc.effect+` then idle `+end+`
				}
			}`))
			trace := NewTraceRecorder()
			ctx.SetTrace(trace)
			sym := findSymbolByName(idx.DocumentRoot("<test>"), "Machine", ast.DefState)
			if sym == nil {
				t.Fatal("state machine Machine not found")
			}
			exec, err := newStateExecutor(ctx, sym, nil)
			if err != nil {
				t.Fatalf("newStateExecutor: %v", err)
			}
			if err := exec.initialize(); err != nil {
				t.Fatalf("initialize: %v", err)
			}
			var active []string
			for _, state := range exec.ActiveStateIDs() {
				active = append(active, exec.StateName(state))
			}
			if fmt.Sprint(active) != "[idle]" {
				t.Errorf("started in %v, want [idle]", active)
			}
			if got := exec.StateData()["counter"]; got.Kind != ValConst || got.Const.Int != tc.want {
				t.Errorf("counter = %v, want %d", got, tc.want)
			}
			// The effect assigns before the machine enters the state it starts in, once.
			assigns, entered := 0, false
			for _, r := range trace.Records() {
				switch text := r.Text(); {
				case r.Kind == TraceEntry:
					entered = true
				case strings.TrimSpace(text) == "stmt assign counter":
					if entered {
						t.Errorf("the effect assigned after the machine entered idle: %s", text)
					}
					assigns++
				}
			}
			if assigns != tc.assigns {
				t.Errorf("the trace records %d assignments by the effect, want %d", assigns, tc.assigns)
			}
		})
	}
}

// The effect of a nested state's `start` transition writes that state's own attribute, so
// the guard reading it afterwards sees the new value.
func TestNestedStartTransitionEffectWritesItsStatesAttribute(t *testing.T) {
	const sequential, parallel = "state outer {", "state outer parallel { state other; state region {"
	for name, tc := range map[string]struct{ open, start string }{
		"start shot":   {sequential, "transition first start do assign n := n + 10 then inner;"},
		"entry action": {sequential, "entry action boot; transition first boot do assign n := n + 10 then inner;"},
		// A substate of a parallel state starts as one of its regions and still owns its attributes.
		"start shot in a parallel substate":   {parallel, "transition first start do assign n := n + 10 then inner;"},
		"entry action in a parallel substate": {parallel, "entry action boot; transition first boot do assign n := n + 10 then inner;"},
	} {
		t.Run(name, func(t *testing.T) {
			closing := strings.Repeat("}", strings.Count(tc.open, "{"))
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
				private import ScalarValues::*;
				state Machine {
					entry; then outer;
					`+tc.open+`
						attribute n : Integer = 1;
						state inner;
						state big;
						`+tc.start+`
						transition first inner if n > 5 then big;
					`+closing+`
				}
			}`))
			sym := findSymbolByName(idx.DocumentRoot("<test>"), "Machine", ast.DefState)
			if sym == nil {
				t.Fatal("state machine Machine not found")
			}
			exec, err := newStateExecutor(ctx, sym, nil)
			if err != nil {
				t.Fatalf("newStateExecutor: %v", err)
			}
			if err := exec.initialize(); err != nil {
				t.Fatalf("initialize: %v", err)
			}
			if err := exec.RunToCompletion(); err != nil {
				t.Fatalf("RunToCompletion: %v", err)
			}
			var leaves []string
			for _, state := range exec.ActiveLeafIDs() {
				leaves = append(leaves, exec.StateName(state))
			}
			if !slices.Contains(leaves, "big") {
				t.Errorf("the machine rests in %v, want big among them: the effect's write to n was lost", leaves)
			}
		})
	}
}
