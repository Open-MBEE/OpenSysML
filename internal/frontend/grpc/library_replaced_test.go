package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
)

// A parsed package of a bundled library package's name carries the notice in GetDiagnostics,
// saying how its text compares, and is the package a name of the model reads.
func TestGetDiagnosticsReportsALibraryPackageReplaced(t *testing.T) {
	bundled := bundledScalarValues(t)
	edited := strings.Replace(bundled, "datatype Real specializes", "datatype Furlong;\n\tdatatype Real specializes", 1)
	if edited == bundled {
		t.Fatal("the bundled text is not declared where expected")
	}
	for _, tc := range []struct{ name, text, compare, only string }{
		{"unchanged copy", bundled, "is identical to", ""},
		{"development copy", edited, "differs from", "ScalarValues::Furlong"},
	} {
		srv := mustNewService(t, 10)
		documents := inlineDocuments("copy.kerml", tc.text, "app.sysml", "package App { attribute r : ScalarValues::Real; }\n")
		documents[0].Language = "kerml"
		parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
		if err != nil {
			t.Fatalf("%s: ParseSources: %v", tc.name, err)
		}
		resp, err := srv.GetDiagnostics(context.Background(), &pb.DiagnosticsRequest{ModelHash: parsed.ModelHash})
		if err != nil {
			t.Fatalf("%s: GetDiagnostics: %v", tc.name, err)
		}
		var found []*pb.Diagnostic
		for _, d := range resp.Diagnostics {
			if d.GetCode() == checkws.CodeLibraryReplaced {
				found = append(found, d)
			}
		}
		if len(found) != 1 || found[0].GetSpan().GetFile() != "copy.kerml" || found[0].GetSeverity() != "info" {
			t.Fatalf("%s: library-replaced diagnostics = %v, want one notice on copy.kerml", tc.name, found)
		}
		if !strings.Contains(found[0].GetMessage(), "the text of this file "+tc.compare+" that file's") {
			t.Errorf("%s: message = %q, want the text %s the library file's", tc.name, found[0].GetMessage(), tc.compare)
		}
		model, ok := srv.cache.Get(parsed.ModelHash)
		if !ok {
			t.Fatalf("%s: the parsed model is not cached", tc.name)
		}
		for _, name := range []string{"ScalarValues", "ScalarValues::Real", tc.only} {
			if name == "" {
				continue
			}
			if syms := model.Index.LookupQualified(name); len(syms) != 1 || syms[0].DocName != "copy.kerml" {
				t.Errorf("%s: %s reads %v, want the one copy.kerml declares", tc.name, name, syms)
			}
		}
	}
}

// A version of a bundled library file is reported as a workspace reports it: the notice on the
// copy alone, the bundled file not declared twice, and none on a plain package of the name.
func TestGetDiagnosticsReportsAVersionOfALibraryFileAsAWorkspaceDoes(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "workspace", "libs", "stdlib", "OpenSysML Libraries", "QVTSView.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	bundled := string(content)
	end := strings.LastIndex(bundled, "}")
	edited := bundled[:end] + "    part def DevOnly;\n" + bundled[end:]
	for _, tc := range []struct {
		name      string
		documents []string
		compare   string
	}{
		{"one copy", []string{"copy.sysml", bundled}, "is identical to"},
		{"a development copy", []string{"copy.sysml", edited}, "differs from"},
		{"a copy beside a plain package", []string{
			"copy.sysml", bundled,
			"plain.sysml", "package QVTSView { part def Outcome; }\n",
			"m.sysml", "package M { private import QVTSView::*; }\n",
		}, "is identical to"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			defer srv.Close()
			// The second parse of the set is answered through its lineage or its records.
			for range 2 {
				parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments(tc.documents...)})
				if err != nil {
					t.Fatalf("ParseSources: %v", err)
				}
				resp, err := srv.GetDiagnostics(context.Background(), &pb.DiagnosticsRequest{ModelHash: parsed.ModelHash})
				if err != nil {
					t.Fatalf("GetDiagnostics: %v", err)
				}
				var found []*pb.Diagnostic
				for _, d := range resp.Diagnostics {
					switch d.GetCode() {
					case checkws.CodeLibraryReplaced:
						found = append(found, d)
					case checkws.CodeLibraryDeclaredTwice:
						t.Errorf("library-declared-twice on %s: %s", d.GetSpan().GetFile(), d.GetMessage())
					}
				}
				if len(found) != 1 || found[0].GetSpan().GetFile() != "copy.sysml" || found[0].GetSpan().GetStartLine() == 0 {
					t.Fatalf("library-replaced diagnostics = %v, want one notice, positioned on copy.sysml", found)
				}
				if !strings.Contains(found[0].GetMessage(), "the text of this file "+tc.compare+" that file's") {
					t.Errorf("message = %q, want the text %s the library file's", found[0].GetMessage(), tc.compare)
				}
			}
		})
	}
}

// Two versions of one bundled library file are still two declarations of its package.
func TestGetDiagnosticsReportsTwoVersionsOfALibraryFileAsDeclaredTwice(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "workspace", "libs", "stdlib", "OpenSysML Libraries", "QVTSView.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	srv := mustNewService(t, 10)
	defer srv.Close()
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("a.sysml", string(content), "b.sysml", string(content))})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	resp, err := srv.GetDiagnostics(context.Background(), &pb.DiagnosticsRequest{ModelHash: parsed.ModelHash})
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	twice := 0
	for _, d := range resp.Diagnostics {
		if d.GetCode() == checkws.CodeLibraryDeclaredTwice {
			twice++
			if file := d.GetSpan().GetFile(); file != "a.sysml" && file != "b.sysml" {
				t.Errorf("library-declared-twice on %s, want one of the loaded copies", file)
			}
		}
	}
	if twice != 1 {
		t.Errorf("%d library-declared-twice diagnostics, want one: %v", twice, resp.Diagnostics)
	}
}

// A version known by the id its root states, not by library keywords, is a declaration too.
func TestGetDiagnosticsReportsAVersionStatingTheLibraryIDAsDeclaredTwice(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "workspace", "libs", "stdlib", "Systems Library", "Parts.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	srv := mustNewService(t, 10)
	defer srv.Close()
	idx, _ := srv.libIndexes.get()
	el, ok := identity.LibraryCatalog(idx).ElementNamed("Parts")
	if !ok {
		t.Fatal("Parts not catalogued")
	}
	stated := strings.Replace(string(content), "standard library package Parts {",
		"package Parts {\n\t"+identity.ElementIdInline(el.ID), 1)
	if stated == string(content) {
		t.Fatal("Parts.sysml no longer opens with its package keywords")
	}
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("stated.sysml", stated, "marked.sysml", string(content))})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	resp, err := srv.GetDiagnostics(context.Background(), &pb.DiagnosticsRequest{ModelHash: parsed.ModelHash})
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	twice := 0
	for _, d := range resp.Diagnostics {
		if d.GetCode() == checkws.CodeLibraryDeclaredTwice {
			twice++
			if file := d.GetSpan().GetFile(); file != "stated.sysml" && file != "marked.sysml" {
				t.Errorf("library-declared-twice on %s, want one of the loaded copies", file)
			}
		}
	}
	if twice != 1 {
		t.Errorf("%d library-declared-twice diagnostics, want one: %v", twice, resp.Diagnostics)
	}
}
