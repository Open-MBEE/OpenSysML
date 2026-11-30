package view

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// Analysis makes each annotation body's scope its metadata definition's, which a document read
// from its record skips: a tree draws a feature the body declares as its own either way.
func TestTreeRenderingIsTheSameOnceAnnotationBodiesAreLinked(t *testing.T) {
	for _, view := range []string{"HeadingViews::headings", "HeadingViews::nodes"} {
		r, idx := loadFixture(t, "spec-compartments.sysml")
		unlinked, err := r.Render(lookup(t, idx, view))
		if err != nil {
			t.Fatalf("render %s: %v", view, err)
		}
		resolve.New(idx).LinkMetadataBodies("spec-compartments.sysml")
		linked, err := r.Render(lookup(t, idx, view))
		if err != nil {
			t.Fatalf("render %s once linked: %v", view, err)
		}
		if got, want := linked.Text(), unlinked.Text(); got != want {
			t.Errorf("%s draws differently once its annotation bodies are linked:\n%s\nwant:\n%s", view, got, want)
		}
	}
}
