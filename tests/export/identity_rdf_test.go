package export_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// idTurtle converts notation to Turtle, failing the test on error.
func idTurtle(t *testing.T, src string) []byte {
	t.Helper()
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	return out
}

// toNotation converts Turtle back to notation, failing the test on error.
func toNotation(t *testing.T, turtle []byte) string {
	t.Helper()
	out, err := convert.Convert("m.ttl", turtle, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v\n%s", err, turtle)
	}
	return string(out)
}

// roundTripsExactly asserts notation -> RDF -> notation reproduces the source
// byte for byte, and that the second hop is idempotent.
func roundTripsExactly(t *testing.T, src string) []byte {
	t.Helper()
	turtle := idTurtle(t, src)
	back := toNotation(t, turtle)
	if want := src; back != want {
		t.Errorf("round trip changed the notation:\n--- want ---\n%s--- got ---\n%s", want, back)
	}
	second, err := convert.Convert("m.sysml", []byte(back), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("second hop to turtle: %v", err)
	}
	if string(second) != string(turtle) {
		t.Errorf("second hop is not idempotent:\n--- first ---\n%s--- second ---\n%s", turtle, second)
	}
	return turtle
}

func TestAnnotatedIDRoundTrips(t *testing.T) {
	t.Parallel()
	turtle := roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; branch = "main"; org = "acme"; }
	part def Vehicle {
		@IdentityMetadata::ElementId { id = "8f3a41d0"; }
	}
}
`)
	text := string(turtle)
	for _, want := range []string{
		"<urn:sysmlv2:element:8f3a41d0>",
		`sysml:elementId "8f3a41d0"`,
		`sysx:declaredId "true"^^xsd:boolean`,
		`sysx:projectId "proj-1"`,
		`sysx:branch "main"`,
		`sysx:org "acme"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("graph lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "MetadataUsage") {
		t.Errorf("identity annotations must be consumed, not exported as metadata content:\n%s", text)
	}
	// Memberships derive from the effective id, so they inherit its stability.
	if !strings.Contains(text, "8f3a41d0_om") {
		t.Errorf("membership id does not derive from the annotated id:\n%s", text)
	}
}

func TestDerivedIDRoundTrips(t *testing.T) {
	t.Parallel()
	turtle := roundTripsExactly(t, `package P {
	part def Vehicle;
}
`)
	text := string(turtle)
	if !strings.Contains(text, `sysml:elementId "P__Vehicle"`) {
		t.Errorf("derived id is not the encoded qualified name:\n%s", text)
	}
	if strings.Contains(text, "declaredId") {
		t.Errorf("an unannotated element must not be marked declared:\n%s", text)
	}
}

func TestQuotedIdentityNameEscapesRoundTrip(t *testing.T) {
	t.Parallel()
	const src = `package P {
	part def 'a\'::b' {
		part x;
	}
	part def a;
}`
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	quotedDefinitionName := `P::'a\'::b'`
	childName := quotedDefinitionName + "::x"
	wanted := map[string]bool{
		quotedDefinitionName: true,
		childName:            true,
		"P::a":               true,
	}
	subjects := map[string]rdf.Term{}
	for _, subject := range graph.Subjects() {
		name, ok := graph.Lexical(subject, rdf.SysML+"qualifiedName")
		if !ok || !wanted[name] {
			continue
		}
		if _, duplicate := subjects[name]; duplicate {
			t.Errorf("qualified name %q identifies more than one subject", name)
		}
		subjects[name] = subject
	}
	if len(subjects) != len(wanted) {
		t.Fatalf("got qualified-name subjects %v, want %v:\n%s", subjects, wanted, turtle)
	}
	seenIRIs := map[string]bool{}
	for name, subject := range subjects {
		if seenIRIs[subject.Value] {
			t.Errorf("%q shares IRI %q with another element", name, subject.Value)
		}
		seenIRIs[subject.Value] = true
	}

	definition := subjects[quotedDefinitionName]
	child := subjects[childName]
	if owner, ok := graph.Object(child, rdf.SysML+"owner"); !ok || owner != definition {
		t.Errorf("x's owner is %v, want quoted definition %v", owner, definition)
	}
	membership, ok := graph.Object(child, rdf.SysML+"owningMembership")
	if !ok {
		t.Fatal("x has no owning membership")
	}
	if owner, ok := graph.Object(membership, rdf.SysML+"membershipOwningNamespace"); !ok || owner != definition {
		t.Errorf("x's membership owning namespace is %v, want quoted definition %v", owner, definition)
	}

	apiJSON, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to API JSON: %v", err)
	}
	var elements []struct {
		ID            string `json:"@id"`
		QualifiedName string `json:"qualifiedName"`
	}
	if err := json.Unmarshal(apiJSON, &elements); err != nil {
		t.Fatalf("decode API JSON: %v\n%s", err, apiJSON)
	}
	apiIDs := map[string]string{}
	for _, element := range elements {
		if !wanted[element.QualifiedName] {
			continue
		}
		if _, duplicate := apiIDs[element.QualifiedName]; duplicate {
			t.Errorf("API JSON repeats qualified name %q", element.QualifiedName)
		}
		apiIDs[element.QualifiedName] = element.ID
	}
	if len(apiIDs) != len(wanted) {
		t.Fatalf("API JSON has qualified names %v, want %v:\n%s", apiIDs, wanted, apiJSON)
	}
	seenIDs := map[string]bool{}
	for name, id := range apiIDs {
		if seenIDs[id] {
			t.Errorf("%q shares API @id %q with another element", name, id)
		}
		seenIDs[id] = true
	}

	stripped := withoutSourceText(t, turtle)
	back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read stripped turtle: %v\n%s", err, stripped)
	}
	backText := string(back)
	quotedDefinition := strings.Index(backText, `part def 'a\'::b'`)
	childFeature := strings.Index(backText, "part x;")
	plainDefinition := strings.Index(backText, "part def a;")
	if quotedDefinition < 0 || childFeature < quotedDefinition || plainDefinition < 0 || childFeature > plainDefinition {
		t.Fatalf("stripped read-back did not keep the escaped definition, its child, and sibling:\n%s", backText)
	}
	second, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("second hop to turtle: %v", err)
	}
	if got := withoutSourceText(t, second); !bytes.Equal(got, stripped) {
		t.Errorf("second stripped hop changed the graph:\n--- first ---\n%s--- second ---\n%s", stripped, got)
	}
}

