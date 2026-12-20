package lsp

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// TestReflectedEncoderMatchesGenerated proves the reflection path of a WebAssembly build writes the
// bytes of the native build's generated encoders, over the value shapes an LSP session carries.
func TestReflectedEncoderMatchesGenerated(t *testing.T) {
	t.Parallel()
	pos := protocol.Position{Line: 3, Character: 7}
	end := protocol.Position{Line: 4, Character: 1}
	rng := protocol.Range{Start: pos, End: end}
	loc := protocol.Location{URI: uri.URI("file:///a.sysml"), Range: rng}
	markup := &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: "**x**"}
	rationale := "because"

	values := map[string]any{
		"position": pos,
		"range":    rng,
		"diagnostic": protocol.Diagnostic{
			Range:    rng,
			Severity: protocol.DiagnosticSeverityWarning,
			Code:     protocol.String("W1"),
			Source:   protocol.NewOptional("sysml"),
			Message:  protocol.String("careful"),
			Tags:     protocol.NewDiagnosticTags(protocol.DiagnosticTagUnnecessary),
			RelatedInformation: []protocol.DiagnosticRelatedInformation{{
				Location: loc, Message: "here",
			}},
		},
		"diagnostics": []protocol.Diagnostic{
			{Range: rng, Message: protocol.String("one")},
			{Range: rng, Message: markup},
		},
		"hover":        protocol.Hover{Contents: markup, Range: &rng},
		"hover-string": protocol.Hover{Contents: protocol.String("plain")},
		"completion": protocol.CompletionList{
			IsIncomplete: true,
			Items: []protocol.CompletionItem{{
				Label:         "item",
				Kind:          protocol.CompletionItemKindFunction,
				Detail:        protocol.NewOptional("detail"),
				Documentation: markup,
				Deprecated:    protocol.NewOptional(false),
				TextEdit:      &protocol.TextEdit{Range: rng, NewText: "item()"},
				Data:          []byte(`{"element":"A::B"}`),
			}},
		},
		"inlay-hint": protocol.InlayHint{
			Position: pos,
			Label: protocol.InlayHintLabelPartSlice{{
				Value:    ": T",
				Tooltip:  markup,
				Location: loc,
			}},
			Kind:        protocol.InlayHintKindType,
			PaddingLeft: &[]bool{true}[0],
			Data:        []byte(`{"n":1}`),
		},
		"folding-ranges": []protocol.FoldingRange{
			{StartLine: 1, StartCharacter: new(uint32(0)), EndLine: 3, EndCharacter: new(uint32(2))},
			{StartLine: 4, EndLine: 6, Kind: protocol.FoldingRangeKindImports},
		},
		"code-action": protocol.CodeAction{
			Title: "fix",
			Kind:  &[]protocol.CodeActionKind{protocol.CodeActionKindQuickFix}[0],
			Edit: &protocol.WorkspaceEdit{
				Changes: map[uri.URI][]protocol.TextEdit{
					uri.URI("file:///a.sysml"): {{
						Range:   rng,
						NewText: "x",
					}},
				},
				DocumentChanges: []protocol.DocumentChange{
					&protocol.TextDocumentEdit{
						TextDocument: protocol.OptionalVersionedTextDocumentIdentifier{
							TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI("file:///a.sysml")},
							Version:                &[]int32{1}[0],
						},
						Edits: []protocol.TextDocumentEditElement{
							&protocol.TextEdit{Range: rng, NewText: "y"},
						},
					},
				},
			},
			Command: protocol.Command{
				Title:     "later",
				Command:   "sysml.x",
				Arguments: []protocol.LSPAny{[]byte(`{"k":"v"}`)},
			},
			IsPreferred: &[]bool{true}[0],
			Data:        []byte(`{"id":7}`),
		},
		"document-symbol": protocol.DocumentSymbolSlice{{
			Name:           "A",
			Detail:         &rationale,
			Kind:           protocol.SymbolKindClass,
			Tags:           []protocol.SymbolTag{protocol.SymbolTagDeprecated},
			Range:          rng,
			SelectionRange: rng,
			Children:       []protocol.DocumentSymbol{{Name: "b", Kind: protocol.SymbolKindProperty, Range: rng, SelectionRange: rng}},
		}},
		"semantic-tokens": protocol.SemanticTokens{ResultID: &rationale, Data: []uint32{0, 1, 2, 3, 4}},
		"workspace-symbol": protocol.WorkspaceSymbolSlice{
			{
				BaseSymbolInformation: protocol.BaseSymbolInformation{
					Name: "A", Kind: protocol.SymbolKindClass,
				},
				Location: &protocol.Location{URI: uri.URI("file:///a.sysml"), Range: rng},
			},
		},
		"content-change": protocol.DidChangeTextDocumentParams{
			TextDocument: protocol.VersionedTextDocumentIdentifier{
				Version: 2, TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI("file:///a.sysml")},
			},
			ContentChanges: []protocol.TextDocumentContentChangeEvent{
				&protocol.TextDocumentContentChangePartial{Range: rng, Text: "z"},
				&protocol.TextDocumentContentChangeWholeDocument{Text: "all"},
			},
		},
		"initialize": protocol.InitializeResult{
			Capabilities: protocol.ServerCapabilities{
				PositionEncoding: protocol.PositionEncodingKindUTF16,
				TextDocumentSync: protocol.TextDocumentSyncKindIncremental,
				HoverProvider:    protocol.Boolean(true),
				CompletionProvider: &protocol.CompletionOptions{
					ResolveProvider:   &[]bool{true}[0],
					TriggerCharacters: []string{"."},
				},
				DocumentSymbolProvider: protocol.Boolean(true),
				SemanticTokensProvider: &protocol.SemanticTokensOptions{
					WorkDoneProgressOptions: protocol.WorkDoneProgressOptions{WorkDoneProgress: &[]bool{true}[0]},
					Legend:                  protocol.SemanticTokensLegend{TokenTypes: []string{"class"}, TokenModifiers: []string{"declaration"}},
					Full:                    protocol.Boolean(true),
				},
				Experimental: []byte(`{"openSysmlRender":true,"forms":["dot","mermaid"]}`),
			},
			ServerInfo: protocol.ServerInfo{Name: "sysml-lsp", Version: protocol.NewOptional(rationale)},
		},
		"experimental": map[string]any{
			"openSysmlRender": true,
			"forms":           []string{"dot", "mermaid"},
			"n":               3,
		},
	}

	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			want, err := protocol.Marshal(value)
			if err != nil {
				t.Fatalf("protocol.Marshal: %v", err)
			}
			got, err := marshalReflected(value)
			if err != nil {
				t.Fatalf("marshalReflected: %v", err)
			}
			if bytes.Equal(got, want) {
				return
			}
			// A bare map encodes in iteration order; only its value is contract.
			if name == "experimental" {
				var gotValue, wantValue any
				if json.Unmarshal(got, &gotValue) != nil || json.Unmarshal(want, &wantValue) != nil ||
					!reflect.DeepEqual(gotValue, wantValue) {
					t.Errorf("reflection encoder differs:\n got: %s\nwant: %s", got, want)
				}
				return
			}
			t.Errorf("reflection encoder differs:\n got: %s\nwant: %s", got, want)
		})
	}
}
