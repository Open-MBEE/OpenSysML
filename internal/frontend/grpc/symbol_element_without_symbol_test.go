package grpc

import (
	"context"
	"fmt"
	"slices"
	"sync"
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
// GetElementProperties reports, with its metaclass and the properties named, and no owner: the element owns it directly.
func TestSymbolOfALibraryRelationshipWithoutASymbol(t *testing.T) {
	t.Parallel()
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
			want := &pb.SymbolInfo{Id: ref.Id, Kind: "relationship", Metaclass: ref.Metaclass}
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	r := parseForElementProperties(t, "package Q { part p; }\n")
	const feature, multiplicity, bound = "Base::things", "eaa33a0d-7766-5e2b-b40d-a19a7ea7f941", "eceffb3b-1fd8-5d18-a21f-93c7803f7c08"
	want := &pb.SymbolInfo{Id: multiplicity, Metaclass: "MultiplicityRange", OwnerId: feature}
	if got := readSymbol(t, r, multiplicity, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Error != "" || !proto.Equal(got.Symbol, want) {
		t.Errorf("GetSymbol(%s) = %+v; want %+v", multiplicity, got, want)
	}
	// The multiplicity owns its bound's membership directly, so the membership has no owner; the bound it owns does.
	want = &pb.SymbolInfo{Id: bound, Kind: "relationship", Metaclass: "OwningMembership"}
	if got := readSymbol(t, r, bound, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Error != "" || !proto.Equal(got.Symbol, want) {
		t.Errorf("GetSymbol(%s) = %+v; want %+v", bound, got, want)
	}
	owned := readSymbol(t, r, bound, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, "ownedRelatedElement")
	if owned.Symbol == nil || len(owned.Symbol.Properties) != 1 || len(owned.Symbol.Properties[0].Values) != 1 {
		t.Fatalf("GetSymbol(%s, ownedRelatedElement) = %+v; want the bound", bound, owned)
	}
	literal := owned.Symbol.Properties[0].Values[0].GetElement().GetId()
	if got := readSymbol(t, r, literal, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Symbol == nil || got.Symbol.OwnerId != multiplicity {
		t.Errorf("GetSymbol(%s) = %+v; want owner_id %s", literal, got, multiplicity)
	}
}

// The owner of a library element without a symbol is named by an id that reads that owner: where the model declares
// the owner's qualified name itself, or the root it lies below, the name reads the model's, so the owner's
// element id is reported.
func TestSymbolOfALibraryElementWithoutASymbolNamesAnOwnerTheModelShadows(t *testing.T) {
	t.Parallel()
	// The documentation of Actions::Action, which the library's Action owns through an OwningMembership.
	const documentation, owner = "37ac61c6-b60a-5680-be18-a846dd2acc3e", "6e44fcc3-4ac4-5e93-a695-61791fa23309"
	for _, tc := range []struct{ source, ownerID string }{
		{"package Q { part p; }\n", "Actions::Action"},
		{"package Actions { action def Action; }\n", owner},
		{"package Actions { action def Other; }\n", owner},
	} {
		srv := mustNewService(t, 10)
		r := &elementPropertiesReader{t: t, srv: srv, hash: mustParse(t, srv, tc.source)}
		for _, lookup := range idLookups {
			got := readSymbol(t, r, documentation, lookup)
			if got.Symbol == nil || got.Symbol.OwnerId != tc.ownerID {
				t.Errorf("%q: GetSymbol(%s, %v) = %+v; want owner_id %s", tc.source, documentation, lookup, got, tc.ownerID)
				continue
			}
			for _, following := range idLookups {
				read := readSymbol(t, r, got.Symbol.OwnerId, following)
				if read.Symbol == nil || read.Symbol.Metadata["abstract"] != "true" || read.Symbol.Metadata["specializes"] != "Performance" {
					t.Errorf("%q: GetSymbol(%s, %v) = %+v; want the library's Action", tc.source, got.Symbol.OwnerId, following, read)
				}
			}
		}
	}
}

// A private member of a library element is no name resolution reaches: the read of its name is not answered
// instead from the element the library holds, which is read by its id alone.
func TestSymbolOfAPrivateLibraryNameIsNotAnsweredByItsElement(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, "package Q { part p; }\n")
	for _, name := range []string{
		"SampledFunctions::interpolateLinear::domainValues",
		"SampledFunctions::interpolateLinear::Linear",
		"SpatialItems::SpatialItem::cunionNum",
	} {
		for _, properties := range [][]string{nil, {"owner"}} {
			got, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: name, ResolveName: true, Properties: properties})
			if err != nil || got.Symbol != nil || got.Error != "symbol not found: "+name {
				t.Errorf("GetSymbol(%s, resolve_name, %v) = %+v, %v; want symbol not found", name, properties, got, err)
			}
		}
		// Read as the id the service reports it under, the name is its declared symbol.
		if got := readSymbol(t, r, name, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID); got.Symbol == nil || got.Symbol.Id != name || got.Symbol.Kind == "" {
			t.Errorf("GetSymbol(%s, element id) = %+v; want its symbol", name, got)
		}
	}
}

// An element held by its id alone, with no symbol id that reads it, answers under the id asked and names the owner it states by the id the
// reader holds it under, in a model read without one of its documents as in one read whole.
func TestSymbolOfAMintedIDInAModelReadWithoutADocument(t *testing.T) {
	t.Parallel()
	const loop = "package Ok { action def A { action w while true { action x; } } }"
	inline := func(name, content string) *pb.SourceDocument {
		return &pb.SourceDocument{Source: &pb.SourceDocument_Content{Content: content}, Name: name}
	}
	for _, tc := range []struct {
		name      string
		documents []*pb.SourceDocument
		excluded  int
	}{
		{"whole", []*pb.SourceDocument{inline("ok.sysml", loop)}, 0},
		{"a document with a syntax error", []*pb.SourceDocument{inline("ok.sysml", loop), inline("bad.sysml", "package Bad { part def ; ; }}")}, 1},
		{"a document declaring the same package", []*pb.SourceDocument{inline("ok.sysml", loop), inline("ok2.sysml", "package Ok { part q; }")}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: tc.documents})
			if err != nil {
				t.Fatalf("ParseSources: %v", err)
			}
			r := &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
			for id, owner := range map[string]string{
				"Ok__A__w___400__x":    "",
				"Ok__A__w___400__x_om": "",
				"Ok__A__w_loopBody":    "Ok::A::w",
			} {
				for _, lookup := range idLookups {
					for _, properties := range [][]string{nil, {"owner"}} {
						got := readSymbol(t, r, id, lookup, properties...)
						if got.Symbol == nil || got.Symbol.Id != id || got.Symbol.OwnerId != owner || len(got.ExcludedDocuments) != tc.excluded {
							t.Errorf("GetSymbol(%s, %v, %v) = %+v; want id %s, owner_id %s and %d excluded", id, lookup, properties, got, id, owner, tc.excluded)
							continue
						}
						if owner == "" {
							// A member of the loop's body states no owner of its own, and the body owns its membership directly.
							continue
						}
						if read := readSymbol(t, r, got.Symbol.OwnerId, lookup); read.Symbol == nil || read.Symbol.Id != owner {
							t.Errorf("GetSymbol(%s, %v) = %+v; want the owner of %s", owner, lookup, read, id)
						}
					}
				}
			}
		})
	}
}