// TestExplicitIDEqualToDerivedIDSurvives is the case explicitness exists for:
// the annotation equals the current encoding, and dropping it would turn the
// next rename into a delete plus create.
func TestExplicitIDEqualToDerivedIDSurvives(t *testing.T) {
	t.Parallel()
	turtle := roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def Vehicle {
		@IdentityMetadata::ElementId { id = "P__Vehicle"; }
	}
}
`)
	if !strings.Contains(string(turtle), `sysx:declaredId "true"^^xsd:boolean`) {
		t.Errorf("explicit id equal to the derived id lost its declaredness:\n%s", turtle)
	}
}

// TestRenameCorrelatesByID renames an annotated element between round trips:
// both graphs must address it by the same subject IRI.
func TestRenameCorrelatesByID(t *testing.T) {
	t.Parallel()
	before := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def Vehicle {
		@IdentityMetadata::ElementId { id = "8f3a41d0"; }
	}
}
`)
	after := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def Car {
		@IdentityMetadata::ElementId { id = "8f3a41d0"; }
	}
}
`)
	const subject = "<urn:sysmlv2:element:8f3a41d0>"
	if !strings.Contains(string(before), subject) || !strings.Contains(string(after), subject) {
		t.Errorf("rename did not correlate by id:\n--- before ---\n%s--- after ---\n%s", before, after)
	}
	if !strings.Contains(string(after), `sysml:qualifiedName "P::Car"`) {
		t.Errorf("renamed element lost its new name:\n%s", after)
	}
}

// TestAdversarialIDsClassifyByType covers annotated ids that look like the
// ids this mapping derives for memberships and expression nodes: suffix
// parsing would misclassify them, rdf:type must not.
func TestAdversarialIDsClassifyByType(t *testing.T) {
	t.Parallel()
	roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		@IdentityMetadata::ElementId { id = "foreign_om"; }
	}
	part def B {
		@IdentityMetadata::ElementId { id = "left_pright"; }
	}
}
`)
}

// TestOldGraphStillReads strips the identity triples this change added: a
// graph from before it must read exactly as it did.
func TestOldGraphStillReads(t *testing.T) {
	t.Parallel()
	src := `package P {
    part def Vehicle;
    part v : Vehicle;
}
`
	turtle := idTurtle(t, src)
	old := withoutTriples(t, withoutTriples(t, turtle, "sysml:elementId"), "sysx:declaredId")
	back, err := convert.Convert("m.ttl", old, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("old graph did not read: %v\n%s", err, old)
	}
	if want := src; string(back) != want {
		t.Errorf("old graph read differently:\n--- want ---\n%s--- got ---\n%s", want, back)
	}
}

func TestDanglingIDReferenceIsReported(t *testing.T) {
	t.Parallel()
	turtle := `@prefix rdf: <http://www.w3.org/1999/02/22-rdf-syntax-ns#> .
@prefix sysml: <https://www.omg.org/spec/SysML#> .
@prefix elmt: <urn:sysmlv2:element:> .

elmt:P
    a sysml:Package ;
    sysml:qualifiedName "P" ;
    sysml:elementId "P" ;
    sysml:annotatedElement <urn:sysmlv2:element:missing> .
`
	_, err := convert.Convert("m.ttl", []byte(turtle), convert.FormatTurtle, convert.FormatSysML)
	if err == nil {
		t.Fatal("a dangling id reference was not reported")
	}
	if !strings.Contains(err.Error(), `no element with id "missing"`) {
		t.Errorf("dangling reference reported without naming the missing id: %v", err)
	}
}

