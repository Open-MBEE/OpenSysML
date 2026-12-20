package grpc

import (
	"context"
	"encoding/json"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

func TestUserLibraryPositionalIDsUseTheWholeModel(t *testing.T) {
	const content = "part : Parts::Part;"
	srv := userLibraryService(t, "library.sysml", content)
	hash := mustParsedSources(t, srv, "project.sysml", content)
	cached, ok := srv.cache.Get(hash)
	if !ok {
		t.Fatal("parsed model not cached")
	}
	positions := cached.SymbolContext().Positional
	for _, doc := range []string{"library.sysml", "project.sysml"} {
		var usage *symbols.Symbol
		for _, sym := range cached.Index.DocumentRoot(doc).AllMembers() {
			if _, ok := sym.Decl.(*ast.Usage); ok {
				usage = sym
				break
			}
		}
		if usage == nil {
			t.Fatalf("%s has no unnamed part", doc)
		}
		id := positions.Of(usage)
		if want := naming.DocumentSegment(doc) + "::@0"; id != want {
			t.Errorf("%s positional id = %q, want %q", doc, id, want)
		}
		if got := positions.Symbol(id); got != usage {
			t.Errorf("%s positional id %q resolved to a different symbol: %v", doc, id, got)
		}
	}
}

func TestUserLibraryExplicitElementIDs(t *testing.T) {
	const explicitID = "explicit-user-library-base"
	const qualifiedName = "Shared::Base"
	const library = `package Shared {
		@IdentityMetadata::ProjectRef { projectId = "shared-elements"; branch = "main"; }
		part def Base { @IdentityMetadata::ElementId { id = "explicit-user-library-base"; } }
	}`
	ctx := context.Background()
	service := userLibraryService(t, "library.sysml", library)
	parsed, err := service.ParseSources(ctx, &pb.ParseSourcesRequest{
		Documents: inlineDocuments("project.sysml", "package Project { part def Derived :> Shared::Base; }"),
	})
	if err != nil {
		t.Fatal(err)
	}
	converted, err := service.Convert(ctx, &pb.ConvertRequest{
		Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: "api-json",
	})
	if err != nil || converted.GetError() != "" {
		t.Fatalf("Convert: %v %s", err, converted.GetError())
	}
	var elements []struct {
		ID        string `json:"@id"`
		ElementID string `json:"elementId"`
	}
	if err := json.Unmarshal([]byte(converted.Content), &elements); err != nil {
		t.Fatal(err)
	}
	var exportedID string
	for _, element := range elements {
		if element.ElementID == explicitID {
			exportedID = element.ID
			break
		}
	}
	if exportedID == "" {
		t.Fatalf("Convert did not write the explicit id %q", explicitID)
	}

	symbol, err := service.GetSymbol(ctx, &pb.GetSymbolRequest{
		ModelHash: parsed.ModelHash, SymbolId: exportedID, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
	})
	if err != nil || symbol.GetError() != "" || symbol.GetSymbol().GetName() != "Base" {
		t.Fatalf("GetSymbol(%q): %v %v", exportedID, symbol, err)
	}
	properties, err := service.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{
		ModelHash: parsed.ModelHash, ElementId: exportedID, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
		Properties: []string{"elementId"},
	})
	if err != nil || properties.GetError() != "" || properties.GetElement().GetId() != exportedID ||
		properties.GetElement().GetQualifiedName() != qualifiedName {
		t.Fatalf("GetElementProperties(%q): %v %v", exportedID, properties, err)
	}

	model, ok := service.cache.Get(parsed.ModelHash)
	if !ok {
		t.Fatal("model was not retained")
	}
	candidates := model.ResolveQualifiedName(qualifiedName)
	if len(candidates) != 1 {
		t.Fatalf("expected one declaration of %s, got %v", qualifiedName, candidates)
	}
	target := candidates[0]
	if id, err := model.elementIDReader().Read(target.DocName, target.Decl, qualifiedName); err != nil || id != exportedID {
		t.Fatalf("elementIDReader: %q, %v, want %q", id, err, exportedID)
	}
}
