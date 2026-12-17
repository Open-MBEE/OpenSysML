package lsp

import (
	"context"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const impliedMemberChainSrc = `package P {
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
		message m of Fuel from tank to engine;
		ref p :> f.payload;
		ref q :> m.payload;
	}
	attribute def Go;
	state def Drive {
		state idle;
		transition t first idle accept Go then moving;
		state moving;
		ref link :> t.transitionLink;
	}
}
`

// Hover on a chain's last segment names the feature a flow's or a transition's notation implies by
// the name it takes from the library feature it redefines (KerML 8.3.3.3.4).
func TestHoverNamesAnImpliedFeature(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/implied-hover.sysml").FsPath()
	ws.Open(name, []byte(impliedMemberChainSrc), 1)
	for _, tc := range []struct{ chain, want string }{
		{"f.payload", "payload : Fuel"},
		{"m.payload", "payload : Fuel"},
		{"t.transitionLink", "transitionLink : HappensBefore"},
	} {
		offset := strings.Index(impliedMemberChainSrc, tc.chain) + strings.Index(tc.chain, ".") + 2
		hover, err := s.Hover(context.Background(), &protocol.HoverParams{
			TextDocumentPositionParams: protocol.TextDocumentPositionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
				Position:     offsetToPosition([]byte(impliedMemberChainSrc), offset),
			},
		})
		if err != nil {
			t.Fatalf("Hover(%s): %v", tc.chain, err)
		}
		if got := hoverMarkup(t, hover).Value; !strings.Contains(got, tc.want) {
			t.Errorf("hover on %s is %q, want it to state %q", tc.chain, got, tc.want)
		}
	}
}

// Completion before the last segment of a chain a usage already subsets judges each member in that
// segment's place, so what the feature written there conflicts with stays listed.
func TestCompletionBeforeAWrittenChainSegmentKeepsInheritedMembers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		marker string
		want   []string
	}{
		{"p :> f.", []string{"payload", "source", "target", "isMove", "isPush", "payloadNum", "isClosed", "subperformances"}},
		{"q :> m.", []string{"payload", "sourceEvent", "targetEvent", "payloadNum", "isClosed", "subperformances"}},
	} {
		items := completionAt(t, impliedMemberChainSrc, tc.marker)
		for _, label := range tc.want {
			if _, ok := items[label]; !ok {
				t.Errorf("after %q, %s is not offered", tc.marker, label)
			}
		}
	}
}
