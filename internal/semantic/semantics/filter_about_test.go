package semantics

import "testing"

// A view exposing through a filter on an annotation evaluates that filter
// while the `about` index is still being built — resolving the unqualified
// name one of its `about` usages states looks through the exposure. The `about`
// usages annotate their elements once the index is complete, and the filter reads
// owned metadata only (SysML v2 8.3.26.11), so B, tagged only by `about`, stays out.
func TestFilterVerdictReachedWhileTheAboutIndexBuildsIsNotKept(t *testing.T) {
	m, _, user := buildOverlayModel(t, `
		metadata def Tag;
	`, `
		package P {
			part def A { @Tag; }
			part def B;
		}
		package V {
			view v {
				expose P::*[@Tag];
				metadata u : Tag about A;
				metadata t : Tag about P::B;
			}
		}
	`)
	p := sym(t, user, "P").Scope
	a, b := sym(t, p, "A"), sym(t, p, "B")
	v := sym(t, sym(t, user, "V").Scope, "v")
	if types := annotationTypes(m, b); len(types) != 1 || types[0] != "Tag" {
		t.Fatalf("annotations of B = %v, want [Tag]", types)
	}
	exposed, err := m.ExposedElements(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(exposed) != 1 || exposed[0] != a {
		t.Fatalf("ExposedElements(v) = %v, want [A]", exposed)
	}
}
