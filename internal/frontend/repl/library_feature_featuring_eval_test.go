package repl

import (
	"strings"
	"testing"
)

// A library element's metaobject is read in the session: featuringType holds the session's
// `featuring` types (KerML 8.3.3.3.4) beside the library's; metadata reads what the element owns,
// so not the session's `about` annotation (KerML 8.3.4.8.15).
func TestEvalReflectsOnALibraryElementInTheSession(t *testing.T) {
	s := NewSession()
	if res := s.SubmitFiles([]SourceFile{{Name: "p.kerml", Text: `package P {
    classifier T;
    featuring Base::things by T;
    metaclass Mark;
    metadata Mark about Base::dataValues;
}`}}); hasSyntaxError(res) {
		t.Fatalf("model does not parse: %v", res.Diagnostics)
	}

	got := metaOK(t, s, "%eval (Base::things meta KerML::Feature).featuringType")
	if !strings.Contains(got, "P::T") {
		t.Errorf("Base::things featuringType = %q, want the session's P::T", got)
	}
	// A library feature the session features by nothing reads as the library states it.
	if got := metaOK(t, s, "%eval (Links::links meta KerML::Feature).featuringType"); strings.Contains(got, "P::T") {
		t.Errorf("Links::links featuringType = %q, want none of the session's types", got)
	}
	if got := metaOK(t, s, "%eval Base::dataValues.metadata"); strings.Count(got, "Instance(") != 0 {
		t.Errorf("Base::dataValues.metadata = %q, want the metaobject without the session's `about` annotation", got)
	}

	// Without declarations the library still answers for itself.
	empty := NewSession()
	if got := metaOK(t, empty, "%eval (Base::things meta KerML::Feature).featuringType"); strings.Contains(got, "::T") {
		t.Errorf("an empty session reads Base::things featuringType = %q, want none", got)
	}
}

// A session that declares nothing answers a reflective read of a library element from the
// library alone, and one whose declarations say nothing of the element answers the same.
func TestEvalReflectsOnALibraryElementAsTheLibraryStates(t *testing.T) {
	reads := []struct{ expr, want string }{
		{"(Occurrences::Occurrence::self meta KerML::Feature).featuringType",
			"[meta(Occurrences::Occurrence : KerML::Kernel::Class)]"},
		{"Base::dataValues.metadata", "[meta(Base::dataValues : KerML::Core::Feature)]"},
		{"(Base::things meta KerML::Feature).featuringType", "[]"},
	}
	unrelated := NewSession()
	if res := unrelated.SubmitFiles([]SourceFile{{Name: "q.kerml", Text: "package Q { classifier T; feature f; featuring f by T; }\n"}}); hasSyntaxError(res) {
		t.Fatalf("model does not parse: %v", res.Diagnostics)
	}
	for name, s := range map[string]*Session{"no declarations": NewSession(), "unrelated declarations": unrelated} {
		for _, read := range reads {
			want := "✓ " + read.expr + "\n  = " + read.want
			if got := metaOK(t, s, "%eval "+read.expr); got != want {
				t.Errorf("%s: %%eval %s printed %q, want %q", name, read.expr, got, want)
			}
		}
	}
}