// TestMixedScopeQualifiesIRIs converts a workspace holding two project scopes:
// each scope's elements are qualified by its provenance, so ids repeated
// across scopes stay distinct subjects.
func TestMixedScopeQualifiesIRIs(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; org = "acme"; }
	part def A {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
}
package Q {
	@IdentityMetadata::ProjectRef { projectId = "proj-2"; org = "acme"; }
	part def B {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
}
`)
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"urn:sysmlv2:element:acme.proj-1:shared",
		"urn:sysmlv2:element:acme.proj-2:shared",
	} {
		if got := rdf.LocalName(graph.Type(rdf.IRI(want))); got != "PartDefinition" {
			t.Errorf("scoped subject <%s> typed %q, want PartDefinition:\n%s", want, got, turtle)
		}
	}
}

// TestMixedScopeCollisionIsRefused puts two scopes of one project in one
// document with one id: their IRIs coincide, and merging two elements into
// one subject must be refused rather than silent.
func TestMixedScopeCollisionIsRefused(t *testing.T) {
	t.Parallel()
	_, err := convert.Convert("m.sysml", []byte(`package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; branch = "a"; }
	part def A {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
}
package Q {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; branch = "b"; }
	part def B {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
}
package R {
	@IdentityMetadata::ProjectRef { projectId = "proj-2"; }
}
`), convert.FormatSysML, convert.FormatTurtle)
	if err == nil {
		t.Fatal("two elements landing on one IRI were not refused")
	}
	if !strings.Contains(err.Error(), "lands on the same IRI") {
		t.Errorf("collision reported for the wrong reason: %v", err)
	}
}

// TestExpressionNodesInheritAnnotatedID checks that a value expression under
// an annotated element derives its node ids from the annotated id.
func TestExpressionNodesInheritAnnotatedID(t *testing.T) {
	t.Parallel()
	turtle := roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		attribute mass = 2 + 3 {
			@IdentityMetadata::ElementId { id = "stable-mass"; }
		}
	}
}
`)
	if !strings.Contains(string(turtle), "expr:stable-mass_pvalue") {
		t.Errorf("expression node id does not derive from the annotated owner id:\n%s", turtle)
	}
	// The structural half must survive without the verbatim text.
	stripped := withoutTriples(t, turtle, "sysx:sourceText")
	if _, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML); err != nil {
		t.Errorf("stripped graph did not read: %v", err)
	}
}

// TestUnevaluatedElementIDIsRefused rejects an annotation whose id the graph
// could not carry back, rather than silently dropping it.
func TestUnevaluatedElementIDIsRefused(t *testing.T) {
	t.Parallel()
	_, err := convert.Convert("m.sysml", []byte(`package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	attribute origin = "el-";
	part def A {
		@IdentityMetadata::ElementId { id = origin; }
	}
}
`), convert.FormatSysML, convert.FormatTurtle)
	if err == nil {
		t.Fatal("a non-constant ElementId was not refused")
	}
	if !strings.Contains(err.Error(), "ElementId annotation on P::A") {
		t.Errorf("refusal does not name the annotation: %v", err)
	}
}

// TestScopedGraphReadsBack reads a mixed-scope graph back to notation: the
// references resolve by id even though the IRIs carry scope qualifiers.
func TestScopedGraphReadsBack(t *testing.T) {
	t.Parallel()
	roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; org = "acme"; }
	part def A {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
	part a : A;
}
package Q {
	@IdentityMetadata::ProjectRef { projectId = "proj-2"; org = "acme"; }
	part def B {
		@IdentityMetadata::ElementId { id = "shared"; }
	}
}
`)
}

// TestElementIDDiffersWithoutDeclaredID re-materializes the annotation when a
// graph states an id differing from the name's encoding but omits declaredId,
// as a foreign writer may.
func TestElementIDDiffersWithoutDeclaredID(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		@IdentityMetadata::ElementId { id = "foreign-id"; }
	}
}
`)
	back := toNotation(t, withoutTriples(t, turtle, "sysx:declaredId"))
	if !strings.Contains(back, `@IdentityMetadata::ElementId { id = "foreign-id"; }`) {
		t.Errorf("differing id was not re-materialized without declaredId:\n%s", back)
	}
}

// TestUserElementWithLibraryIDKeepsItWithoutDeclaredID checks a foreign graph's
// user element that happens to carry a library uuid — Real's, or the one of
// Real's owning membership — keeps it as an annotation: the id is the norm's
// only on the library element it names.
func TestUserElementWithLibraryIDKeepsItWithoutDeclaredID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{
		"14c0aa22-5489-59b5-b438-ded26e83ba31", // ScalarValues::Real
		"ab72a695-5fe9-58a3-9d48-9e9a8711862d", // ScalarValues::Real's owning membership
	} {
		turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		@IdentityMetadata::ElementId { id = "`+id+`"; }
	}
}
`)
		back := toNotation(t, withoutTriples(t, turtle, "sysx:declaredId"))
		if !strings.Contains(back, `@IdentityMetadata::ElementId { id = "`+id+`"; }`) {
			t.Errorf("library uuid %s on P::A was not re-materialized without declaredId:\n%s", id, back)
		}
	}
}

// TestQualifiedNameKeyedGraphStillLinks locks the reader's identity key: a
// graph whose reference IRIs match only by element id, not byte-for-byte by
// IRI, still resolves.
func TestQualifiedNameKeyedGraphStillLinks(t *testing.T) {
	t.Parallel()
	turtle := `@prefix rdf: <http://www.w3.org/1999/02/22-rdf-syntax-ns#> .
@prefix sysml: <https://www.omg.org/spec/SysML#> .

<urn:sysmlv2:element:P>
    a sysml:Package ;
    sysml:qualifiedName "P" ;
    sysml:elementId "P" .

