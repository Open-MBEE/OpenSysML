package passes

import (
	"strings"
	"testing"
)

// featuringTypesReports returns the source text of each reference src reports as
// not accessible.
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

// TestMemberFeatureHasNoImpliedFeaturingType: a feature declared `member` in a type is
// owned through a membership that is not a FeatureMembership, so the type is not its
// featuring type (KerML 7.3.2.6) and, stating no `featured by`, it is accessible anywhere.
// A feature the type owns as a feature stays reachable only from that type.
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

// TestReflectiveEnumerationLiteralIsAccessible: the reflective library declares each
// literal of a metamodel enumeration as a member feature of a datatype, not as an owned
// feature (KerML 9.2.17), so a model names it wherever it writes a value.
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

// TestMemberConnectorKeepsItsDefaultFeaturingType: a connector declared `member` has no featuring
// type by ownership, but the default one its related features share (KerML checkConnectorTypeFeaturing),
// so it still reaches the features of the type that declares it, as a connector and as a binding.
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

// TestMemberChainKeepsItsFirstFeaturingType: a feature declared `member` with a chain has the
// featuring types of its first chaining feature (KerML deriveFeatureFeaturingType), so it is not
// accessible from an unrelated type.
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
