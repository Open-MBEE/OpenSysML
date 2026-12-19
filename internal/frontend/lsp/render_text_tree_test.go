//go:build !sysml_lsp_core

package lsp

import (
	"encoding/json"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const textTreeModel = `package P {
	calc def Banner {
		"Week one:

Week two:
  done"
	}
	part def After;
	part a : After;
}
`

func renderAs(t *testing.T, s *Server, docURI uri.URI, viewName string, form view.Form) RenderResult {
	t.Helper()
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         viewName,
		Form:         string(form),
	})
	if err != nil {
		t.Fatalf("render %s as %s: %v", viewName, form, err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	return out
}

// A text artifact's textTree is the lines its node tree takes, so a client finds the
// tree without reading the layout, which the multi-line string literal mimics.
func TestRenderTextTreeIsTheLinesOfTheNodeTree(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "banner.sysml", textTreeModel)
	for _, tc := range []struct {
		view string
		want string
	}{
		{"#action", "calc def Banner\n  result\n    \"Week one:\n\nWeek two:\n  done\"\n  out ^result\n"},
		{"#tree", "calc def Banner\npart def After\npart a\n"},
	} {
		out := renderAs(t, s, docURI, tc.view, view.FormText)
		if out.TextTree == nil {
			t.Fatalf("%s: no textTree in %q", tc.view, out.Artifact)
		}
		lines := strings.SplitAfter(out.Artifact, "\n")
		if got := strings.Join(lines[out.TextTree.Start:out.TextTree.End], ""); got != tc.want {
			t.Errorf("%s: textTree %+v holds %q, want %q", tc.view, *out.TextTree, got, tc.want)
		}
	}
}

// Only a text artifact that writes a node tree carries textTree.
func TestRenderTextTreeIsAbsentWithoutATextTree(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "banner.sysml", textTreeModel)
	for _, tc := range []struct {
		view string
		form view.Form
	}{
		{"#tree", view.FormDot},
		{"#state", view.FormText},
		{"#table", view.FormText},
	} {
		if out := renderAs(t, s, docURI, tc.view, tc.form); out.TextTree != nil {
			t.Errorf("%s as %s: textTree = %+v, want none", tc.view, tc.form, *out.TextTree)
		}
	}
}
