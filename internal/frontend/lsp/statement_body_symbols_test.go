package lsp

import (
	"context"
	"slices"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// The members of an unnamed assignment's or send's body are listed in the outline under the
// action that owns the statement, as those of a named one are under its name.
func TestStatementBodyDocumentSymbols(t *testing.T) {
	const src = `package R {
	part def P;
	action def A {
		in part t : P;
		attribute x : ScalarValues::Integer;
		assign x := 1 { action inBare; }
		send new P() to t { action inSend; }
		action named assign x := 2 { action inNamed; }
		state st {
			state s1;
			state s2;
			transition tn first s1 do assign x := 3 { action inNamedEffect; } then s2;
		}
	}
}`
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/statementbody.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	out, err := documentSymbols(t, s, context.Background(), &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
	})
	if err != nil {
		t.Fatalf("DocumentSymbol err = %v", err)
	}
	var names []string
	var walk func([]protocol.DocumentSymbol)
	walk = func(syms []protocol.DocumentSymbol) {
		for _, ds := range syms {
			names = append(names, ds.Name)
			walk(ds.Children)
		}
	}
	walk(out)
	for _, want := range []string{"inBare", "inSend", "inNamed", "inNamedEffect"} {
		if n := len(slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s != want })); n != 1 {
			t.Errorf("document symbols = %v, want %s once, got %d", names, want, n)
		}
	}
}
