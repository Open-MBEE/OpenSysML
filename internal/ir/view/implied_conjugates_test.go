package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const conjugatesFixture = "implied-conjugates.sysml"

// conjugateNames counts the implied conjugates a rendering draws as nodes or rows, by own name.
func conjugateNames(rendering *Rendering) map[string]int {
	names := map[string]int{}
	note := func(name string) {
		if own := name[strings.LastIndex(name, "::")+1:]; strings.Contains(own, "'~") {
			names[strings.Trim(own, ":'")]++
		}
	}
	var walk func(nodes []*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			note(node.Name)
			walk(node.Children)
		}
	}
	walk(rendering.Roots)
	for _, row := range rendering.Rows {
		note(row[0])
	}
	return names
}

// The ConjugatedPortDefinition a port definition implies stays in what a recursive or wildcard
// expose reaches, and no rendering draws it.
func TestImpliedConjugatesAreExposedAndNotDrawn(t *testing.T) {
	r, idx := loadFixture(t, conjugatesFixture)
	for _, name := range []string{"interconnection", "unfiltered", "clause", "tree", "noRender", "wildcard", "table",
		"specialized", "nestedTree", "nestedTable"} {
		t.Run(name, func(t *testing.T) {
			view := lookup(t, idx, "ConjugateViews::"+name)
			exposing := view
			if strings.HasPrefix(name, "nested") {
				exposing = lookup(t, idx, "ConjugateViews::"+name+"::inner")
			}
			exposed, err := r.model.ExposedElements(exposing)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(exposed, (*symbols.Symbol).IsConjugatedPortDefinition) {
				t.Errorf("the exposed set lost the implied conjugated port definition")
			}
			rendering, err := r.Render(view)
			if err != nil {
				t.Fatal(err)
			}
			if rendering.Empty() {
				t.Fatal("the rendering is empty")
			}
			if drawn := conjugateNames(rendering); len(drawn) != 0 {
				t.Errorf("implied conjugates drawn: %v", drawn)
			}
			for _, notice := range rendering.Notices {
				if strings.Contains(notice, "'~") {
					t.Errorf("notice tells of an implied conjugate: %s", notice)
				}
			}
		})
	}
}

// Every graph form writes the same drawing, so none names the conjugate.
func TestImpliedConjugatesAreInNoForm(t *testing.T) {
	rendering := render(t, conjugatesFixture, "ConjugateViews::interconnection")
	for _, form := range rendering.Kind.SupportedForms() {
		out, err := rendering.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if !strings.Contains(out, "Plug") {
			t.Errorf("%s does not draw Plug:\n%s", form, out)
		}
		for _, stray := range []string{"~Plug", "~Socket", "<U+007E>", "&#126;"} {
			if strings.Contains(out, stray) {
				t.Errorf("%s draws %s:\n%s", form, stray, out)
			}
		}
	}
}

// A view reaching nothing but an implied conjugate says its exposure is not shown, not that it is empty.
func TestViewOfOnlyAnImpliedConjugateSaysWhyItIsEmpty(t *testing.T) {
	rendering := render(t, conjugatesFixture, "ConjugateViews::onlyImplied")
	if !rendering.Empty() {
		t.Fatalf("drew %v", nodeNames(rendering.Roots))
	}
	if want := "none of the 1 element(s) the view exposes is shown"; !strings.Contains(rendering.emptyReason, want) {
		t.Errorf("empty reason %q, want %q", rendering.emptyReason, want)
	}
}

// An expose naming the conjugate asks for it: it is drawn once, and the ones only reached are not.
func TestConjugateAnExposeNamesIsDrawn(t *testing.T) {
	for _, name := range []string{"named", "namedInherited"} {
		drawn := conjugateNames(render(t, conjugatesFixture, "ConjugateViews::"+name))
		if len(drawn) != 1 || drawn["~Plug"] != 1 {
			t.Errorf("%s draws conjugates %v, want ~Plug once", name, drawn)
		}
	}
}
