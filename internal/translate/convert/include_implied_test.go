package convert

import (
	"bytes"
	"errors"
	"slices"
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

const scopedOne = `package P {
    @IdentityMetadata::ProjectRef { projectId = "one"; branch = "main"; }
    part def A { attribute x : ScalarValues::Integer = 1 + 2; }
    part a : A;
}
`

const scopedTwo = `package Q {
    @IdentityMetadata::ProjectRef { projectId = "two"; branch = "main"; }
    part def A { attribute x : ScalarValues::Integer = 3 + 4; attribute y = x; }
    part a : A { :>> x = 5; }
}
`

// bindingEnds is the source and target of each binding connector of the model in graph, by subject,
// a library's stubs apart; the fixtures author none, so each is one held for an implied binding.
func bindingEnds(t *testing.T, graph *rdf.Graph) map[string][2]string {
	t.Helper()
	ends := map[string][2]string{}
	for _, subject := range graph.Subjects() {
		if rdf.LocalName(graph.Type(subject)) != "BindingConnector" || graph.HasProperty(subject, rdf.SysML+"isLibraryElement") {
			continue
		}
		source, hasSource := graph.Object(subject, rdf.SysML+"source")
		target, hasTarget := graph.Object(subject, rdf.SysML+"target")
		if !hasSource || !hasTarget {
			t.Errorf("<%s> states a source: %v, a target: %v", subject.Value, hasSource, hasTarget)
		}
		ends[subject.Value] = [2]string{source.Value, target.Value}
	}
	return ends
}

// In a graph of two project scopes an included element takes its owner's scope, expression
// parameters included, and its ends are those the one-scope conversion states, under the qualifier.
func TestIncludedBindingsKeepTheirEndsAcrossProjectScopes(t *testing.T) {
	opts := Options{IncludeImplied: true}
	both, err := ModelGraph([]Input{{Name: "one.sysml", Data: []byte(scopedOne)}, {Name: "two.sysml", Data: []byte(scopedTwo)}}, opts)
	if err != nil {
		t.Fatal(err)
	}
	scoped := bindingEnds(t, both)
	want := map[string][2]string{}
	for qualifier, text := range map[string]string{".one:": scopedOne, ".two:": scopedTwo} {
		qualify := func(iri string) string {
			for _, namespace := range []string{rdf.Element, rdf.Expression} {
				if id, ok := strings.CutPrefix(iri, namespace); ok {
					return namespace + qualifier + id
				}
			}
			t.Fatalf("<%s> is not an element or expression subject", iri)
			return ""
		}
		alone := bindingEnds(t, impliedGraph(t, text, opts))
		if len(alone) == 0 {
			t.Fatalf("%s: the one-scope conversion states no implied binding connector", qualifier)
		}
		for subject, ends := range alone {
			want[qualify(subject)] = [2]string{qualify(ends[0]), qualify(ends[1])}
		}
	}
	if len(scoped) != len(want) {
		t.Errorf("the two scopes state %d implied binding connectors, each alone %d in all", len(scoped), len(want))
	}
	for subject, ends := range want {
		if scoped[subject] != ends {
			t.Errorf("<%s> runs %v, want %v", subject, scoped[subject], ends)
		}
	}
	// The binding of the operand `1` of `1 + 2`, spelled out.
	binding := rdf.Expression + ".one:P__A__x_pvalue_pin0_heldbinding0"
	if got, pin := scoped[binding], rdf.Expression+".one:P__A__x_pvalue_pin0"; got != [2]string{binding + "_heldend0_heldchain0", pin} {
		t.Errorf("<%s> runs %v", binding, got)
	}
	for _, triple := range both.Triples() {
		object := triple.Object
		if object.IsIRI() && strings.Contains(object.Value, "_held") && !both.HasProperty(object, rdf.RDFType) {
			t.Fatalf("<%s> %s refers to <%s>, which the graph does not state", triple.Subject.Value, rdf.LocalName(triple.Predicate.Value), object.Value)
		}
	}
}

// A uuid depends on the scopes of the graph, so with uuid ids the bindings are held against those
// under name-derived ids: as many, their ends stated, of the same metaclasses under a like owner.
func TestIncludedBindingsKeepTheirEndsAcrossProjectScopesWithUUIDs(t *testing.T) {
	inputs := []Input{{Name: "one.sysml", Data: []byte(scopedOne)}, {Name: "two.sysml", Data: []byte(scopedTwo)}}
	shapes := func(opts Options) []string {
		graph, err := ModelGraph(inputs, opts)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for subject, ends := range bindingEnds(t, graph) {
			owner, _ := graph.Object(rdf.IRI(subject), rdf.SysML+"owner")
			shape := rdf.LocalName(graph.Type(owner))
			for _, end := range ends {
				if !graph.HasProperty(rdf.IRI(end), rdf.RDFType) {
					t.Errorf("<%s> runs to <%s>, which the graph does not state", subject, end)
				}
				shape += " " + rdf.LocalName(graph.Type(rdf.IRI(end)))
			}
			out = append(out, shape)
		}
		slices.Sort(out)
		return out
	}
	named := shapes(Options{IncludeImplied: true})
	if got := shapes(Options{IncludeImplied: true, ID: export.IDUUID}); len(named) == 0 || !slices.Equal(got, named) {
		t.Errorf("with uuid ids the implied bindings run\n%v\nwith name-derived ids\n%v", got, named)
	}
}

// An ElementId annotation is written as its element's id, so nothing is included for it or its body.
func TestIncludedOutputOfAModelDeclaringAnElementID(t *testing.T) {
	const model = `package P {
    part def A { @IdentityMetadata::ElementId { id = "shared"; } attribute x : ScalarValues::Integer = 1 + 2; }
    part a : A;
}
`
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	if impliedByMetaclass(graph)["Subclassification"] == 0 {
		t.Error("the output states no implied Subclassification")
	}
	for _, subject := range graph.Subjects() {
		if strings.Contains(subject.Value, "ElementId") || strings.Contains(subject.Value, "__id_") {
			t.Errorf("<%s> is written for the annotation", subject.Value)
		}
	}
}

// In process the interchange form refuses implied relationships as the command does.
func TestInterchangeRefusesIncludedImplied(t *testing.T) {
	opts := Options{IncludeImplied: true, Interchange: true}
	if _, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, FormatAPIJSON, opts); !errors.Is(err, ErrInterchangeIncludesImplied) {
		t.Errorf("one document: %v", err)
	}
	var out bytes.Buffer
	err := ConvertModelTo(&out, []Input{{Name: "m.sysml", Data: []byte(impliedModel)}}, FormatAPIJSON, opts)
	if !errors.Is(err, ErrInterchangeIncludesImplied) || out.Len() != 0 {
		t.Errorf("a model of documents: %v, %d bytes written", err, out.Len())
	}
}

