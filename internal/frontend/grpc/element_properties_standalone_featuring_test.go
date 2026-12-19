package grpc

import (
	"context"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Feature::featuringType derives from every TypeFeaturing of the feature (KerML 8.3.3.3.4), so a
// standalone `featuring` declaration answers as `featured by` does, and as Model.FeaturingTypes.
func TestElementPropertiesFeaturingTypeReadsStandaloneFeaturing(t *testing.T) {
	t.Parallel()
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
		// Both reads answer the declared types first and the owning type after, in one order.
		if !slices.Equal(names, got) {
			t.Errorf("%s reflective featuringType = %v, the property read answers %v", tc.feature, names, got)
		}
	}
	// The declaration stays a TypeFeaturing of its namespace, owned by neither end.
	owned := elementNames(r.property("P::plain", "ownedTypeFeaturing").Values)
	if len(owned) != 0 {
		t.Errorf("P::plain ownedTypeFeaturing = %v, want none", owned)
	}
}

// A library element is read from its library document's form, which holds no TypeFeaturing of the
// model: the model's `featuring` of a library feature completes its featuringType (KerML 8.3.3.3.4).
func TestElementPropertiesLibraryFeatureReadsTheModelsFeaturing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Language: "kerml",
		Source: &pb.ParseFileRequest_Content{Content: `package P {
		classifier T;
		classifier U;
		featuring Base::things by T;
		featuring tf of Base::things by U;
		featuring Base::things by T;
		featuring Links::links by Base::Anything;
		featuring Links::BinaryLink::source by U;
		featuring Occurrences::Occurrence::self by T;
	}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	r := &elementReaderProbe{t: t, srv: srv, hash: parsed.ModelHash}
	for name, want := range map[string][]string{
		"Base::things":     {"P::T", "P::U"},
		"Links::links":     {"Base::Anything"},
		"Base::dataValues": nil,
		"Objects::objects": nil,
		// The declared type comes ahead of the owning type, as the reflective read orders them.
		"Links::BinaryLink::source":     append([]string{"P::U"}, r.libraryFeaturingTypes("Links::BinaryLink::source")...),
		"Occurrences::Occurrence::self": append([]string{"P::T"}, r.libraryFeaturingTypes("Occurrences::Occurrence::self")...),
	} {
		if got := elementNames(r.property(name, "featuringType").Values); !slices.Equal(got, want) {
			t.Errorf("%s featuringType = %v, want %v", name, got, want)
		}
		if got := r.reflectiveFeaturingTypes(name); !slices.Equal(got, want) {
			t.Errorf("%s reflective featuringType = %v, the property read answers %v", name, got, want)
		}
		// The model declares what the read adds: an owned feature's owning type is the form's.
		if got := r.modelFeaturingTypes(name); !slices.Equal(got, want) && name != "Links::BinaryLink::source" && name != "Occurrences::Occurrence::self" {
			t.Errorf("Model.FeaturingTypes(%s) = %v, want %v", name, got, want)
		}
	}
	// Every property read at once answers the same value.
	all, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: "Base::things"})
	if err != nil || all.Error != "" {
		t.Fatalf("GetElementProperties(Base::things): %v %s", err, all.GetError())
	}
	found := 0
	for _, property := range all.Properties {
		if property.Name == "featuringType" {
			found++
			if got := elementNames(property.Values); !slices.Equal(got, []string{"P::T", "P::U"}) {
				t.Errorf("Base::things featuringType among every property = %v, want [P::T P::U]", got)
			}
		}
	}
	if found != 1 {
		t.Errorf("Base::things lists featuringType %d times among every property, want once", found)
	}
}

// elementReaderProbe reads one model's elements over the service and over its semantic model.
type elementReaderProbe struct {
	t    *testing.T
	srv  *Service
	hash string
}

func (p *elementReaderProbe) property(element, name string) *pb.ElementProperty {
	p.t.Helper()
	r := &elementPropertiesReader{t: p.t, srv: p.srv, hash: p.hash}
	return r.property(element, name)
}

// modelFeaturingTypes names Model.FeaturingTypes of an element.
func (p *elementReaderProbe) modelFeaturingTypes(element string) []string {
	p.t.Helper()
	cached, ok := p.srv.cache.Get(p.hash)
	if !ok {
		p.t.Fatal("the parsed model is not cached")
	}
	reader := cached.elementReader()
	sym, ok := reader.lookup(element)
	if !ok {
		p.t.Fatalf("%s is not an element of the model", element)
	}
	reader.mu.Lock()
	defer reader.mu.Unlock()
	var names []string
	for _, featuring := range reader.semantics.FeaturingTypes(sym) {
		names = append(names, reader.semantics.QualifiedNameOf(featuring))
	}
	return names
}

// reflectiveFeaturingTypes names the featuring types the reflective read answers for an element.
func (p *elementReaderProbe) reflectiveFeaturingTypes(element string) []string {
	p.t.Helper()
	cached, ok := p.srv.cache.Get(p.hash)
	if !ok {
		p.t.Fatal("the parsed model is not cached")
	}
	reader := cached.elementReader()
	sym, ok := reader.lookup(element)
	if !ok {
		p.t.Fatalf("%s is not an element of the model", element)
	}
	reader.mu.Lock()
	defer reader.mu.Unlock()
	var names []string
	featuring, _ := reader.semantics.ReflectiveElements(sym, "featuringType")
	for _, typ := range featuring {
		names = append(names, reader.semantics.QualifiedNameOf(typ))
	}
	return names
}

// libraryFeaturingTypes names the featuring types a library feature has in a model declaring none for it.
func (p *elementReaderProbe) libraryFeaturingTypes(element string) []string {
	p.t.Helper()
	parsed, err := p.srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Language: "kerml",
		Source:   &pb.ParseFileRequest_Content{Content: `package Q { classifier T; }`},
	})
	if err != nil {
		p.t.Fatalf("ParseFile: %v", err)
	}
	r := &elementPropertiesReader{t: p.t, srv: p.srv, hash: parsed.ModelHash}
	return elementNames(r.property(element, "featuringType").Values)
}

// A `featuring` declaration of an excluded document gives no feature a featuring type on a read.
func TestElementPropertiesFeaturingTypeLeavesOutAnExcludedDocument(t *testing.T) {
	t.Parallel()
	r := parseDocumentsForElementProperties(t,
		&pb.SourceDocument{Name: "a.kerml", Language: "kerml", Source: &pb.SourceDocument_Content{Content: `package A {
	classifier T;
	feature g;
	featuring Links::links by T;
}`}},
		&pb.SourceDocument{Name: "c.kerml", Language: "kerml", Source: &pb.SourceDocument_Content{Content: `package C {
	classifier X;
	featuring Base::things by X;
	featuring Links::links by X;
	featuring A::g by X;
	classifier Broken { ; }`}},
	)
	for name, want := range map[string][]string{"Base::things": nil, "Links::links": {"A::T"}, "A::g": nil} {
		resp := r.read(name, "featuringType")
		if got := excludedNames(resp); !slices.Equal(got, []string{"c.kerml"}) {
			t.Fatalf("excluded documents = %v, want [c.kerml]", got)
		}
		if got := elementNames(r.property(name, "featuringType").Values); !slices.Equal(got, want) {
			t.Errorf("%s featuringType = %v, want %v", name, got, want)
		}
	}
	for _, property := range r.read("Base::things").Properties {
		if property.Name == "featuringType" {
			t.Errorf("Base::things lists featuringType %v among every property, want it left out", elementNames(property.Values))
		}
	}
}

// A `member` feature has no FeatureMembership, so the type holding it is not one of its featuring
// types (KerML 8.3.3.3.4), on the property read and the reflective read alike.
func TestElementPropertiesFeaturingTypeLeavesOutTheHolderOfAMemberFeature(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Language: "kerml",
		Source: &pb.ParseFileRequest_Content{Content: `package P {
		classifier B;
		classifier C {
			member feature f;
			member feature g featured by B;
			feature h featured by B;
		}
	}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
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
		{"P::C::f", nil},
		{"P::C::g", []string{"P::B"}},
		{"P::C::h", []string{"P::B", "P::C"}},
	} {
		if got := elementNames(r.property(tc.feature, "featuringType").Values); !slices.Equal(got, tc.want) {
			t.Errorf("%s featuringType = %v, want %v", tc.feature, got, tc.want)
		}
		sym, ok := reader.lookup(tc.feature)
		if !ok {
			t.Fatalf("%s is not an element of the model", tc.feature)
		}
		reader.mu.Lock()
		reflective, _ := reader.semantics.ReflectiveElements(sym, "featuringType")
		reader.mu.Unlock()
		var names []string
		for _, featuring := range reflective {
			names = append(names, reader.semantics.QualifiedNameOf(featuring))
		}
		if !slices.Equal(names, tc.want) {
			t.Errorf("%s reflective featuringType = %v, want %v", tc.feature, names, tc.want)
		}
	}
}