<urn:example:other-base:stable-a>
    a sysml:PartDefinition ;
    sysml:qualifiedName "P::A" ;
    sysml:elementId "stable-a" ;
    sysml:owningNamespace <urn:sysmlv2:element:P> ;
    sysml:declaredName "A" .
`
	back, err := convert.Convert("m.ttl", []byte(turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("graph with foreign IRI base did not read: %v", err)
	}
	if !strings.Contains(string(back), `@IdentityMetadata::ElementId { id = "stable-a"; }`) {
		t.Errorf("annotated id was not re-materialized:\n%s", back)
	}
}

// TestUnnamedElementKeepsAnnotatedID checks an unnamed declaration's
// annotated identity survives export: the table names it by symbol while the
// encoder positions it, and the two must still join.
func TestUnnamedElementKeepsAnnotatedID(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A;
	part {
		@IdentityMetadata::ElementId { id = "anon-id"; }
	}
}
`)
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	subject := rdf.IRI("urn:sysmlv2:element:anon-id")
	if got := rdf.LocalName(graph.Type(subject)); got != "PartUsage" {
		t.Fatalf("subject anon-id typed %q, want PartUsage", got)
	}
	back := toNotation(t, turtle)
	if !strings.Contains(back, `@IdentityMetadata::ElementId { id = "anon-id"; }`) {
		t.Errorf("unnamed element's annotated id was not re-materialized:\n%s", back)
	}
	second, err := convert.Convert("m.sysml", []byte(back), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("second hop to turtle: %v", err)
	}
	if string(second) != string(turtle) {
		t.Errorf("second hop is not idempotent:\n--- first ---\n%s--- second ---\n%s", turtle, second)
	}
}

// TestAnnotatedUnnamedSuccessionEndRoundTrips checks the positional source of a state body's `then` (a TransitionUsage)
// bound to an unnamed annotated member points at the member's declared identity, so the link does not dangle when read back.
func TestAnnotatedUnnamedSuccessionEndRoundTrips(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	state def S;
	state def M {
		state : S {
			@IdentityMetadata::ElementId { id = "entry-id"; }
		}
		then s1;
		state s1 : S;
	}
}
`)
	if !strings.Contains(string(turtle), "sysml:source elmt:entry-id") {
		t.Errorf("the transition's positional source does not point at the declared id:\n%s", turtle)
	}
	back := toNotation(t, turtle)
	if !strings.Contains(back, "then s1;") {
		t.Fatalf("the succession beside the annotated unnamed entry should come back:\n%s", back)
	}
	if !strings.Contains(back, `@IdentityMetadata::ElementId { id = "entry-id"; }`) {
		t.Errorf("the unnamed end's annotated id was not re-materialized:\n%s", back)
	}
}

// TestAboutFormElementIDRoundTrips checks an `about`-form ElementId is consumed into identity like an inline one, and
// that the notation built from the graph alone states it `about` the element again, which keeps no body.
func TestAboutFormElementIDRoundTrips(t *testing.T) {
	t.Parallel()
	src := `package P {
    @IdentityMetadata::ProjectRef { projectId = "proj-1"; }
    part def A;
    metadata : IdentityMetadata::ElementId about A { id = "stable-a"; }
}
`
	turtle := idTurtle(t, src)
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	subject := rdf.IRI("urn:sysmlv2:element:stable-a")
	if got := rdf.LocalName(graph.Type(subject)); got != "PartDefinition" {
		t.Fatalf("subject stable-a typed %q, want PartDefinition", got)
	}
	if back := toNotation(t, turtle); back != src {
		t.Errorf("the about-form annotation did not come back as written:\n%s", back)
	}
	structural := func(turtle []byte) []byte {
		return withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
	}
	back := toNotation(t, structural(turtle))
	for _, want := range []string{"part def A;\n", `metadata : IdentityMetadata::ElementId about A { id = "stable-a"; }`} {
		if !strings.Contains(back, want) {
			t.Errorf("the notation written from the graph does not hold %q:\n%s", want, back)
		}
	}
	// The element keeps the body it was declared with, none, so the second hop gives the first graph.
	second, err := convert.Convert("m.sysml", []byte(back), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("second hop to turtle: %v", err)
	}
	if got, want := string(structural(second)), string(structural(turtle)); got != want {
		t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(want, got))
	}
}

// TestDeclaredIDCollidingWithMembershipIsRefused declares an id equal to the
// membership id minted for another element: both live in the element
// namespace, and merging them would corrupt the graph.
func TestDeclaredIDCollidingWithMembershipIsRefused(t *testing.T) {
	t.Parallel()
	_, err := convert.Convert("m.sysml", []byte(`package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		@IdentityMetadata::ElementId { id = "stable"; }
	}
	part def B {
		@IdentityMetadata::ElementId { id = "stable_om"; }
	}
}
`), convert.FormatSysML, convert.FormatTurtle)
	if err == nil {
		t.Fatal("an id landing on a membership IRI was not refused")
	}
	if !strings.Contains(err.Error(), "lands on the same IRI") {
		t.Errorf("collision reported for the wrong reason: %v", err)
	}
}

// TestDeclaredIDLikeExpressionNodeStaysDisjoint declares an id spelled like
// another element's expression-node id: expression nodes live in their own
// namespace, so both round-trip without merging.
func TestDeclaredIDLikeExpressionNodeStaysDisjoint(t *testing.T) {
	t.Parallel()
	turtle := roundTripsExactly(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	attribute a = 1 {
		@IdentityMetadata::ElementId { id = "stable"; }
	}
	part def B {
		@IdentityMetadata::ElementId { id = "stable_pvalue"; }
	}
}
`)
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	if got := rdf.LocalName(graph.Type(rdf.IRI("urn:sysmlv2:element:stable_pvalue"))); got != "PartDefinition" {
		t.Errorf("element stable_pvalue typed %q, want PartDefinition", got)
	}
	if rdf.LocalName(graph.Type(rdf.IRI("urn:opensysml:expr:stable_pvalue"))) == "PartDefinition" {
		t.Error("expression node merged with the element sharing its spelling")
	}
}