// An element that has a symbol answers under its symbol id when it is read by its element id, in a model
// read without one of its documents as in one read whole: the id its owner lists it under, which reads it again.
func TestSymbolOfANamedElementReadByItsElementIDAnswersUnderItsSymbolID(t *testing.T) {
	t.Parallel()
	const model = "package Ok { action def A { action w while true { action x; } } }\npackage D { part p; part def P { part a; } }\n"
	inline := func(name, content string) *pb.SourceDocument {
		return &pb.SourceDocument{Source: &pb.SourceDocument_Content{Content: content}, Name: name}
	}
	for _, tc := range []struct {
		name      string
		documents []*pb.SourceDocument
	}{
		{"whole", []*pb.SourceDocument{inline("ok.sysml", model)}},
		{"a document with a syntax error", []*pb.SourceDocument{inline("ok.sysml", model), inline("bad.sysml", "package Bad { part def ; ; }}")}},
		{"a document declaring the same package", []*pb.SourceDocument{inline("ok.sysml", model), inline("ok2.sysml", "package Ok { part q; }")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: tc.documents})
			if err != nil {
				t.Fatalf("ParseSources: %v", err)
			}
			r := &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
			for _, want := range []struct{ elementID, id, owner string }{
				{"Ok__A", "Ok::A", "Ok"},
				{"Ok__A__w", "Ok::A::w", "Ok::A"},
				{"D__p", "D::p", "D"},
				{"D__P", "D::P", "D"},
				{"D__P__a", "D::P::a", "D::P"},
			} {
				for _, lookup := range idLookups {
					for _, properties := range [][]string{nil, {"owner"}} {
						got := readSymbol(t, r, want.elementID, lookup, properties...)
						if got.Symbol == nil || got.Symbol.Id != want.id || got.Symbol.OwnerId != want.owner {
							t.Errorf("GetSymbol(%s, %v, %v) = %+v; want id %s, owner_id %s", want.elementID, lookup, properties, got, want.id, want.owner)
						}
					}
				}
				if read := readSymbol(t, r, want.id, pb.LookupKind_LOOKUP_KIND_UNSPECIFIED); read.Symbol == nil || read.Symbol.Id != want.id {
					t.Errorf("GetSymbol(%s) = %+v; want the element %s reads", want.id, read, want.elementID)
				}
				if owner := readSymbol(t, r, want.owner, pb.LookupKind_LOOKUP_KIND_UNSPECIFIED); owner.Symbol == nil || !slices.Contains(owner.Symbol.ChildIds, want.id) {
					t.Errorf("GetSymbol(%s) = %+v; want %s among its child_ids", want.owner, owner, want.id)
				}
			}
		})
	}
}

