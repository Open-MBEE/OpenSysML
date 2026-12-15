package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// An open document declaring a package of a library package's name carries the notice as
// information on the package name, linked to the catalogue.
func TestPublishDiagnosticsReportsALibraryPackageReplaced(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	fc := &fakeClient{}
	s.client = fc
	ctx := context.Background()
	const path = "/ws/ScalarValues.sysml"
	ws.Open(path, []byte("package ScalarValues { attribute def Integer; }"), 1)
	s.publishDiagnostics(ctx, path)

	var found []protocol.Diagnostic
	for _, p := range fc.all() {
		for _, d := range p.Diagnostics {
			if p.URI == uri.File(path) && diagnosticCode(d) == checkws.CodeLibraryReplaced {
				found = append(found, d)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d library-replaced diagnostics on %s, want 1: %v", len(found), path, found)
	}
	d := found[0]
	if d.Severity != protocol.DiagnosticSeverityInformation || optString(d.Source) != checkws.Source {
		t.Errorf("severity %v source %q, want information from %s", d.Severity, optString(d.Source), checkws.Source)
	}
	if !strings.Contains(diagnosticMessage(t, d), "the text of this file differs from that file's") {
		t.Errorf("message = %q, want it to say the text differs", diagnosticMessage(t, d))
	}
	if d.Range.Start.Character != uint32(len("package ")) || d.Range.End.Character != uint32(len("package ScalarValues")) {
		t.Errorf("range = %v, want the package name", d.Range)
	}
	if cd := d.CodeDescription; cd.Href == "" || !strings.HasSuffix(string(cd.Href), "#"+checkws.CodeLibraryReplaced) {
		t.Errorf("codeDescription = %v, want the catalogue section of the code", cd)
	}
}

// A file the folder scan indexed carries the notice before it is open; once it is open its
// diagnostics are its own publication's, which a later sweep of the findings leaves in place.
func TestPublishFindingsKeepsTheDiagnosticsOfADocumentOpenedSince(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "scalars.sysml")
	text := []byte("package ScalarValues { attribute def Integer; }\n")
	if err := os.WriteFile(path, text, 0o644); err != nil {
		t.Fatal(err)
	}
	ws := model.NewWorkspace()
	s := NewServer(ws)
	fc := &fakeClient{}
	s.client = fc
	ctx := context.Background()
	s.loadFilesFromDisk(context.Background(), []string{path})
	s.refreshOpenDiagnostics(ctx, "")
	if last := fc.all()[len(fc.all())-1]; last.URI != uri.File(path) || len(last.Diagnostics) != 1 || diagnosticCode(last.Diagnostics[0]) != checkws.CodeLibraryReplaced {
		t.Fatalf("published before the file is open = %+v, want the notice on %s", last, path)
	}

	ws.Open(path, text, 1)
	s.publishDiagnostics(ctx, path)
	s.refreshOpenDiagnostics(ctx, "")
	var last *protocol.PublishDiagnosticsParams
	for _, p := range fc.all() {
		if p.URI == uri.File(path) {
			last = p
		}
	}
	codes := map[string]bool{}
	for _, d := range last.Diagnostics {
		codes[diagnosticCode(d)] = true
	}
	if !codes[checkws.CodeLibraryReplaced] || !codes["library-root-name"] {
		t.Errorf("last published for the open file = %v, want library-root-name and the notice", last.Diagnostics)
	}
}

// Completion after a loaded root of a library name offers what the loaded package holds, not
// what the library's package of the name imports: as a plain package of another name does.
func TestCompletionAfterALoadedRootOfALibraryNameOffersItsOwnMembers(t *testing.T) {
	t.Parallel()
	for _, names := range [][2]string{{"ISQ", "SI"}, {"PA", "PB"}} {
		base, root := names[0], names[1]
		src := "package " + base + " { attribute def MassValue :> ScalarValues::Real; attribute mass : MassValue; }\n" +
			"package " + root + " { attribute kg : " + base + "::MassValue; attribute g = " + root + "::kg; }\n" +
			"package Use { attribute d = " + root + "::kg; }\n"
		for _, marker := range []string{"d = " + root + "::", "g = " + root + "::"} {
			var labels []string
			for label := range completionAt(t, src, marker) {
				labels = append(labels, label)
			}
			slices.Sort(labels)
			if want := []string{"g", "kg"}; !slices.Equal(labels, want) {
				t.Errorf("after %q completion offers %v, want %v", marker, labels, want)
			}
		}
	}
}
