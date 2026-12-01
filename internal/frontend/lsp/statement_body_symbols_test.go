package lsp

import (
	"context"
	"slices"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const statementBodySource = `package R {
	part def P;
	action def A {
		in part t : P;
		attribute x : ScalarValues::Integer;
		assign x := 1 { action inBare; }
		send new P() to t { action inSend; }
		action named assign x := 2 { action inNamed; }
		if x > 0 { assign x := 4 { action inBranch; } } else { send new P() to t { action inElse; } }
		while x > 0 { assign x := 5 { action inLoop; } }
		assign x := 6 { assign x := 7 { action inNested; } }
		state st {
			state s1;
			state s2;
			transition tn first s1 do assign x := 3 { action inNamedEffect; } then s2;
			transition first s2 do assign x := 3 { action inBareEffect; } then s1;
		}
	}
}`

var statementBodyNames = []string{
	"inBare", "inSend", "inNamed", "inBranch", "inElse", "inLoop", "inNested", "inNamedEffect", "inBareEffect",
}

func wantEachOnce(t *testing.T, what string, names []string) {
	t.Helper()
	for _, want := range statementBodyNames {
		if n := len(slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s != want })); n != 1 {
			t.Errorf("%s = %v, want %s once, got %d", what, names, want, n)
		}
	}
}

// The members of an unnamed assignment's or send's body are listed in the outline under the
// action that owns the statement, as those of a named one are under its name, wherever the
// statement stands: in a branch, a loop, another such body or an unnamed transition's effect.
func TestStatementBodyDocumentSymbols(t *testing.T) {
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/statementbody.sysml").FsPath()
	ws.Open(name, []byte(statementBodySource), 1)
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
	wantEachOnce(t, "document symbols", names)
}

// The workspace symbol search finds the same members.
func TestStatementBodyWorkspaceSymbols(t *testing.T) {
	ws := model.NewWorkspace()
	s := NewServer(ws)
	ws.Open("statementbody.sysml", []byte(statementBodySource), 1)
	got, err := workspaceSymbols(t, s, context.Background(), &protocol.WorkspaceSymbolParams{Query: "in"})
	if err != nil {
		t.Fatalf("Symbols err = %v", err)
	}
	var names []string
	for _, info := range got {
		names = append(names, info.Name)
	}
	wantEachOnce(t, "workspace symbols", names)
}