// TestMembershipIDsAreDisjointFromAdversarialElements checks the graph a
// foreign-looking id produces still separates the element from the membership
// minted for it.
func TestMembershipIDsAreDisjointFromAdversarialElements(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
	part def A {
		@IdentityMetadata::ElementId { id = "foreign_om"; }
	}
}
`)
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	subject := rdf.IRI("urn:sysmlv2:element:foreign_om")
	if got := rdf.LocalName(graph.Type(subject)); got != "PartDefinition" {
		t.Errorf("element with id foreign_om typed %q, want PartDefinition", got)
	}
	membership := rdf.IRI("urn:sysmlv2:element:foreign_om_om")
	if got := rdf.LocalName(graph.Type(membership)); got != "OwningMembership" {
		t.Errorf("membership of foreign_om typed %q, want OwningMembership", got)
	}
}

// TestLibraryElementsCarryNormativeIDs pins the ids the norm fixes: a bundled
// library file converts to the UUIDs the pilot assigns its elements and their
// owning memberships, states them as implied rather than declared, and so does
// an edited copy still rooted at the library's package; a user package that
// only reuses the library's name keeps encoded ids.
func TestLibraryElementsCarryNormativeIDs(t *testing.T) {
	t.Parallel()
	const name = "Kernel Libraries/Kernel Data Type Library/ScalarValues.kerml"
	src, err := libs.EmbeddedSource().Read(name)
	if err != nil {
		t.Fatal(err)
	}
	turtle, err := convert.Convert(name, src, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	text := string(turtle)
	for _, want := range []string{
		"<urn:sysmlv2:element:40bb440c-5036-58e1-8675-5afccb8b8f1d>",
		`sysml:elementId "40bb440c-5036-58e1-8675-5afccb8b8f1d"`,
		"<urn:sysmlv2:element:14c0aa22-5489-59b5-b438-ded26e83ba31>",
		`sysml:elementId "14c0aa22-5489-59b5-b438-ded26e83ba31"`,
		"elmt:ab72a695-5fe9-58a3-9d48-9e9a8711862d",
		`sysml:elementId "ab72a695-5fe9-58a3-9d48-9e9a8711862d"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("graph lacks %q", want)
		}
	}
	for _, reject := range []string{"declaredId", "ScalarValues__Real"} {
		if strings.Contains(text, reject) {
			t.Errorf("graph states %q, which the norm's ids leave no place for", reject)
		}
	}
	// The library file comes back as written, so a second hop states the same ids.
	back := toNotation(t, turtle)
	if back != string(src) {
		t.Errorf("the library file did not come back as written:\n%s", back)
	}
	second, err := convert.Convert(name, []byte(back), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("second hop to turtle: %v", err)
	}
	if string(second) != text {
		t.Errorf("second hop is not idempotent:\n%s", second)
	}
	// Read back from the mapping alone, the notation is not the library file,
	// so it has to state the ids the library text would have implied.
	keepsIDsWithoutSourceText(t, name, turtle)
	edited := append([]byte("// a copy of the library\n"), src...)
	turtle, err = convert.Convert("copy.kerml", edited, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("edited copy to turtle: %v", err)
	}
	if got := string(withoutSourceText(t, turtle)); got != string(withoutSourceText(t, []byte(text))) {
		t.Errorf("an edited copy rooted at the library's package is the library, yet its graph differs:\n%s", got)
	}
	user, err := convert.Convert("user.kerml", []byte("package ScalarValues {\n\tdatatype Real;\n}\n"), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("user package to turtle: %v", err)
	}
	if text := string(user); !strings.Contains(text, "elmt:ScalarValues__Real") ||
		strings.Contains(text, "14c0aa22-5489-59b5-b438-ded26e83ba31") {
		t.Errorf("a user package reusing the library's name is not the library, so its ids are encoded names:\n%s", text)
	}
	// The library's exact bytes parsed as the other language are a user file: the
	// digest matches, but the text was not read in the library document's grammar.
	other, err := convert.Convert("copy.sysml", src, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("copy in the other language to turtle: %v", err)
	}
	if text := string(other); !strings.Contains(text, "elmt:ScalarValues__Real") ||
		strings.Contains(text, "14c0aa22-5489-59b5-b438-ded26e83ba31") {
		t.Errorf("the library's bytes in the other language are not the library, so its ids are encoded names:\n%s", text)
	}
}