// A graph written with implied relationships included is refused the interchange form as the model is.
func TestInterchangeRefusesAnIncludedGraph(t *testing.T) {
	for _, form := range []Format{FormatTurtle, FormatAPIJSON} {
		included, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, form, Options{IncludeImplied: true})
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err = ConvertTo(&out, "m", included, form, FormatAPIJSON, Options{Interchange: true})
		if !errors.Is(err, ErrInterchangeIncludesImplied) || out.Len() != 0 {
			t.Errorf("included %s: %v, %d bytes written", form, err, out.Len())
		}
		// The same graph converts without the interchange form, and a graph without them in it.
		if _, err := ConvertWith("m", included, form, FormatAPIJSON, Options{}); err != nil {
			t.Errorf("included %s to api-json: %v", form, err)
		}
		plain, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, form, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ConvertWith("m", plain, form, FormatAPIJSON, Options{Interchange: true}); err != nil {
			t.Errorf("default %s to the interchange form: %v", form, err)
		}
	}
}

// The marker spelled with the other lexical form of xsd:boolean true is the same marker.
func TestInterchangeRefusesAnIncludedGraphSpelledWithOne(t *testing.T) {
	included, err := ConvertWith("m.sysml", []byte(impliedModel), FormatSysML, FormatTurtle, Options{IncludeImplied: true})
	if err != nil {
		t.Fatal(err)
	}
	const stated = `sysml:isImpliedIncluded "true"^^xsd:boolean`
	if !bytes.Contains(included, []byte(stated)) {
		t.Fatalf("the included Turtle does not state %s", stated)
	}
	spelled := bytes.ReplaceAll(included, []byte(stated), []byte(`sysml:isImpliedIncluded "1"^^xsd:boolean`))
	var out bytes.Buffer
	err = ConvertTo(&out, "m", spelled, FormatTurtle, FormatAPIJSON, Options{Interchange: true})
	if !errors.Is(err, ErrInterchangeIncludesImplied) || out.Len() != 0 {
		t.Errorf("%v, %d bytes written", err, out.Len())
	}
	// It reads back as the model as written, as the "true" spelling does.
	want, err := ConvertWith("m", included, FormatTurtle, FormatSysML, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ConvertWith("m", spelled, FormatTurtle, FormatSysML, Options{})
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("read-back differs from the \"true\" spelling: %v", err)
	}
}

// Relationship::relatedElement is its source then its target (KerML 8.3.2.1.3), stated on an
// included relationship as on a written one.
func TestIncludedRelationshipStatesItsRelatedElements(t *testing.T) {
	graph := impliedGraph(t, impliedModel, Options{IncludeImplied: true})
	checked := 0
	for _, subject := range graph.Subjects() {
		if !graph.BoolValue(subject, rdf.SysML+"isImplied") {
			continue
		}
		ends := append(graph.Objects(subject, rdf.SysML+"source"), graph.Objects(subject, rdf.SysML+"target")...)
		if len(ends) == 0 {
			continue
		}
		checked++
		related := graph.Objects(subject, rdf.SysML+"relatedElement")
		for _, end := range ends {
			if !slices.Contains(related, end) {
				t.Errorf("<%s> relates %v, which lacks its end <%s>", subject.Value, related, end.Value)
			}
		}
		for _, element := range related {
			if !slices.Contains(ends, element) {
				t.Errorf("<%s> relates <%s>, which is neither its source nor its target", subject.Value, element.Value)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no included relationship states a source or a target")
	}
}
