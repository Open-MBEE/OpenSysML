package lsp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A project's .editorconfig outranks the editor's own tab settings and the
// keepLineBreaks setting; without one the editor's settings stand.
func TestFormattingPrefersEditorConfig(t *testing.T) {
	const src = "package P {\npart x : A { part y; }\n}\n"
	for _, tc := range []struct {
		name, config, want string
	}{
		{"none", "", "package P {\n\tpart x : A {\n\t\tpart y;\n\t}\n}\n"},
		{"indent", "root = true\n[*.sysml]\nindent_style = space\nindent_size = 2\n",
			"package P {\n  part x : A {\n    part y;\n  }\n}\n"},
		{"kept lines", "root = true\n[*]\nsysml_keep_line_breaks = true\nend_of_line = crlf\n",
			"package P {\r\n\tpart x : A { part y; }\r\n}\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			// A root file with no section keeps one above the temp dir out of the test.
			config := tc.config
			if config == "" {
				config = "root = true\n"
			}
			if err := os.WriteFile(filepath.Join(dir, ".editorconfig"), []byte(config), 0o644); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(dir, "m.sysml")
			ws := model.NewWorkspace()
			ws.Open(name, []byte(src), 1)
			edits, err := NewServer(ws).Formatting(context.Background(), &protocol.DocumentFormattingParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
				Options:      protocol.FormattingOptions{TabSize: 8, InsertSpaces: false},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := applyEdits(t, src, edits); got != tc.want {
				t.Errorf("formatted %q, want %q", got, tc.want)
			}
		})
	}
}
