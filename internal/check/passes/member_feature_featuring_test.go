package passes

import (
	"fmt"
	"strings"
	"testing"
)

// featuringTypesReports returns the source text of each reference src reports as not accessible.
func featuringTypesReports(t *testing.T, name, src string) []string {
	t.Helper()
	var got []string
	for _, d := range w8cLibraryDiagnostics(t, name, src) {
		if d.Code == "feature-reference-featuring-types" {
			got = append(got, strings.TrimSpace(src[d.Span.Offset:d.Span.End()]))
		}
	}
	return got
}

// A feature declared `member` in a type is not featured by it (KerML 7.3.2.6), so with no
// `featured by` it is accessible anywhere; one the type owns as a feature is not.
func TestMemberFeatureHasNoImpliedFeaturingType(t *testing.T) {
	src := `package P {
	classifier A {
		feature f;
		member feature g;
	}
	classifier B {
		feature viaMember = A::g;
		feature viaFeature = A::f;
	}
}`
	got := featuringTypesReports(t, "<t>.kerml", src)
	if len(got) != 1 || got[0] != "A::f" {
		t.Errorf("want only the owned feature A::f reported, got %v", got)
	}
}

// The reflective library declares each literal of a metamodel enumeration as a member feature
// of a datatype (KerML 9.2.17), so a model names it wherever it writes a value.
func TestReflectiveEnumerationLiteralIsAccessible(t *testing.T) {
	src := `package P {
	private import KerML::Core::FeatureDirectionKind;
	port def PD { attribute portDirection : FeatureDirectionKind; }
	part def Q {
		attribute plain = KerML::Core::FeatureDirectionKind::'out';
		attribute typed : FeatureDirectionKind = FeatureDirectionKind::'in';
		attribute visibility = KerML::Root::VisibilityKind::'public';
		port p : PD { :>> portDirection = FeatureDirectionKind::'out'; }
	}
}`
	if got := featuringTypesReports(t, "<t>.sysml", src); len(got) != 0 {
		t.Errorf("a literal of a reflective enumeration must be accessible, got %v", got)
	}
}

// memberDiagnostics returns the source text of each place src reports with the given code.
func memberDiagnostics(t *testing.T, name, src, code string) []string {
	t.Helper()
	var got []string
	for _, d := range w8cLibraryDiagnostics(t, name, src) {
		if d.Code == code {
			got = append(got, strings.TrimSpace(src[d.Span.Offset:d.Span.End()]))
		}
	}
	return got
}

// A connector or binding declared `member` keeps the default featuring type its related features
// share (KerML checkConnectorTypeFeaturing), so it reaches the features of its owner.
func TestMemberConnectorKeepsItsDefaultFeaturingType(t *testing.T) {
	src := `package P {
	classifier T {
		feature x;
		feature y;
		member connector c from x to y;
		member binding b of x = y;
	}
}`
	for _, code := range []string{"connector-type-featuring", "feature-reference-featuring-types"} {
		if got := memberDiagnostics(t, "<t>.kerml", src, code); len(got) != 0 {
			t.Errorf("the ends of a member connector or binding between features of its owner must be accessible, got %s on %v", code, got)
		}
	}
}

// A feature declared `member` with a chain has the featuring types of its first chaining feature
// (KerML deriveFeatureFeaturingType), so it is not accessible from an unrelated type.
func TestMemberChainKeepsItsFirstFeaturingType(t *testing.T) {
	src := `package P {
	classifier A {
		feature f { feature g; }
		member feature h chains f.g;
	}
	classifier B {
		feature viaChain = A::h;
	}
}`
	got := featuringTypesReports(t, "<t>.kerml", src)
	if len(got) != 1 || got[0] != "A::h" {
		t.Errorf("want the member chain A::h reported from the unrelated B, got %v", got)
	}
}

// The first chaining feature may be a chain no type owns: the member chain is featured through it,
// by the type that features the feature that chain starts from.
func TestMemberChainThroughAPackageLevelChainKeepsItsFeaturingType(t *testing.T) {
	src := `package P {
	classifier A {
		feature f { feature g; }
		member feature h chains mid.tail;
	}
	feature mid chains A::f.g { feature tail; }
	classifier B {
		feature viaChain = A::h;
	}
}`
	got := featuringTypesReports(t, "<t>.kerml", src)
	if len(got) != 1 || got[0] != "A::h" {
		t.Errorf("want the member chain A::h reported from the unrelated B, got %v", got)
	}
}

// Member chains that name each other have no first feature to be featured through: asking for
// their featuring types ends on their owner, so only an unrelated type's reference is reported.
func TestMemberChainsNamingEachOtherEnd(t *testing.T) {
	src := `package P {
	classifier A {
		member feature a chains b.x { feature x; }
		member feature b chains a.x { feature x; }
		feature use = a;
	}
	classifier B {
		feature other = A::a;
	}
}`
	got := featuringTypesReports(t, "<t>.kerml", src)
	if len(got) != 1 || got[0] != "A::a" {
		t.Errorf("want A::a alone reported, from the unrelated B, over a cycle of member chains, got %v", got)
	}
}

// Each link of a run of member chains is walked once, so a long run is answered at once and
// ends on the featuring type of the feature the last one starts from.
func TestLongRunOfMemberChainsIsWalkedOnce(t *testing.T) {
	const links = 48
	var body strings.Builder
	for i := range links {
		fmt.Fprintf(&body, "\t\tmember feature m%d chains m%d.x { feature x; }\n", i, i+1)
	}
	src := fmt.Sprintf("package P {\n\tclassifier A {\n\t\tfeature f { feature g; }\n%s\t\tmember feature m%d chains f.g { feature x; }\n\t}\n"+
		"\tclassifier B {\n\t\tfeature viaChain = A::m0;\n\t}\n}", body.String(), links)
	got := featuringTypesReports(t, "<t>.kerml", src)
	if len(got) != 1 || got[0] != "A::m0" {
		t.Errorf("want A::m0 reported from the unrelated B through %d chains, got %v", links, got)
	}
}
