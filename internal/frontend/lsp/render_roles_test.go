//go:build !sysml_lsp_core

package lsp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"go.lsp.dev/protocol"
)

// A request's roles draws the roles cases have alike as one node in the artifact and the data under shared, and each
// case's own under separate, the default; an unknown drawing is refused by name, and the capability lists the two.
func TestRenderSharesCaseRolesOnRequest(t *testing.T) {
	t.Parallel()
	const cases = `package Demo {
    part def Machine; part def User;
    use case def Start { subject machine : Machine; actor user : User; }
    use case def Stop { subject machine : Machine; actor user : User; }
}
`
	s, docURI := renderServer(t, "cases.sysml", cases)
	result := func(t *testing.T, roles string) RenderResult {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "#case:Demo", Form: string(view.FormText), Roles: roles,
		})
		if err != nil {
			t.Fatalf("render roles=%q: %v", roles, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		return out
	}
	users := func(result RenderResult) int {
		n := 0
		for _, node := range result.Nodes {
			if node.Kind == "actor" && node.Name == "user" {
				n++
			}
		}
		return n
	}
	plain, shared := result(t, ""), result(t, "shared")
	if users(plain) != 2 || strings.Count(plain.Artifact, "actor user") != 2 {
		t.Errorf("the default draws each case's actor:\n%s", plain.Artifact)
	}
	if separate := result(t, "separate"); separate.Artifact != plain.Artifact || len(separate.Nodes) != len(plain.Nodes) {
		t.Errorf("separate differs from the default:\n%s", separate.Artifact)
	}
	if users(shared) != 1 || strings.Count(shared.Artifact, "actor user") != 1 || strings.Count(shared.Artifact, "subject machine") != 1 {
		t.Errorf("shared draws the roles the cases share more than once:\n%s", shared.Artifact)
	}
	if len(shared.Edges) != len(plain.Edges) || len(shared.Nodes) != len(plain.Nodes)-2 {
		t.Errorf("shared draws %d nodes and %d edges of the default's %d and %d, want two nodes fewer and every edge",
			len(shared.Nodes), len(shared.Edges), len(plain.Nodes), len(plain.Edges))
	}
	_, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "#case:Demo", Roles: "merged",
	})
	if err == nil || !strings.Contains(err.Error(), `unknown role drawing "merged"`) || !strings.Contains(err.Error(), "separate, shared") {
		t.Errorf("err = %v, want it to refuse the drawing by name", err)
	}
	if got := renderRolesNames(); !slices.Equal(got, []string{"separate", "shared"}) {
		t.Errorf("the capability lists %v", got)
	}
}
