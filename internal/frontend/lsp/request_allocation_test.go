package lsp

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// allocatedPerRun is the bytes one call of f allocates, averaged over runs.
func allocatedPerRun(runs int, f func()) uint64 {
	f()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range runs {
		f()
	}
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) / uint64(runs)
}

func insertions(n int) []protocol.TextDocumentContentChangeEvent {
	rng := protocol.Range{Start: protocol.Position{Character: 2}, End: protocol.Position{Character: 2}}
	out := make([]protocol.TextDocumentContentChangeEvent, n)
	for i := range out {
		out[i] = &protocol.TextDocumentContentChangePartial{Range: rng, Text: "x"}
	}
	return out
}

// One didChange notification costs one copy of the document, not one per
// change it carries, as a hundred edits of a 200 kB document used to.
func TestContentChangesCopyTheDocumentOnce(t *testing.T) {
	content := []byte("/*" + strings.Repeat("a", 200_000) + "*/")
	original := bytes.Clone(content)
	one := allocatedPerRun(20, func() { applyContentChanges(content, insertions(1)) })
	hundred := allocatedPerRun(20, func() { applyContentChanges(content, insertions(100)) })
	if hundred > 2*one {
		t.Errorf("100 changes allocate %d bytes, 1 change %d: want under twice as much", hundred, one)
	}
	got := applyContentChanges(content, insertions(100))
	want := "/*" + strings.Repeat("x", 100) + strings.Repeat("a", 200_000) + "*/"
	if string(got) != want {
		t.Errorf("100 insertions produced %d bytes that differ from the expected text", len(got))
	}
	if !bytes.Equal(content, original) {
		t.Error("applyContentChanges wrote into the caller's document")
	}
}

// The in-place splice agrees with applying each change to a fresh copy, over
// growing, shrinking and line-changing edits, and a whole-document replace.
func TestContentChangesMatchOneCopyPerChange(t *testing.T) {
	partial := func(sl, sc, el, ec uint32, text string) protocol.TextDocumentContentChangeEvent {
		return &protocol.TextDocumentContentChangePartial{
			Range: protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}},
			Text:  text,
		}
	}
	changes := []protocol.TextDocumentContentChangeEvent{
		partial(0, 8, 0, 9, "Q {\n\tpart def Extra;\n"),
		partial(2, 0, 3, 0, ""),
		partial(0, 0, 0, 7, "library package"),
		partial(1, 1, 1, 1, "part é : Extra;\n\t"),
		&protocol.TextDocumentContentChangeWholeDocument{Text: "package R {\n\tpart a;\n}\n"},
		partial(1, 6, 1, 7, "renamed"),
		partial(2, 1, 2, 1, "\n"),
	}
	content := []byte("package P {\n\tpart def A;\n\tpart def B;\n}\n")
	for n := range len(changes) + 1 {
		want := bytes.Clone(content)
		for _, ch := range changes[:n] {
			want = applyContentChanges(bytes.Clone(want), []protocol.TextDocumentContentChangeEvent{ch})
		}
		if got := applyContentChanges(content, changes[:n]); string(got) != string(want) {
			t.Errorf("first %d changes: got %q, want %q", n, got, want)
		}
	}
}

func partsModel(n int) string {
	var sb strings.Builder
	sb.WriteString("package P { private import ScalarValues::*; part def Target;\n")
	for i := range n {
		fmt.Fprintf(&sb, "part p%d : Target;\n", i)
	}
	sb.WriteString("}\n")
	return sb.String()
}

// A hover on an unchanged document does not gather the document's references
// again: its cost used to grow with the document (4.7x from 500 to 2000 parts).
func TestHoverDoesNotRegatherReferences(t *testing.T) {
	perHover := func(parts int) (uint64, *protocol.Hover) {
		text := partsModel(parts)
		ws := model.NewWorkspace()
		name := "/tmp/hover-parts.sysml"
		ws.Open(name, []byte(text), 1)
		_ = ws.Diagnostics(name)
		s := NewServer(ws)
		params := &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     protocol.Position{Line: uint32(parts), Character: uint32(len(fmt.Sprintf("part p%d : T", parts-1)))},
		}}
		var hover *protocol.Hover
		cost := allocatedPerRun(20, func() {
			h, err := s.Hover(context.Background(), params)
			if err != nil {
				t.Fatal(err)
			}
			hover = h
		})
		return cost, hover
	}
	small, smallHover := perHover(500)
	large, largeHover := perHover(2000)
	if smallHover == nil || largeHover == nil {
		t.Fatal("no hover on the typing reference")
	}
	if !reflect.DeepEqual(smallHover.Contents, largeHover.Contents) {
		t.Errorf("hover on Target differs with document size:\n%v\n%v", smallHover.Contents, largeHover.Contents)
	}
	if large > 2*small {
		t.Errorf("hover allocates %d bytes at 2000 parts, %d at 500: want under twice as much", large, small)
	}
}