// A transition is written whole by the behavioral mapping, so its identity
// annotations go in the body after `then`. The library's one named transition,
// Actions::AcceptAction::aState::aTransition, keeps its normative id that way
// in a graph without source text: here a graph of that shape whose transition
// carries the id the library file gives it.
func TestBehavioralLibraryMemberKeepsNormativeIDWithoutSourceText(t *testing.T) {
	t.Parallel()
	const qname = "Actions::AcceptAction::aState::aTransition"
	want := identity.ElementID(identity.SysML, qname)
	turtle := idTurtle(t, `package Actions {
	action def AcceptAction {
		state aState {
			state s1;
			state s2;
			transition aTransition first s1 then s2;
		}
	}
}
`)
	// Its succession and their ends are identified from the transition's id, so
	// the graph states them from the normative one too.
	encoded := rdf.EncodeElementID(qname)
	stale := strings.ReplaceAll(string(turtle), encoded, want)
	if stale == string(turtle) {
		t.Fatalf("the transition's id is not where expected:\n%s", turtle)
	}
	back := toNotation(t, withoutSourceText(t, []byte(stale)))
	if !strings.Contains(back, `@IdentityMetadata::ElementId { id = "`+want+`"; }`) {
		t.Errorf("the transition's normative id was not written into its body:\n%s", back)
	}
	keepsIDsWithoutSourceText(t, "Actions.sysml", []byte(stale))
}

// A user transition's declared id is written into its body too, and a form
// with no body of its own to hold the annotation is refused rather than written
// under a new id.
func TestBehavioralDeclaredIDsWithoutSourceText(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, `package P {
	state def S {
		state a;
		state b;
		transition t first a then b {
			@IdentityMetadata::ElementId { id = "t-id"; }
		}
	}
}
`)
	back := toNotation(t, withoutSourceText(t, turtle))
	if !strings.Contains(back, `then b {`) || !strings.Contains(back, `@IdentityMetadata::ElementId { id = "t-id"; }`) {
		t.Errorf("the transition's declared id was not written into its body:\n%s", back)
	}
	keepsIDsWithoutSourceText(t, "m.sysml", turtle)

	turtle = idTurtle(t, `package P {
	action def A {
		while true {
			action x;
		}
	}
}
`)
	loop := strings.Replace(string(turtle), `sysml:elementId "P__A___400" ;`, `sysml:elementId "loop-id" ;`, 1)
	if loop == string(turtle) {
		t.Fatalf("the loop's id is not where expected:\n%s", turtle)
	}
	_, err := convert.Convert("m.ttl", withoutSourceText(t, []byte(loop)), convert.FormatTurtle, convert.FormatSysML)
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) || !strings.Contains(unsupported.What, "the loop") {
		t.Fatalf("a loop with a foreign id was not refused: %v", err)
	}
}

// keepsIDsWithoutSourceText asserts a graph stripped of its source text comes
// back as notation whose own conversion, read as a file of the same grammar
// that is not the library's, states every element's id again.
func keepsIDsWithoutSourceText(t *testing.T, name string, turtle []byte) {
	t.Helper()
	back := toNotation(t, withoutSourceText(t, turtle))
	again, err := convert.Convert("copy"+filepath.Ext(name), []byte(back), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("rebuilt notation to turtle: %v\n%s", err, back)
	}
	want, got := elementIDs(t, turtle), elementIDs(t, again)
	for qname, id := range want {
		if got[qname] != id {
			t.Errorf("%s: id %q came back as %q", qname, id, got[qname])
		}
	}
	if t.Failed() {
		t.Logf("rebuilt notation:\n%s", back)
	}
}

// elementIDs maps each named subject's qualified name to its element id.
func elementIDs(t *testing.T, turtle []byte) map[string]string {
	t.Helper()
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	out := map[string]string{}
	for _, subject := range graph.Subjects() {
		qname, ok := graph.Object(subject, rdf.SysML+"qualifiedName")
		if !ok {
			continue
		}
		id, _ := graph.Object(subject, rdf.SysML+"elementId")
		out[qname.Value] = id.Value
	}
	return out
}

// A library uuid is the norm's only on the subject named as the library element
// is: by its effective name, which the encoder writes a member named by its
// naming feature under too, never by a position.
func TestNormativeSubjectNamesTheLibraryElementExactly(t *testing.T) {
	t.Parallel()
	const (
		realID         = "14c0aa22-5489-59b5-b438-ded26e83ba31" // ScalarValues::Real
		realMembership = "ab72a695-5fe9-58a3-9d48-9e9a8711862d"
		edges          = "1c6076b4-48fa-5c5f-81f2-7c850aee33b1" // ShapeItems::Polyhedron::edges, named by its redefinition
		pyramidEdges   = "6749b419-719a-51d9-8e13-d993bb953e80" // ShapeItems::RectangularPyramid::base::edges
	)
	cases := []struct {
		id, qname string
		want      bool
	}{
		{realID, "ScalarValues::Real", true},
		{realMembership, "", true},
		{realMembership, "P::A", false},
		{realMembership, "ScalarValues::Real", false},
		{realID, "P::A", false},
		{realID, "", false},
		{realID, "ScalarValues::@7", false},
		{realID, "ScalarValues::@8", false},
		{rdf.EncodeElementID("ScalarValues::Real"), "ScalarValues::Real", false},
		{edges, "ShapeItems::Polyhedron::@3", false},
		{edges, "ShapeItems::Polyhedron::edges", true},
		{edges, "ShapeItems::Polyhedron::@2", false},
		{edges, "ShapeItems::Polyhedron::@4", false},
		{edges, "P::Polyhedron::@3", false},
		{pyramidEdges, "ShapeItems::RectangularPyramid::@3::@0", false},
		{pyramidEdges, "ShapeItems::RectangularPyramid::base::edges", true},
		{pyramidEdges, "ShapeItems::RectangularPyramid::@1::@3", false},
		{pyramidEdges, "ShapeItems::RectangularPyramid::@3::@1", false},
		{pyramidEdges, "ShapeItems::RectangularPyramid::base::@0", false},
	}
	for _, c := range cases {
		if got := export.NormativeSubject(c.id, c.qname); got != c.want {
			t.Errorf("NormativeSubject(%s, %q) = %v, want %v", c.id, c.qname, got, c.want)
		}
	}
}

