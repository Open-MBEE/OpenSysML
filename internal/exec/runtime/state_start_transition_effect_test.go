package runtime

import (
	"fmt"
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
			for _, state := range exec.ActiveStates() {
				active = append(active, state.Name)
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
