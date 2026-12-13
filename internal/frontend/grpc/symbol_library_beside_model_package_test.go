package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A derived read on a Symbol is refused where the Symbol is, for a library's name below a model package of
// its package's name, and answers the library element read by id as GetElementProperties does.
func TestSymbolDerivedReadOfALibraryNameBesideAModelPackageOfItsPackagesName(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, "package Other { part def Real { attribute mine = 1; } }\npackage ScalarValues { public import Other::Real; }\n")
	const name = "ScalarValues::Integer"
	read := func(lookup pb.LookupKind) *pb.SymbolResponse {
		t.Helper()
		symbol, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{
			ModelHash: r.hash, SymbolId: name, Lookup: lookup, Properties: []string{"qualifiedName"},
		})
		if err != nil {
			t.Fatalf("GetSymbol(%s, %v): %v", name, lookup, err)
		}
		return symbol
	}
	for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
		if named := read(lookup); named.Symbol != nil || named.Error != "symbol not found: "+name {
			t.Errorf("GetSymbol(%s, %v) = %+v; want symbol not found, as the name resolves", name, lookup, named)
		}
	}
	byID := read(pb.LookupKind_LOOKUP_KIND_ELEMENT_ID)
	if byID.Symbol == nil {
		t.Fatalf("GetSymbol(%s, element id) = %+v; want the library's data type", name, byID)
	}
	properties := byID.Symbol.Properties
	if len(properties) != 1 || properties[0].Unsupported != "" || len(properties[0].Values) != 1 ||
		properties[0].Values[0].GetStringValue() != name {
		t.Errorf("GetSymbol(%s, element id).properties = %+v; want qualifiedName %s", name, properties, name)
	}
}

// A library feature a model's action inherits is found by the action's name for it, and a derived read on that
// Symbol answers the library's element.
func TestSymbolDerivedReadOfALibraryMemberReachedFromAModelAction(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, "package P { part def Sig; action def A { action ac accept sg : Sig; } }\n")
	const name, inherited = "P::A::ac::payload", "Transfers::AcceptPerformance::payload"
	symbol, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{
		ModelHash: r.hash, SymbolId: name, Properties: []string{"qualifiedName"},
	})
	if err != nil {
		t.Fatalf("GetSymbol(%s): %v", name, err)
	}
	if symbol.Symbol == nil || symbol.Symbol.Id != inherited {
		t.Fatalf("GetSymbol(%s) = %+v; want the library's %s", name, symbol, inherited)
	}
	properties := symbol.Symbol.Properties
	if len(properties) != 1 || properties[0].Unsupported != "" || len(properties[0].Values) != 1 ||
		properties[0].Values[0].GetStringValue() != inherited {
		t.Errorf("GetSymbol(%s).properties = %+v; want qualifiedName %s", name, properties, inherited)
	}
}
