package convert

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const impliedModel = `package P {
    part def Vehicle {
        attribute mass : ScalarValues::Real;
    }
    part v : Vehicle {
        attribute redefines mass = 3.0;
    }
}
`

func impliedGraph(t *testing.T, text string, opts Options) *rdf.Graph {
	t.Helper()
	graph, err := ModelGraph([]Input{{Name: "m.sysml", Data: []byte(text)}}, opts)
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

// impliedByMetaclass counts the elements of graph stating isImplied true, by metaclass.
func impliedByMetaclass(graph *rdf.Graph) map[string]int {
	counts := map[string]int{}
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+"isImplied") {
			counts[rdf.LocalName(graph.Type(subject))]++
		}
	}
	return counts
}

// withoutSourceText is graph without the text its elements were written as, so that reading it
// back rests on the structure it states.
func withoutSourceText(graph *rdf.Graph) *rdf.Graph {
	out := rdf.NewGraphOf(append([]rdf.Triple(nil), graph.Triples()...), graph.Prefixes)
	out.RewriteTriples(func(t *rdf.Triple) bool {
		return t.Predicate.Value != rdf.OpenSysML+"sourceText" && t.Predicate.Value != rdf.OpenSysML+"sourceTail"
	})
	return out
}

// Off, the output states no implied relationship and no isImpliedIncluded, and the option does not move it.
func TestDefaultOutputHoldsNoImpliedRelationship(t *testing.T) {
	for _, to := range []Format{FormatTurtle, FormatAPIJSON} {
		plain, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, to, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if to == FormatTurtle && (bytes.Contains(plain, []byte("isImpliedIncluded")) || bytes.Contains(plain, []byte("sysml:isImplied "))) {
			t.Errorf("%s: the default output states an implied flag", to)
		}
		if bytes.Contains(plain, []byte("_implied")) || bytes.Contains(plain, []byte("_held")) {
			t.Errorf("%s: the default output holds an element minted for an implied relationship", to)
		}
		included, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, to, Options{IncludeImplied: true})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(plain, included) {
			t.Errorf("%s: the option leaves the output as it is by default", to)
		}
	}
}

// On, each of the four categories is written as an element stating isImplied, with the elements
// held for the binding connector, and every element stating the flag states the mapping's marker.
func TestIncludedOutputStatesImpliedRelationships(t *testing.T) {
	graph := impliedGraph(t, impliedModel, Options{IncludeImplied: true})
	counts := impliedByMetaclass(graph)
	for _, metaclass := range []string{"Subclassification", "Subsetting", "Redefinition", "TypeFeaturing", "ReferenceSubsetting", "FeatureChaining", "OwningMembership"} {
		if counts[metaclass] == 0 {
			t.Errorf("no implied %s is written: %v", metaclass, counts)
		}
	}
	element := func(id string) rdf.Term { return rdf.ElementIRIForID(id) }
	specialization := element("P__Vehicle_impliedspecialization0")
	if got := rdf.LocalName(graph.Type(specialization)); got != "Subclassification" {
		t.Fatalf("Vehicle's implied specialization is a %q", got)
	}
	for _, property := range []string{"owningRelatedElement", "specific", "subclassifier"} {
		if owner, _ := graph.Object(specialization, rdf.SysML+property); owner != element("P__Vehicle") {
			t.Errorf("the implied specialization's %s is %v", property, owner)
		}
	}
	owned := false
	for _, relationship := range graph.Objects(element("P__Vehicle"), rdf.SysML+"ownedRelationship") {
		owned = owned || relationship == specialization
	}
	if !owned {
		t.Error("Vehicle does not own its implied specialization")
	}
	binding := element("P__v__mass_heldbinding0")
	if got := rdf.LocalName(graph.Type(binding)); got != "BindingConnector" {
		t.Errorf("the binding connector held for the feature value is a %q", got)
	}
	if !graph.BoolValue(binding, rdf.SysML+"isImplied") {
		t.Error("the binding connector implied by the feature value does not state isImplied")
	}
	flagged := 0
	for _, subject := range graph.Subjects() {
		if !graph.HasProperty(subject, rdf.SysML+"isImpliedIncluded") {
			continue
		}
		flagged++
		if !graph.BoolValue(subject, rdf.SysML+"isImpliedIncluded") || !graph.BoolValue(subject, rdf.OpenSysML+"statedDefaults") {
			t.Errorf("<%s> states isImpliedIncluded without true or without the mapping's marker", subject.Value)
		}
	}
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+"isImplied") && !graph.BoolValue(subject, rdf.SysML+"isImpliedIncluded") {
			t.Errorf("<%s> is implied and does not state isImpliedIncluded", subject.Value)
		}
	}
	if flagged == 0 {
		t.Error("no element states isImpliedIncluded")
	}
}

