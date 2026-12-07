package lsp

import (
	"context"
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
