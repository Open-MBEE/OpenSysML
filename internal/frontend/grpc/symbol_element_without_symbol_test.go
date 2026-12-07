package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"google.golang.org/protobuf/proto"
)

var idLookups = []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID}

func readSymbol(t *testing.T, r *elementPropertiesReader, id string, lookup pb.LookupKind, properties ...string) *pb.SymbolResponse {
	t.Helper()
	resp, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: id, Lookup: lookup, Properties: properties})
	if err != nil {
		t.Fatalf("GetSymbol(%s, %v): %v", id, lookup, err)
	}
	return resp
}

// The relationships a library element owns have no symbol; GetSymbol answers each by the id
// GetElementProperties reports, with its metaclass, its owner and the properties named.
func TestSymbolOfALibraryRelationshipWithoutASymbol(t *testing.T) {
	r := parseForElementProperties(t, "package Q { part p; }\n")
	const owner = "Actions::Action"
	owned, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
		ModelHash: r.hash, ElementId: owner, Properties: []string{"ownedRelationship"},
	})
	if err != nil || owned.Error != "" || len(owned.Properties) != 1 || len(owned.Properties[0].Values) < 3 {
		t.Fatalf("GetElementProperties(%s, ownedRelationship) = %+v, %v; want its relationships", owner, owned, err)
	}
	names := []string{"owner", "ownedRelatedElement", "name"}
	for _, value := range owned.Properties[0].Values[:3] {
		ref := value.GetElement()
		for _, lookup := range idLookups {
			element, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
				ModelHash: r.hash, ElementId: ref.Id, Lookup: lookup, Properties: names,
			})
			if err != nil || element.Error != "" {
				t.Fatalf("GetElementProperties(%s, %v) = %+v, %v", ref.Id, lookup, element, err)
			}
			want := &pb.SymbolInfo{Id: ref.Id, Kind: "relationship", Metaclass: ref.Metaclass, OwnerId: owner}
			if got := readSymbol(t, r, ref.Id, lookup); got.Error != "" || !proto.Equal(got.Symbol, want) {
				t.Errorf("GetSymbol(%s, %v) = %+v; want %+v", ref.Id, lookup, got, want)
			}
			want.Properties = element.Properties
			if got := readSymbol(t, r, ref.Id, lookup, names...); got.Error != "" || !proto.Equal(got.Symbol, want) {
				t.Errorf("GetSymbol(%s, %v, %v) = %+v; want %+v", ref.Id, lookup, names, got, want)
			}
		}
		for _, properties := range [][]string{nil, names} {
			got := readSymbol(t, r, ref.Id, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, properties...)
			if got.Symbol != nil || got.Error != "symbol not found: "+ref.Id {
				t.Errorf("GetSymbol(%s, qualified name, %v) = %+v; want symbol not found, an id being no name", ref.Id, properties, got)
			}
		}
	}
}

// An id the element form mints for a model element names the same Symbol whether properties are named or not,
// and names nothing in a model that does not declare the element, the library's package of that name included.
func TestSymbolOfAMintedIDIsTheSameWithoutProperties(t *testing.T) {
	const id = "Actions__A__w_loopBody"
	srv := mustNewService(t, 10)
	r := &elementPropertiesReader{t: t, srv: srv, hash: mustParse(t, srv, "package Actions {\n\taction def A {\n\t\taction w while true { action x; }\n\t}\n}\n")}
	for _, lookup := range idLookups {
		named := readSymbol(t, r, id, lookup, "owner")
		if named.Symbol == nil || named.Symbol.Id != id || named.Symbol.OwnerId != "Actions::A::w" || len(named.Symbol.Properties) != 1 {
			t.Fatalf("GetSymbol(%s, %v, owner) = %+v; want the loop's body", id, lookup, named)
		}
		named.Symbol.Properties = nil
		if plain := readSymbol(t, r, id, lookup); plain.Error != "" || !proto.Equal(plain.Symbol, named.Symbol) {
			t.Errorf("GetSymbol(%s, %v) = %+v; want %+v, as with a property named", id, lookup, plain, named.Symbol)
		}
	}
	if got := readSymbol(t, r, id, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME); got.Symbol != nil || got.Error != "symbol not found: "+id {
		t.Errorf("GetSymbol(%s, qualified name) = %+v; want symbol not found", id, got)
	}
	// The model's Actions is the namespace its names are read under: the library's Action is read by id alone.
	if got := readSymbol(t, r, "Actions::Action", pb.LookupKind_LOOKUP_KIND_UNSPECIFIED); got.Symbol != nil {
		t.Errorf("GetSymbol(Actions::Action) = %+v; want symbol not found below the model's Actions", got)
	}

	other := parseForElementProperties(t, "package Q { part p; }\n")
	for _, lookup := range append(idLookups, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME) {
		for _, properties := range [][]string{nil, {"owner"}} {
			if got := readSymbol(t, other, id, lookup, properties...); got.Symbol != nil || got.Error != "symbol not found: "+id {
				t.Errorf("GetSymbol(%s, %v, %v) = %+v; want symbol not found in a model without it", id, lookup, properties, got)
			}
		}
	}
}

// A service without derived reads on Symbol answers an element that has no symbol as it did: not found.
func TestSymbolOfAnElementWithoutASymbolNeedsDerivedReads(t *testing.T) {
	srv := mustNewServiceWithout(t, CapabilitySymbolDerivedReads)
	r := &elementPropertiesReader{t: t, srv: srv, hash: mustParse(t, srv, "package Actions {\n\taction def A {\n\t\taction w while true { action x; }\n\t}\n}\n")}
	for _, id := range []string{"Actions__A__w_loopBody", "9a6312a9-0c61-53e8-8a2e-7e8cdc1fd29c"} {
		if got := readSymbol(t, r, id, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Symbol != nil || got.Error != "symbol not found: "+id {
			t.Errorf("GetSymbol(%s) = %+v; want symbol not found", id, got)
		}
	}
}

// An element of the library that is no relationship has no kind to report, and one whose owner has no
// qualified name names that owner by its id, which reads in turn.
func TestSymbolOfALibraryElementWithoutASymbolNamesItsOwner(t *testing.T) {
	r := parseForElementProperties(t, "package Q { part p; }\n")
	const feature, multiplicity, bound = "Base::things", "eaa33a0d-7766-5e2b-b40d-a19a7ea7f941", "eceffb3b-1fd8-5d18-a21f-93c7803f7c08"
	want := &pb.SymbolInfo{Id: multiplicity, Metaclass: "MultiplicityRange", OwnerId: feature}
	if got := readSymbol(t, r, multiplicity, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Error != "" || !proto.Equal(got.Symbol, want) {
		t.Errorf("GetSymbol(%s) = %+v; want %+v", multiplicity, got, want)
	}
	want = &pb.SymbolInfo{Id: bound, Kind: "relationship", Metaclass: "OwningMembership", OwnerId: multiplicity}
	if got := readSymbol(t, r, bound, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Error != "" || !proto.Equal(got.Symbol, want) {
		t.Errorf("GetSymbol(%s) = %+v; want %+v", bound, got, want)
	}
}
