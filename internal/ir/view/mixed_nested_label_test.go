package view

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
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

// A usage of a kind that is referential by what it is takes no `ref`: its keyword says so. The
// `ref part` beside them does.
func TestMixedNestedReferentialKindTakesNoRef(t *testing.T) {
	const model = `package Probe {
	private import Views::*;
	private import OpenSysMLRenderings::*;
	part def Car {
		ref part twin;
		attribute mass;
		port plug;
		perform action drive;
		exhibit state modes;
	}
	view nested {
		expose Probe::**;
		render asMixedDiagram;
	}
}`
	rendering := renderSource(t, "Probe::nested", model)
	dot, err := rendering.Write(FormDot)
	if err != nil {
		t.Fatalf("write dot: %v", err)
	}
	referential := map[string]bool{}
	nodes := rendering.nodeTree().nodes
	for id, membership := range rendering.nestedFeatures() {
		if membership.reference {
			referential[ast.NotationKeyword(nodes[id].Kind)] = true
		}
	}
	for _, kind := range []string{"part", "attribute", "port", "perform action", "exhibit state"} {
		if !referential[kind] {
			t.Errorf("the rendering nests no referential %q; nested referential kinds: %v", kind, referential)
		}
	}
	// Nor does a usage the standard library declares, whatever it says of itself: `ref view self`.
	library := 0
	for _, edge := range rendering.Edges {
		if node := nodes[edge.To]; edge.libraryMember && edge.Kind == EdgeReference && node.Name == "self" && nestedMembership(edge, rendering.nodeTree()) {
			library++
		}
	}
	if library == 0 {
		t.Error("the rendering nests no library `self` by a reference membership")
	}
	for form, drawing := range map[string]string{"DOT": dot, "Mermaid": rendering.Mermaid()} {
		if n := strings.Count(drawing, "ref "); n != 1 || !strings.Contains(drawing, "«ref part»") {
			t.Errorf("%s writes %d `ref` keyword(s), want only «ref part» on twin:\n%s", form, n, drawing)
		}
	}
}

// The keyword of a nested referential usage takes `ref` only where its kind could be composite.
func TestNestedReferenceKeyword(t *testing.T) {
	for kind, want := range map[string]string{
		"part":                 "ref part",
		"item":                 "ref item",
		"occurrence":           "ref occurrence",
		"action":               "ref action",
		"state":                "ref state",
		"view":                 "ref view",
		"abstract part":        "abstract ref part",
		"#'Safety Level' part": "#'Safety Level' ref part",
		"attribute":            "attribute",
		"enum":                 "enum",
		"port":                 "port",
		"end part":             "end part",
		"variant":              "variant",
		"subject":              "subject",
		"actor":                "actor",
		"stakeholder":          "stakeholder",
		"perform":              "perform",
		"perform action":       "perform action",
		"exhibit":              "exhibit",
		"exhibit state":        "exhibit state",
		"succession":           "succession",
		"succession usage":     "succession usage",
		"reference usage":      "reference usage",
		"cross feature":        "cross feature",
	} {
		node := &Node{ID: "n", Kind: kind}
		l := labeller{nested: map[string]featureMembership{"n": {reference: true}}}
		if got := l.kindKeyword(node); got != want {
			t.Errorf("kindKeyword(%q) = %q, want %q", kind, got, want)
		}
	}
}