// The ids of the included elements are stable, distinct in both id forms, and one per element.
func TestIncludedElementIDsAreStableInBothForms(t *testing.T) {
	qualified := impliedByMetaclass(impliedGraph(t, impliedModel, Options{IncludeImplied: true}))
	for _, form := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		opts := Options{IncludeImplied: true, ID: form}
		first := rdf.WriteTurtle(impliedGraph(t, impliedModel, opts))
		second := rdf.WriteTurtle(impliedGraph(t, impliedModel, opts))
		if !bytes.Equal(first, second) {
			t.Errorf("id form %v: two conversions of one model differ", form)
		}
		counts := impliedByMetaclass(impliedGraph(t, impliedModel, opts))
		for metaclass, n := range qualified {
			if counts[metaclass] != n {
				t.Errorf("id form %v: %d implied %s, %d with qualified ids", form, counts[metaclass], metaclass, n)
			}
		}
		// A declaration added after the others leaves the ids of their included elements alone.
		grown := impliedGraph(t, strings.Replace(impliedModel, "}\n", "}\n    part w : Vehicle;\n", 1), opts)
		for _, subject := range impliedGraph(t, impliedModel, opts).Subjects() {
			if graph := impliedGraph(t, impliedModel, opts); graph.BoolValue(subject, rdf.SysML+"isImplied") && grown.Type(subject) != graph.Type(subject) {
				t.Errorf("id form %v: <%s> is gone once a sibling is declared", form, subject.Value)
			}
		}
	}
}

// Included output reads back as the model as written, with the notice, in both forms; writing that
// text again with the option gives the same output, with and without the source text.
func TestIncludedOutputRoundTrips(t *testing.T) {
	for _, form := range []Format{FormatTurtle, FormatAPIJSON} {
		opts := Options{IncludeImplied: true}
		first, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, form, opts)
		if err != nil {
			t.Fatal(err)
		}
		var notices []string
		back, err := ConvertWith("m."+form.String(), first, form, FormatSysML, Options{Warn: func(s string) { notices = append(notices, s) }})
		if err != nil {
			t.Fatalf("%s: reading the included output back: %v", form, err)
		}
		if string(back) != impliedModel {
			t.Errorf("%s: the included output reads back as\n%s", form, back)
		}
		if len(notices) != 1 || notices[0] != ImpliedOmittedNotice {
			t.Errorf("%s: reading back reports %q", form, notices)
		}
		second, err := ConvertWith("m.sysml", back, FormatSysML, form, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, second) {
			t.Errorf("%s: the round trip moves the included output", form)
		}
		plain, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, form, Options{})
		if err != nil {
			t.Fatal(err)
		}
		plainBack, err := ConvertWith("m."+form.String(), plain, form, FormatSysML, Options{Warn: func(s string) { t.Errorf("%s: default output reads back with %q", form, s) }})
		if err != nil || !bytes.Equal(plainBack, back) {
			t.Errorf("%s: default output reads back differently (%v)", form, err)
		}
	}
	// Without the source text the structure alone carries the hop.
	graph := impliedGraph(t, impliedModel, Options{IncludeImplied: true})
	canonical, err := FromGraph(withoutSourceText(graph), FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := FromGraph(withoutSourceText(impliedGraph(t, impliedModel, Options{})), FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canonical, plain) {
		t.Errorf("without source text the included output reads back as\n%s\nand the default output as\n%s", canonical, plain)
	}
	again := impliedGraph(t, string(canonical), Options{IncludeImplied: true})
	if got, want := rdf.WriteTurtle(withoutSourceText(again)), rdf.WriteTurtle(withoutSourceText(graph)); !bytes.Equal(got, want) {
		t.Error("writing the canonical text again with the option moves the output")
	}
}

