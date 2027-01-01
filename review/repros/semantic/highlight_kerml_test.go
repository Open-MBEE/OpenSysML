//go:build review_repro

package semanticrepro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/semtok"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A KerML document's `while` is a name, not a keyword; the lexer classifies it
// by the document kind the workspace holds. HighlightTokens must agree with
// semtok.Lexical for that kind.
func TestHighlightTokensUseDocumentKind(t *testing.T) {
	const text = "feature f : while;\n"
	ws := model.NewWorkspace()
	ws.OpenWithKind("model.kerml", []byte(text), 1, source.KindKerML)
	content, toks := ws.HighlightTokens("model.kerml")
	if len(content) == 0 {
		t.Fatal("no tokens/content")
	}
	for _, tok := range toks {
		if tok.Class == semtok.ClassKeyword && string(content[tok.Span.Offset:tok.Span.End()]) == "while" {
			t.Errorf("highlight.Tokens classified KerML name %q as keyword (token %+v); semtok.Lexical for KindKerML emits %d tokens", "while", tok, len(semtok.Lexical([]byte(text), source.KindKerML)))
		}
	}
}
