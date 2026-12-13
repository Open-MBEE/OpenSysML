package grpc

import (
	"slices"
	"testing"
)

// A satisfy's satisfyingFeature is the feature its subject is bound to: the one `by` or the first binding
// of the subject in its body names, else Base::things::that (SysML v2 8.3.21.10, 8.4.17.3).
func TestElementPropertiesReadASatisfyingFeature(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    part def T; requirement def R { subject s : T; }
    part def C { part t : T;
        satisfy requirement plain : R;
        satisfy requirement named : R by t;
        satisfy requirement bound : R { part u : T; bind s = u; }
        satisfy requirement ends : R { binding { end ::> s; end ::> t; } }
        satisfy requirement self : R { bind s = s; }
    }
}`)
	for _, c := range []struct {
		satisfy string
		want    []string
	}{
		{"P__C__plain", []string{"Base::things::that"}},
		{"P__C__named", []string{"P::C::t"}},
		{"P__C__bound", []string{"P::C::bound::u"}},
		{"P__C__ends", []string{"P::C::t"}},
		{"P__C__self", nil},
	} {
		property := r.property(c.satisfy, "satisfyingFeature")
		if property.Unsupported != "" {
			t.Errorf("%s: satisfyingFeature is unsupported: %s", c.satisfy, property.Unsupported)
			continue
		}
		var got []string
		for _, value := range property.Values {
			got = append(got, value.GetElement().GetQualifiedName())
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: satisfyingFeature = %v, want %v", c.satisfy, got, c.want)
		}
	}
	// The property is SatisfyRequirementUsage's alone: a part declares none.
	if property := r.property("P__C__t", "satisfyingFeature"); property.Unsupported == "" {
		t.Errorf("P__C__t: satisfyingFeature = %v, want it undeclared", property.Values)
	}
}
