package lsp

import (
	"context"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// TestDefinitionUnnamedFlowPayloadRedefinition covers navigation from the feature
// a payload declared without a name redefines (`of :>> cargo : T`): it leads to
// that feature, not back to the payload, which only borrows its name.
func TestDefinitionUnnamedFlowPayloadRedefinition(t *testing.T) {
	src := `package P {
	item def FuelCommand;
	part def Endpoint { event occurrence sent; event occurrence received; }
	flow def Carry {
		ref item cargo;
	}
	occurrence def I {
		ref part sender : Endpoint;
		ref part receiver : Endpoint;
		message m : Carry of :>> cargo : FuelCommand from sender.sent to receiver.received;
	}
}`
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/flow_payload_redefinition.sysml").FsPath()
	ws.Open(name, []byte(src), 1)

	locs, err := definitions(t, s, context.Background(), &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), strings.Index(src, ":>> cargo")+len(":>> ")),
		},
	})
	if err != nil {
		t.Fatalf("Definition err = %v", err)
	}
	if len(locs) != 1 {
		t.Fatalf("locations = %d, want 1", len(locs))
	}
	// Lines are 0-based: `ref item cargo` is line 4, the message line 9.
	if got := locs[0].Range.Start.Line; got != 4 {
		t.Errorf("definition line = %d, want 4: the redefined feature, not the payload on line 9", got)
	}
}