// A multiplicity is held by its minted id alone, which is the id it answers under.
func TestSymbolOfAMintedMultiplicityAnswersUnderItsID(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, "package U { part def P { part a[2]; } }\n")
	const id = "U__P__a_pmultiplicity"
	for _, lookup := range idLookups {
		for _, properties := range [][]string{nil, {"owner"}} {
			if got := readSymbol(t, r, id, lookup, properties...); got.Symbol == nil || got.Symbol.Id != id || got.Symbol.OwnerId != "U::P::a" {
				t.Errorf("GetSymbol(%s, %v, %v) = %+v; want id %s owned by U::P::a", id, lookup, properties, got, id)
			}
		}
	}
}

// Reading the owner of an element held by its id alone takes the lock of the model it reads: plain reads of the
// root memberships of a model read without one document run beside the symbol reads that record each root namespace.
func TestSymbolOwnerOfAnElementHeldByIDIsReadUnderLock(t *testing.T) {
	t.Parallel()
	const packages, iterations = 40, 2
	doc := func(name, content string) *pb.SourceDocument {
		return &pb.SourceDocument{Source: &pb.SourceDocument_Content{Content: content}, Name: name}
	}
	documents := []*pb.SourceDocument{doc("bad.sysml", "package Bad { part def ; ; }}")}
	for p := range packages {
		documents = append(documents, doc(fmt.Sprintf("p%d.sysml", p), fmt.Sprintf("package P%d { part p; }\n", p)))
	}
	for range iterations {
		srv := mustNewService(t, 10)
		parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		read := func(id, owner string) {
			wg.Go(func() {
				<-start
				got, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: id})
				if err != nil {
					t.Errorf("GetSymbol(%s): %v", id, err)
					return
				}
				if got.Symbol == nil || got.Symbol.Id != id || got.Symbol.OwnerId != owner {
					t.Errorf("GetSymbol(%s) = %+v; want id %s, owner_id %q", id, got, id, owner)
				}
			})
		}
		for p := range packages {
			name := fmt.Sprintf("P%d", p)
			read(name+"_om", "")
			read(name, "")
			read(name+"::p", name)
			wg.Go(func() {
				<-start
				id := name + "__p_om"
				req := &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: id, Properties: []string{"owner"}}
				if got, err := srv.GetElementProperties(context.Background(), req); err != nil || got.Error != "" {
					t.Errorf("GetElementProperties(%s) = %+v, %v", id, got, err)
				}
			})
		}
		close(start)
		wg.Wait()
	}
}