// A graph an external writer states with isImpliedIncluded keeps its implied relationships: only
// this mapping's own included output is read as the model without them.
func TestExternalIncludedGraphIsNotStripped(t *testing.T) {
	graph := impliedGraph(t, impliedModel, Options{IncludeImplied: true})
	graph.RewriteTriples(func(t *rdf.Triple) bool { return t.Predicate.Value != rdf.OpenSysML+"statedDefaults" })
	warned := false
	_, _ = FromGraphWith(graph, FormatSysML, Options{Warn: func(s string) { warned = warned || s == ImpliedOmittedNotice }})
	if warned {
		t.Error("a graph without the mapping's marker is read as this mapping's included output")
	}
}

// An element owning an implied relationship states isImpliedIncluded (validateElementIsImpliedIncluded):
// the included output satisfies it, and a graph that drops the flag from one owner is refused.
func TestElementOwningImpliedRelationshipIsImpliedIncluded(t *testing.T) {
	graph := impliedGraph(t, impliedModel, Options{IncludeImplied: true})
	if _, err := FromGraph(graph, FormatSysML); err != nil {
		t.Fatalf("the included output is refused: %v", err)
	}
	owner := rdf.ElementIRIForID("P__Vehicle")
	graph.RewriteTriples(func(t *rdf.Triple) bool {
		return t.Subject != owner || t.Predicate.Value != rdf.SysML+"isImpliedIncluded"
	})
	_, err := FromGraph(graph, FormatSysML)
	if err == nil || !strings.Contains(err.Error(), "validateElementIsImpliedIncluded") || !strings.Contains(err.Error(), "P__Vehicle") {
		t.Errorf("an owner of an implied relationship without the flag is read with %v", err)
	}
	// Ownership stated from the owner alone is checked the same.
	graph.RewriteTriples(func(t *rdf.Triple) bool {
		return t.Predicate.Value != rdf.SysML+"owningRelatedElement"
	})
	_, err = FromGraph(graph, FormatSysML)
	if err == nil || !strings.Contains(err.Error(), "validateElementIsImpliedIncluded") || !strings.Contains(err.Error(), "P__Vehicle") {
		t.Errorf("an owner stating ownedRelationship alone, without the flag, is read with %v", err)
	}
	// A relationship that is not implied asks nothing of its owner.
	if _, err := FromGraph(impliedGraph(t, impliedModel, Options{}), FormatSysML); err != nil {
		t.Errorf("the default output is refused: %v", err)
	}
}

// An implied relationship of an element the output does not write is refused: the others of the
// model would otherwise stand as a complete set (KerML 8.3.2.1).
func TestIncludedOutputRefusesAPartialSet(t *testing.T) {
	const text = "package P {\n\tpackage N { part def A; }\n\tpackage Q { private import N::*[@Approved]; }\n}\n"
	inputs := []Input{{Name: "m.sysml", Data: []byte(text)}}
	if _, err := ModelGraph(inputs, Options{}); err != nil {
		t.Fatalf("the default output is refused: %v", err)
	}
	_, err := ModelGraph(inputs, Options{IncludeImplied: true})
	if err == nil || !strings.Contains(err.Error(), "partial set") || !strings.Contains(err.Error(), "m.sysml:3:") {
		t.Errorf("a model with an implied relationship of an unwritten element converts with %v", err)
	}
}
