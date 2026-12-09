package grpc

import (
	"context"
	"encoding/json"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Each document of a model parsed from several counts the positions of its unnamed
// roots from zero, so Convert names them under their documents and answers one
// element per root; GetElementProperties reads each by the id Convert wrote, and a
// root the symbol table holds (a comment) by its positional name, as GetSymbol
// does (#2990). The element form GetElementProperties reads is the qualified one.
func TestConvertModelOfSeveralDocumentsWithUnnamedRoots(t *testing.T) {
	for _, tc := range []struct {
		name, metaclass, a, b string
		// symbol marks a root the symbol table holds, which a positional name looks up.
		symbol bool
	}{
		{"comments", "Comment", "/* A */\npackage A {}\n", "/* B */\npackage B {}\n", true},
		{"imports", "NamespaceImport", "private import L::*;\npackage A {}\n", "private import L::*;\npackage B {}\n", false},
	} {
		for _, idForm := range []string{"qualified", "uuid"} {
			for _, format := range []string{"api-json", "ttl"} {
				t.Run(tc.name+"/"+idForm+"/"+format, func(t *testing.T) {
					srv := mustNewService(t, 10)
					defer srv.Close()
					ctx := context.Background()
					parsed, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{
						Documents: inlineDocuments("a.sysml", tc.a, "b.sysml", tc.b, "l.sysml", "package L {}\n"),
					})
					if err != nil {
						t.Fatalf("ParseSources: %v", err)
					}
					resp, err := srv.Convert(ctx, &pb.ConvertRequest{
						Source:   &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash},
						ToFormat: format,
						IdForm:   idForm,
					})
					if err != nil || resp.Error != "" {
						t.Fatalf("Convert: %v %s", err, resp.GetError())
					}
					if format != "api-json" {
						return
					}
					var elements []map[string]any
					if err := json.Unmarshal([]byte(resp.Content), &elements); err != nil {
						t.Fatal(err)
					}
					ids := map[string]string{}
					for _, e := range elements {
						if e["@type"] != tc.metaclass {
							continue
						}
						document, _ := e["sysx:sourceDocument"].(string)
						ids[document], _ = e["@id"].(string)
					}
					if len(ids) != 2 || ids["a.sysml"] == "" || ids["b.sysml"] == "" || ids["a.sysml"] == ids["b.sysml"] {
						t.Fatalf("the unnamed roots are written as %v, want one %s with its own @id in each of a.sysml and b.sysml", ids, tc.metaclass)
					}
					if idForm != "qualified" {
						return
					}
					for document, id := range ids {
						props, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: id})
						if err != nil || props.Error != "" {
							t.Fatalf("GetElementProperties(%s): %v %s", id, err, props.GetError())
						}
						if props.Element.GetId() != id || props.Element.GetMetaclass() != tc.metaclass {
							t.Errorf("GetElementProperties(%s) answers %v, want the %s of %s", id, props.Element, tc.metaclass, document)
						}
						if !tc.symbol {
							continue
						}
						positional := "@@" + document + "::@0"
						sym, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: positional})
						if err != nil || sym.Error != "" {
							t.Fatalf("GetSymbol(%s): %v %s", positional, err, sym.GetError())
						}
						if got := sym.Symbol.GetId(); got != positional {
							t.Errorf("GetSymbol(%s) answers the symbol %q", positional, got)
						}
						props, err = srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: positional})
						if err != nil || props.Error != "" {
							t.Fatalf("GetElementProperties(%s): %v %s", positional, err, props.GetError())
						}
						if props.Element.GetId() != id {
							t.Errorf("GetElementProperties(%s) answers %v, want the element %s", positional, props.Element, id)
						}
					}
				})
			}
		}
	}
}
