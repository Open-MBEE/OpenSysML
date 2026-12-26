package lsptools

import (
	"context"
	"fmt"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
)

// OpenDocumentInput names a document and the text to hold open for it.
type OpenDocumentInput struct {
	Path string `json:"path" jsonschema:"the document, absolute or relative to the workspace root; it need not exist on disk yet"`
	Text string `json:"text" jsonschema:"the full text to hold as the document's content"`
}

// UpdateDocumentInput replaces the text of an open document.
type UpdateDocumentInput struct {
	Path string `json:"path" jsonschema:"an open document, absolute or relative to the workspace root"`
	Text string `json:"text" jsonschema:"the full new text of the document"`
}

// CloseDocumentInput names the open document to release.
type CloseDocumentInput struct {
	Path string `json:"path" jsonschema:"an open document, absolute or relative to the workspace root"`
}

// CheckTextInput names a document and the text proposed for it.
type CheckTextInput struct {
	Path string `json:"path" jsonschema:"the document the text is proposed for, absolute or relative to the workspace root; it need not exist on disk yet"`
	Text string `json:"text" jsonschema:"the full proposed text of the document, at most 1 MiB"`
}

// CheckTextResult is what the workspace would report with the proposed text
// in place of the document.
type CheckTextResult struct {
	Path        string       `json:"path"`
	Diagnostics []Diagnostic `json:"diagnostics" jsonschema:"the diagnostics of the proposed text"`
	Elsewhere   []Diagnostic `json:"elsewhere" jsonschema:"diagnostics the proposed text would add to the other documents of the workspace"`
	Errors      int          `json:"errors" jsonschema:"errors among diagnostics and elsewhere"`
	Warnings    int          `json:"warnings" jsonschema:"warnings among diagnostics and elsewhere"`
}

// MaxCheckTextBytes bounds the text check_text analyzes in one call.
const MaxCheckTextBytes = 1 << 20

// DocumentState reports an open document's version and diagnostics after a
// change.
type DocumentState struct {
	Path        string       `json:"path"`
	Version     int          `json:"version" jsonschema:"the buffer's version, incremented by each update"`
	Open        bool         `json:"open" jsonschema:"whether the server now holds an open buffer for the document"`
	Diagnostics []Diagnostic `json:"diagnostics" jsonschema:"the diagnostics of the text now held"`
}

func registerSync(s *mcp.Server, h *Host) {
	toolkit.AddTool(s, &mcp.Tool{
		Name: "check_text",
		Description: "Check proposed text for a document in one call, before writing it: the text is analyzed in place of the document against the rest of the workspace, " +
			"and the workspace is left as it was: a buffer held open gets its text back, at a later version. Nothing is written to disk and nothing stays open. " +
			"Returns the diagnostics of the text and those it would add to other documents. The text is at most 1 MiB.",
		Annotations: toolkit.ReadOnly("Check text"),
	}, writing(h, h.checkText))
	toolkit.AddTool(s, &mcp.Tool{
		Name: "open_document",
		Description: "Hold a document open with the given text, as an editor buffer the server analyzes instead of the file on disk, " +
			"so text can be checked (diagnostics, hover, render) before it is written. Nothing is written to disk; close_document reverts to the file. " +
			"format, rename and apply_model_edit with apply=true write the buffer, unless the file changed on disk since it was opened. " +
			"Returns the diagnostics of the text.",
		Annotations: toolkit.Mutating("Open document", true),
	}, writing(h, func(ctx context.Context, _ *mcp.CallToolRequest, in OpenDocumentInput) (*mcp.CallToolResult, DocumentState, error) {
		ref, err := h.resolve(in.Path)
		if err != nil || ref.library {
			return nil, DocumentState{}, orLibrary(err, "a standard library document cannot be opened for editing")
		}
		disk, err := readDisk(ref.name)
		if err != nil {
			return nil, DocumentState{}, err
		}
		// Reopening keeps the snapshot taken when the buffer began, so an edit
		// made on disk meanwhile is not silently accepted as the baseline.
		if seen, open := h.opened[ref.name]; open {
			if !disk.same(seen) {
				return nil, DocumentState{}, fmt.Errorf("%s changed on disk while it was held open; close_document and open it again with the text to keep", h.display(ref.uri()))
			}
			disk = seen
		}
		err = h.Server.DidOpen(indexing(ctx), &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: ref.uri(), LanguageID: "sysml", Version: 1, Text: in.Text,
		}})
		if err != nil {
			return nil, DocumentState{}, err
		}
		h.opened[ref.name] = disk
		return h.state(ref)
	}))
	toolkit.AddTool(s, &mcp.Tool{
		Name:        "update_document",
		Description: "Replace the text of a document held open by open_document and re-analyze it. Nothing is written to disk. Returns the diagnostics of the new text.",
		Annotations: toolkit.Mutating("Update document", true),
	}, writing(h, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateDocumentInput) (*mcp.CallToolResult, DocumentState, error) {
		ref, err := h.resolve(in.Path)
		if err != nil || ref.library {
			return nil, DocumentState{}, orLibrary(err, "a standard library document cannot be edited")
		}
		if !slices(h.Workspace.OpenNames(), ref.name) {
			return nil, DocumentState{}, fmt.Errorf("%s is not open; call open_document first", h.display(ref.uri()))
		}
		if err := h.replace(ctx, ref.name, in.Text); err != nil {
			return nil, DocumentState{}, err
		}
		return h.state(ref)
	}))
	toolkit.AddTool(s, &mcp.Tool{
		Name:        "close_document",
		Description: "Release a document held open by open_document: the server goes back to the file on disk (or forgets the document when there is no file). Nothing is written.",
		Annotations: toolkit.Mutating("Close document", true),
	}, writing(h, func(ctx context.Context, _ *mcp.CallToolRequest, in CloseDocumentInput) (*mcp.CallToolResult, DocumentState, error) {
		ref, err := h.resolve(in.Path)
		if err != nil || ref.library {
			return nil, DocumentState{}, orLibrary(err, "a standard library document is never open")
		}
		if !slices(h.Workspace.OpenNames(), ref.name) {
			return nil, DocumentState{}, fmt.Errorf("%s is not open", h.display(ref.uri()))
		}
		if err := h.Server.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: ref.uri()}}); err != nil {
			return nil, DocumentState{}, err
		}
		delete(h.opened, ref.name)
		h.Refresh(ctx)
		state := DocumentState{Path: h.display(ref.uri()), Diagnostics: []Diagnostic{}}
		if doc := h.Workspace.Document(ref.name); doc != nil {
			state.Version = doc.Version
			state.Diagnostics = h.diagnosticsOf(ref)
		}
		return text(renderDiagnostics(state.Diagnostics, state.Path+" closed")), state, nil
	}))
}