// ReferenceAt answers what a scan of a fresh resolve.References answers, at
// every offset of a document with chains, typings and imports.
func TestReferenceAtMatchesAScanOfTheReferences(t *testing.T) {
	text := `package P {
	private import ScalarValues::*;
	part def Engine { attribute mass : Real; part cyl : Cylinder[4]; }
	part def Cylinder { attribute bore : Real; }
	part car { part engine : Engine; attribute total = engine.cyl.bore + engine.mass; }
	part sport :> car { part redefines engine { attribute :>> mass = 2.0; } }
}
`
	ws := model.NewWorkspace()
	name := "/tmp/reference-at.sysml"
	ws.Open(name, []byte(text), 1)
	doc := ws.Document(name)
	fresh := resolve.References(doc.AST, doc.Scope)
	if len(fresh) < 8 {
		t.Fatalf("model yields %d references, want a document full", len(fresh))
	}
	if !reflect.DeepEqual(doc.References(), fresh) {
		t.Fatal("References differs from a fresh resolve.References")
	}
	hits := 0
	for offset := range len(text) + 1 {
		var want *resolve.Reference
		for i := range fresh {
			if sp := fresh[i].QN.Span(); offset >= sp.Offset && offset < sp.End() {
				want = &fresh[i]
				break
			}
		}
		got := doc.ReferenceAt(offset)
		if (got == nil) != (want == nil) || (got != nil && !reflect.DeepEqual(*got, *want)) {
			t.Fatalf("offset %d: ReferenceAt = %v, scan = %v", offset, got, want)
		}
		if got != nil {
			hits++
		}
	}
	if hits == 0 {
		t.Fatal("no offset lies in a reference")
	}
	ws.Update(name, []byte(strings.Replace(text, "engine : Engine", "engine : Cylinder", 1)), 2)
	if next := ws.Document(name); reflect.DeepEqual(next.References(), fresh) {
		t.Error("an edited document answered with the references of the text before it")
	}
}

// A rescan over unchanged files reads each once and compares in place; it used
// to clone the held bytes as well, twice the workspace's text per pass.
func TestRescanOfUnchangedFilesDoesNotCloneThem(t *testing.T) {
	const files, perFile = 4, 64 << 10
	dir := t.TempDir()
	body := []byte("/*" + strings.Repeat("a", perFile-4) + "*/")
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("m%d.sysml", i)), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws := model.NewWorkspace()
	s := NewServer(ws)
	ctx := context.Background()
	folders := []protocol.WorkspaceFolder{{URI: uri.File(dir), Name: "rescan"}}
	if _, err := s.Initialize(ctx, &protocol.InitializeParams{
		WorkspaceFoldersInitializeParams: protocol.WorkspaceFoldersInitializeParams{WorkspaceFolders: protocol.NewNullable(folders)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Initialized(ctx, &protocol.InitializedParams{}); err != nil {
		t.Fatal(err)
	}
	perPass := allocatedPerRun(10, func() { s.Rescan(ctx) })
	if limit := uint64(files * perFile * 3 / 2); perPass > limit {
		t.Errorf("a rescan of %d unchanged bytes allocates %d, want at most %d (one read)", files*perFile, perPass, limit)
	}
	path := filepath.Join(dir, "m0.sysml")
	if !ws.OnDiskEquals(path, body) || ws.OnDiskEquals(path, body[1:]) || ws.OnDiskEquals(filepath.Join(dir, "absent.sysml"), nil) {
		t.Error("OnDiskEquals does not compare against the recorded bytes")
	}
	edited := []byte("package Edited {}\n")
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Rescan(ctx)
	if held, _ := ws.OnDisk(path); !bytes.Equal(held, edited) {
		t.Errorf("a rescan after an edit holds %d bytes, want the edited file", len(held))
	}
}

// A cell or document the changes cleared or shrank keeps no more than its text
// needs: the buffer of the longer text is not held until the next change.
func TestContentChangesReleaseTheBufferOfAShrunkText(t *testing.T) {
	long := bytes.Repeat([]byte("part p;\n"), 25000)
	whole := protocol.Range{End: protocol.Position{Line: 25000}}
	for _, tc := range []struct {
		name string
		text string
	}{{"cleared", ""}, {"shrunk", "part q;\n"}} {
		got := applyContentChanges(long, []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangePartial{Range: whole, Text: tc.text},
		})
		if string(got) != tc.text {
			t.Fatalf("%s: text = %q, want %q", tc.name, got, tc.text)
		}
		if got == nil {
			t.Errorf("%s: a nil text reads as a closed cell", tc.name)
		}
		if cap(got) > len(tc.text)+len(tc.text)/2 {
			t.Errorf("%s: %d bytes of text hold a buffer of %d", tc.name, len(got), cap(got))
		}
	}
}