// An unnamed library member's minted id is the library's on the subject written
// as the encoder writes it — at its position under its owner — and its owning
// membership's id names nothing; a return parameter named by the result it
// redefines is catalogued under that name (KerML 8.3.3.3), so no positional id
// is it; another position, another owner's member or a named element is not it.
func TestNormativeSubjectPlacesAnonymousLibraryMembers(t *testing.T) {
	t.Parallel()
	base := libs.SharedBase()
	catalog := identity.LibraryCatalogWithOpenSysML(base)
	part, _ := catalog.ElementNamed("Parts::Part")
	deg, _ := catalog.ElementNamed("TrigFunctions::deg")
	at, _ := catalog.ElementNamed("BaseFunctions::@")
	if part == nil || deg == nil || at == nil {
		t.Fatal("Parts::Part, TrigFunctions::deg or BaseFunctions::@ is not catalogued")
	}
	documentation := identity.AnonymousMemberID(part.ID, "Documentation", 0)
	membership := identity.AnonymousMemberOwningMembershipID(part.ID, "Documentation", 0)
	degResult, _ := catalog.ElementNamed("TrigFunctions::deg::result")
	atResult, _ := catalog.ElementNamed("BaseFunctions::@::result")
	if degResult == nil || atResult == nil {
		t.Fatal("the returns of TrigFunctions::deg and BaseFunctions::@ are not catalogued under result")
	}
	result := degResult.ID
	quotedOwner := atResult.ID
	positional := identity.AnonymousMemberID(deg.ID, "Feature", 0)
	cases := []struct {
		id, qname string
		want      bool
	}{
		{documentation, "", true},
		{documentation, "Parts::Part::@0", true},
		{documentation, "Parts::Part::@7", false},
		{documentation, "Parts::Part", false},
		{documentation, "Parts::Part::ownedPorts", false},
		{documentation, "Items::Item::@0", false},
		{documentation, "P::Part::@0", false},
		{membership, "", true},
		{membership, "Parts::Part::@0", false},
		{result, "TrigFunctions::deg::result", true},
		{result, "TrigFunctions::deg::@2", false},
		{result, "TrigFunctions::deg::theta_rad", false},
		{positional, "TrigFunctions::deg::result", false},
		{positional, "TrigFunctions::deg::@0", false},
		{quotedOwner, "BaseFunctions::'@'::result", true},
		{quotedOwner, "BaseFunctions::'@'::@0", false},
	}
	for _, c := range cases {
		if got := export.NormativeSubject(c.id, c.qname); got != c.want {
			t.Errorf("NormativeSubject(%s, %q) = %v, want %v", c.id, c.qname, got, c.want)
		}
	}
}

