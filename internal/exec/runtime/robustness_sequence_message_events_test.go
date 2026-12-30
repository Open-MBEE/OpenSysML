package runtime

import (
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestRuntimeRobustnessSequenceMessageEvents pins the failure modes of a message whose ends the events of the
// lifelines give: each is a typed error, never a panic or a guess.
func TestRuntimeRobustnessSequenceMessageEvents(t *testing.T) {
	tests := []struct {
		name, body string
		want       error
	}{
		{"no event gives an end", `part client { event ping.sourceEvent; }
			part server { event occurrence got; }
			message ping;`, lower.ErrMessageEndUnowned},
		{"events of two lifelines give one end", `part a { event ping.sourceEvent; }
			part b { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping;`, lower.ErrMessageEndAmbiguous},
		{"an event gives the end of another message", `part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping; message pong;`, lower.ErrMessageEndUnowned},
		{"a then between unnamed events closes a cycle", `part client { event reply.targetEvent; then event request.sourceEvent; }
			part server { event request.targetEvent; then event reply.sourceEvent; }
			message request; message reply;`, lower.ErrSequenceCycle},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test { occurrence def Seq { `+tt.body+` } }`))
			_, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Seq", ast.DefOccurrence))
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}
