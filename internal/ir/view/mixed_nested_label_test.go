package view

import (
	"strings"
	"testing"
)

const nestedLabelModel = `package Probe {
	private import OpenSysMLRenderings::*;
	part def Wheel;
	part def Person;
	attribute def Mass;
	metadata def 'Safety Level';
	part def Car {
		part wheels[4] : Wheel;
		ref part driver[0..1] : Person;
		part body;
		attribute mass : Mass;
		port plug;
		abstract ref part spare;
		#'Safety Level' ref part pilot;
	}
	view nested {
		expose Probe;
		render asMixedDiagram;
	}
}`

// DOT and Mermaid draw no membership edge to a usage nested in its owner, so the usage's label
// says what the diamond and its end did: `ref` before the kind of a referential usage, and the
// multiplicity after the name when multiplicities are shown.
func TestMixedNestedUsageLabelCarriesItsMembership(t *testing.T) {
	rendering := renderSource(t, "Probe::nested", nestedLabelModel).showing(Shown{ElementMultiplicities: true})
	dot, err := rendering.Write(FormDot)
	if err != nil {
		t.Fatalf("write dot: %v", err)
	}
	for form, drawing := range map[string]string{"DOT": dot, "Mermaid": rendering.Mermaid()} {
		for _, want := range []string{"«ref part»", "«abstract ref part»", "wheels[4]", "driver[0..1]"} {
			if !strings.Contains(drawing, want) {
				t.Errorf("%s label carries no %q:\n%s", form, want, drawing)
			}
		}
		// A user-defined keyword is one modifier, whatever its name holds.
		if !strings.Contains(drawing, "Level' ref part»") && !strings.Contains(drawing, "Level&#39; ref part»") {
			t.Errorf("%s writes no `ref` after the keyword #'Safety Level':\n%s", form, drawing)
		}
		// Only the referential parts are `ref`: an attribute's and a port's kind already settles it.
		if n := strings.Count(drawing, "ref "); n != 3 {
			t.Errorf("%s writes %d `ref` keyword(s), want three, on driver, spare and pilot:\n%s", form, n, drawing)
		}
	}
}

// Multiplicities are an optional notation element: a label carries none unless they are shown,
// while the `ref` keyword, which stands for the glyph, stays.
func TestMixedNestedUsageLabelLeavesHiddenMultiplicitiesOut(t *testing.T) {
	rendering := renderSource(t, "Probe::nested", nestedLabelModel)
	dot, err := rendering.Write(FormDot)
	if err != nil {
		t.Fatalf("write dot: %v", err)
	}
	for form, drawing := range map[string]string{"DOT": dot, "Mermaid": rendering.Mermaid()} {
		if strings.Contains(drawing, "[4]") || strings.Contains(drawing, "[0..1]") {
			t.Errorf("%s label carries a multiplicity that is not shown:\n%s", form, drawing)
		}
		if !strings.Contains(drawing, "«ref part»") {
			t.Errorf("%s label carries no «ref part»:\n%s", form, drawing)
		}
	}
}

// The forms that draw the membership edge keep the diamond and its end, and the plain label.
func TestMixedNestedUsageLabelIsPlainWhereTheEdgeIsDrawn(t *testing.T) {
	rendering := renderSource(t, "Probe::nested", nestedLabelModel).showing(Shown{ElementMultiplicities: true})
	plantuml, err := rendering.Write(FormPlantUML)
	if err != nil {
		t.Fatalf("write plantuml: %v", err)
	}
	for form, drawing := range map[string]string{"text": rendering.Text(), "PlantUML": plantuml} {
		if strings.Contains(drawing, "«ref part»") || strings.Contains(drawing, "wheels[4]") {
			t.Errorf("%s repeats the membership on the label beside its edge:\n%s", form, drawing)
		}
	}
}