// A redefining feature without a name of its own takes the redefined one, so
// the norm fixes an id for it and the graph names it so (sysml:name, no
// declaredName). Neither side may mistake that id for a declared one.
func TestEffectivelyNamedLibraryMemberCarriesNormativeID(t *testing.T) {
	t.Parallel()
	const name = "Domain Libraries/Geometry/ShapeItems.sysml"
	src, err := libs.EmbeddedSource().Read(name)
	if err != nil {
		t.Fatal(err)
	}
	turtle, err := convert.Convert(name, src, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	// ShapeItems::Polyhedron::edges under the SysML prefix.
	const edges = "1c6076b4-48fa-5c5f-81f2-7c850aee33b1"
	subject := rdf.ElementIRIForID(edges)
	if got, _ := graph.Object(subject, rdf.SysML+"qualifiedName"); got != rdf.String("ShapeItems::Polyhedron::edges") {
		t.Fatalf("the redefining item is named %v in the graph", got)
	}
	if got, _ := graph.Object(subject, rdf.SysML+"name"); got != rdf.String("edges") {
		t.Fatalf("the redefining item's effective name is %v in the graph", got)
	}
	if graph.HasProperty(subject, rdf.SysML+"declaredName") {
		t.Errorf("the effective name is stated as declared")
	}
	if graph.HasProperty(subject, rdf.OpenSysML+"declaredId") {
		t.Errorf("the norm's id is stated as declared")
	}
	keepsIDsWithoutSourceText(t, name, turtle)
}

// A copy of a library file that is not its bytes — respaced, or stating the
// ids the norm fixes — is still rooted at the library's package, so it is the
// library, under its own name or the library file's: its graph is the bundled
// file's but for the source text, with the norm's element and owning-membership
// ids, none of them declared, and the names it inherits resolved to the copy's
// own declarations.
func TestLibraryCopiesConvertAsTheLibrary(t *testing.T) {
	t.Parallel()
	const name = "Kernel Libraries/Kernel Semantic Library/Occurrences.kerml"
	src, err := libs.EmbeddedSource().Read(name)
	if err != nil {
		t.Fatal(err)
	}
	turtle, err := convert.Convert(name, src, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	want := withoutSourceText(t, turtle)
	const head = "standard library package Occurrences {\r\n"
	if !strings.HasPrefix(string(src), head) {
		t.Fatalf("the library file does not open with %q", head)
	}
	annotation := "\t@IdentityMetadata::ElementId { id = \"" + identity.ElementID(identity.KerML, "Occurrences") + "\"; }\r\n"
	for _, tc := range []struct{ name, text string }{
		{"respaced", strings.Replace(string(src), head, head+"\r\n", 1)},
		{"annotated", strings.Replace(string(src), head, head+annotation, 1)},
	} {
		for _, as := range []string{"copy.kerml", name} {
			got, err := convert.Convert(as, []byte(tc.text), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("%s copy as %s to turtle: %v", tc.name, as, err)
			}
			if stripped := withoutSourceText(t, got); string(stripped) != string(want) {
				t.Errorf("the %s copy's graph, as %s, differs from the library's:\n%s", tc.name, as, firstLineDifference(want, stripped))
			}
		}
	}
	graph, err := rdf.ParseTurtle(want)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	life := rdf.ElementIRIForID(identity.ElementID(identity.KerML, "Occurrences::Occurrence::portionOfLife"))
	portionOf := rdf.ElementIRIForID(identity.ElementID(identity.KerML, "Occurrences::Occurrence::portionOf"))
	if got, _ := graph.Object(life, rdf.SysML+"subsets"); got != portionOf {
		t.Errorf("portionOfLife subsets %v, want the id of portionOf", got)
	}
	membership := rdf.ElementIRIForID(identity.OwningMembershipID(identity.KerML, "Occurrences::Occurrence::portionOfLife"))
	if got, _ := graph.Object(life, rdf.SysML+"owningMembership"); got != membership {
		t.Errorf("portionOfLife's owning membership is %v, want the norm's", got)
	}
	if graph.HasProperty(life, rdf.OpenSysML+"declaredId") {
		t.Errorf("the norm's id is stated as declared")
	}

	// A root known only by its short name is registered under it, so it is the library too.
	short := strings.Replace(string(src), head, "standard library package <Occurrences> {\r\n", 1)
	got, err := convert.Convert("copy.kerml", []byte(short), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("short-name copy to turtle: %v", err)
	}
	if graph, err = rdf.ParseTurtle(got); err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	if got, _ := graph.Object(life, rdf.SysML+"subsets"); got != portionOf {
		t.Errorf("in the short-name copy portionOfLife subsets %v, want the id of portionOf", got)
	}
	if got, _ := graph.Object(life, rdf.SysML+"owningMembership"); got != membership {
		t.Errorf("in the short-name copy portionOfLife's owning membership is %v, want the norm's", got)
	}
	if graph.HasProperty(life, rdf.OpenSysML+"declaredId") {
		t.Errorf("in the short-name copy the norm's id is stated as declared")
	}
}

// A user package is not the library it takes its name from: a bare `package
// Actions` keeps encoded ids and gains none of the library's members, and an
// element stating a catalogued uuid under another qualified name keeps that
// declared id while its members' ids stay its own.
func TestUserPackagesUnderLibraryNamesKeepTheirOwnIdentity(t *testing.T) {
	t.Parallel()
	turtle := idTurtle(t, "package Actions {\n\tpart def X;\n}\n")
	text := string(turtle)
	for _, want := range []string{
		`sysml:elementId "Actions"`,
		`sysml:elementId "Actions__X"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("graph lacks %q:\n%s", want, text)
		}
	}
	for _, reject := range []string{
		identity.ElementID(identity.SysML, "Actions"),
		"Actions::Action",
	} {
		if strings.Contains(text, reject) {
			t.Errorf("a user package named Actions is read as the library, stating %q:\n%s", reject, text)
		}
	}
	scalarValues := identity.ElementID(identity.KerML, "ScalarValues")
	turtle = idTurtle(t, "package Mine {\n\t@IdentityMetadata::ElementId { id = \""+scalarValues+"\"; }\n\tdatatype Real;\n}\n")
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	mine := rdf.ElementIRIForID(scalarValues)
	if got, _ := graph.Object(mine, rdf.SysML+"qualifiedName"); got != rdf.String("Mine") {
		t.Fatalf("the declared id names %v, want Mine", got)
	}
	if !graph.HasProperty(mine, rdf.OpenSysML+"declaredId") {
		t.Errorf("a catalogued uuid under another name is declared, yet the graph states no sysx:declaredId")
	}
	if text := string(turtle); !strings.Contains(text, `sysml:elementId "Mine__Real"`) ||
		strings.Contains(text, identity.ElementID(identity.KerML, "ScalarValues::Real")) {
		t.Errorf("Mine::Real took the library's id:\n%s", text)
	}
}
