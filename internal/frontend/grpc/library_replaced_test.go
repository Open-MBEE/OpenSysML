package grpc

import (
	"context"
	"strings"
	"testing"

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
