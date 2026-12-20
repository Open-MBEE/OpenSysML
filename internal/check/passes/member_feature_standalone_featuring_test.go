package passes

import (
	"slices"
	"testing"
)

// A standalone `featuring` declaration gives a `member` feature a featuringType (KerML 8.3.3.3.4), so a
// reference from a type that is not that featuring type is reported; the pilot accepts these.
func TestMemberFeatureWithStandaloneFeaturingIsFeaturedByIt(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"featuring of by its owner", `package DR2 {
    class A { member feature g; }
    featuring of A::g by A;
    class B { feature value = A::g; }
}`, []string{"A::g"}},
		{"featuring by its owner", `package DR2b {
    class A { member feature g; }
    featuring A::g by A;
    class B { feature value = A::g; }
}`, []string{"A::g"}},
		{"featuring by another type", `package F {
    classifier T;
    classifier A { member feature g; feature f; }
    feature pf;
    featuring A::g by T;
    featuring of pf by T;
    classifier B { feature r1 = A::g; feature r2 = A::f; feature r3 = pf; }
    classifier T2 specializes T { feature r4 = A::g; feature r5 = pf; }
}`, []string{"A::g", "A::f", "pf"}},
		{"chain starting at a standalone-featured feature", `package C {
    classifier T;
    classifier A { feature x; member feature c chains A::h.x; member feature h : A; }
    featuring A::h by T;
    classifier B { feature r = A::c; }
}`, []string{"A::c"}},
		{"inline featured by beside a standalone one", `package I {
    classifier T;
    classifier U;
    classifier A { member feature g featured by U; }
    featuring A::g by T;
    classifier B { feature r = A::g; }
}`, []string{"A::g"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := featuringTypesReports(t, "<t>.kerml", tc.src); !slices.Equal(got, tc.want) {
				t.Errorf("reported %v, want %v", got, tc.want)
			}
		})
	}
}

// A connector end naming a `member` feature with a standalone `featuring` is reported by the connector rule.
func TestMemberFeatureWithStandaloneFeaturingAsConnectorEnd(t *testing.T) {
	src := `package K {
    classifier T;
    classifier A { member feature g; }
    featuring A::g by T;
    classifier B {
        feature x;
        connector from x to A::g;
    }
}`
	if got := memberDiagnostics(t, "<t>.kerml", src, "feature-reference-featuring-types"); len(got) != 0 {
		t.Errorf("feature-reference-featuring-types: reported %v, want none", got)
	}
	if got := memberDiagnostics(t, "<t>.kerml", src, "connector-type-featuring"); !slices.Equal(got, []string{"A::g"}) {
		t.Errorf("connector-type-featuring: reported %v, want [A::g]", got)
	}
}
