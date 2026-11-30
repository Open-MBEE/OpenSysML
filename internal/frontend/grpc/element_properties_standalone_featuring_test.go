package grpc

import (
	"context"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// TestElementPropertiesFeaturingTypeReadsStandaloneFeaturing: Feature::featuringType derives
// from every TypeFeaturing of the feature (KerML 8.3.3.3.4 deriveFeatureFeaturingType), so a
// standalone `featuring` declaration answers as `featured by` does, and as Model.FeaturingTypes.
func TestElementPropertiesFeaturingTypeReadsStandaloneFeaturing(t *testing.T) {
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Language: "kerml",
		Source: &pb.ParseFileRequest_Content{Content: `package P {
		classifier T;
		classifier U;
		classifier A { feature m; }
		featuring early by T;
		feature early;
		feature plain;
		feature identified;
		feature inline featured by T;
		feature both featured by U;
		feature twice featured by T;
		feature none;
		featuring plain by T;
		featuring tf of identified by T;
		featuring both by T;
		featuring twice by T;
		featuring A::m by T;
		featuring of A::m by U;
	}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, d := range parsed.Diagnostics {
		if d.Severity == "error" {
			t.Fatalf("unexpected diagnostic: %s", d.Message)
		}
	}
	r := &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
	cached, ok := r.srv.cache.Get(r.hash)
	if !ok {
		t.Fatal("the parsed model is not cached")
	}
	reader := cached.elementReader()
	for _, tc := range []struct {
		feature string
		want    []string
	}{
		{"P::plain", []string{"P::T"}},
		{"P::identified", []string{"P::T"}},
		{"P::early", []string{"P::T"}},
		{"P::inline", []string{"P::T"}},
		{"P::both", []string{"P::U", "P::T"}},
		{"P::twice", []string{"P::T"}},
		{"P::A::m", []string{"P::T", "P::U", "P::A"}},
		{"P::none", nil},
	} {
		got := elementNames(r.property(tc.feature, "featuringType").Values)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s featuringType = %v, want %v", tc.feature, got, tc.want)
		}
		sym, ok := reader.lookup(tc.feature)
		if !ok {
			t.Fatalf("%s is not an element of the model", tc.feature)
		}
		reader.mu.Lock()
		stated := reader.semantics.FeaturingTypes(sym)
		reflective, _ := reader.semantics.ReflectiveElements(sym, "featuringType")
		reader.mu.Unlock()
		for _, featuring := range stated {
			if name := reader.semantics.QualifiedNameOf(featuring); !slices.Contains(got, name) {
				t.Errorf("%s featuringType = %v, without %s of Model.FeaturingTypes", tc.feature, got, name)
			}
		}
		var names []string
		for _, featuring := range reflective {
			names = append(names, reader.semantics.QualifiedNameOf(featuring))
		}
		// The two reads order the owning type differently; the types are the same.
		slices.Sort(names)
		if sorted := slices.Sorted(slices.Values(got)); !slices.Equal(names, sorted) {
			t.Errorf("%s reflective featuringType = %v, the property read answers %v", tc.feature, names, got)
		}
	}
	// The declaration stays a TypeFeaturing of its namespace, owned by neither end.
	owned := elementNames(r.property("P::plain", "ownedTypeFeaturing").Values)
	if len(owned) != 0 {
		t.Errorf("P::plain ownedTypeFeaturing = %v, want none", owned)
	}
}

// A standard-library element is read from its own library document's form, which no document
// of the model is part of: a `featuring` of the model naming a library feature is one of the
// feature's featuring types in the model (Model.FeaturingTypes) and none in that form.
func TestElementPropertiesLibraryFeatureIsReadWithoutTheModelsFeaturing(t *testing.T) {
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Language: "kerml",
		Source: &pb.ParseFileRequest_Content{Content: `package P {
		classifier T;
		featuring Base::things by T;
	}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	r := &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
	if got := elementNames(r.property("Base::things", "featuringType").Values); len(got) != 0 {
		t.Errorf("Base::things featuringType = %v, want the library document's none", got)
	}
	cached, ok := r.srv.cache.Get(r.hash)
	if !ok {
		t.Fatal("the parsed model is not cached")
	}
	reader := cached.elementReader()
	sym, ok := reader.lookup("Base::things")
	if !ok {
		t.Fatal("Base::things is not an element of the model")
	}
	reader.mu.Lock()
	defer reader.mu.Unlock()
	var names []string
	for _, featuring := range reader.semantics.FeaturingTypes(sym) {
		names = append(names, reader.semantics.QualifiedNameOf(featuring))
	}
	if !slices.Equal(names, []string{"P::T"}) {
		t.Errorf("Model.FeaturingTypes(Base::things) = %v, want [P::T]", names)
	}
}