// orLibrary is err when set, else an error with the library message.
func orLibrary(err error, msg string) error {
	if err != nil {
		return err
	}
	return fmt.Errorf("%s", msg)
}

// state reports an open document's version and current diagnostics.
func (h *Host) state(ref docRef) (*mcp.CallToolResult, DocumentState, error) {
	doc := h.Workspace.Document(ref.name)
	if doc == nil {
		return nil, DocumentState{}, fmt.Errorf("%s was not indexed", h.display(ref.uri()))
	}
	state := DocumentState{Path: h.display(ref.uri()), Version: doc.Version, Open: true, Diagnostics: h.diagnosticsOf(ref)}
	return text(renderDiagnostics(state.Diagnostics, state.Path+" (version "+fmt.Sprint(doc.Version)+")")), state, nil
}

// checkText serves check_text: it holds the proposed text as the document's
// buffer for the length of the call and puts back what was there.
func (h *Host) checkText(ctx context.Context, _ *mcp.CallToolRequest, in CheckTextInput) (_ *mcp.CallToolResult, res CheckTextResult, err error) {
	if len(in.Text) > MaxCheckTextBytes {
		return nil, CheckTextResult{}, fmt.Errorf("the text is %d bytes; check_text takes at most %d", len(in.Text), MaxCheckTextBytes)
	}
	ref, err := h.resolve(in.Path)
	if err != nil || ref.library {
		return nil, CheckTextResult{}, orLibrary(err, "a standard library document cannot be checked with other text")
	}
	h.Refresh(ctx)
	elsewhere, err := h.diagnosticsElsewhere(ctx, ref)
	if err != nil {
		return nil, CheckTextResult{}, err
	}
	before := map[Diagnostic]int{}
	for _, d := range elsewhere {
		before[d]++
	}
	path := h.display(ref.uri())
	// The workspace is put back even when the caller has gone away.
	restore, err := h.holdText(ctx, ref, in.Text)
	if err != nil {
		return nil, CheckTextResult{}, err
	}
	defer func() {
		if failed := restore(context.WithoutCancel(ctx)); failed != nil && err == nil {
			err = fmt.Errorf("restoring %s after the check: %w", path, failed)
		}
	}()
	if elsewhere, err = h.diagnosticsElsewhere(ctx, ref); err != nil {
		return nil, CheckTextResult{}, err
	}
	res = CheckTextResult{Path: path, Diagnostics: h.diagnosticsOf(ref), Elsewhere: []Diagnostic{}}
	for _, d := range elsewhere {
		if before[d] > 0 {
			before[d]--
			continue
		}
		res.Elsewhere = append(res.Elsewhere, d)
	}
	all := append(append([]Diagnostic{}, res.Diagnostics...), res.Elsewhere...)
	res.Errors, res.Warnings = countSeverities(all)
	return text(renderDiagnostics(all, path+" with the proposed text")), res, nil
}

// holdText makes text the buffer of ref and returns what undoes it: an open
// buffer gets its text back, a document that was not open is closed again.
func (h *Host) holdText(ctx context.Context, ref docRef, proposed string) (func(context.Context) error, error) {
	if slices(h.Workspace.OpenNames(), ref.name) {
		buffer := string(h.Workspace.Document(ref.name).Content)
		if err := h.replace(ctx, ref.name, proposed); err != nil {
			return nil, err
		}
		return func(ctx context.Context) error { return h.replace(ctx, ref.name, buffer) }, nil
	}
	err := h.Server.DidOpen(indexing(ctx), &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: ref.uri(), LanguageID: "sysml", Version: 1, Text: proposed,
	}})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		err := h.Server.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: ref.uri()}})
		h.Refresh(ctx)
		return err
	}, nil
}

// diagnosticsElsewhere lists the diagnostics of every workspace document but
// ref, giving up between documents once the caller has gone away.
func (h *Host) diagnosticsElsewhere(ctx context.Context, ref docRef) ([]Diagnostic, error) {
	names := h.Workspace.DocumentNames()
	sort.Strings(names)
	var out []Diagnostic
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if name != ref.name && !h.Workspace.IsLibraryDocument(name) {
			out = append(out, h.diagnosticsOf(docRef{name: name})...)
		}
	}
	return out, nil
}
