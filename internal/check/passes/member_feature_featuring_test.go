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
