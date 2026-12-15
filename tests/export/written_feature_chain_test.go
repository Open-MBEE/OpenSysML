package export_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

const writtenChains = `package P {
    part def M {
        attribute m : ScalarValues::Integer;
    }
    part def N {
        part n : M;
    }
    part def C {
        part c : N;
    }
    part d : C;
    attribute one = d.c;
    attribute two = d.c.n;
    attribute sum = d.c.n.m + (d.c).n.m;
    action a {
        assign d.c.n.m := d.c.n.m + 1;
    }
}
`

// writtenChainShape is one FeatureChainExpression as the element form states it: what it is
// applied to, and the features its target chains (one name for a target that is no chain).
type writtenChainShape struct {
	source      string
	links       []string
	membership  string
	specializes []string
}

// writtenChainShapes reads every FeatureChainExpression of an api-json document, keyed by the
// nearest named owner, in document order.
func writtenChainShapes(t *testing.T, document []byte) map[string][]writtenChainShape {
	t.Helper()
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("the api-json document does not parse: %v", err)
	}
	byID := elementsByID(elements)
	name := func(id string) string {
		el := byID[id]
		if qualified, _ := el["qualifiedName"].(string); qualified != "" {
			return qualified
		}
		kind, _ := el["@type"].(string)
		return "<" + kind + ">"
	}
	out := map[string][]writtenChainShape{}
	for _, el := range elements {
		if el["@type"] != "FeatureChainExpression" {
			continue
		}
		var shape writtenChainShape
		arguments := refIDs(el["argument"])
		if len(arguments) != 1 {
			t.Fatalf("%v: %d arguments, want 1", el["@id"], len(arguments))
		}
		shape.source = name(arguments[0])
		if referent := refID(byID[arguments[0]]["referent"]); referent != "" {
			shape.source = name(referent)
		}
		target := byID[refID(el["targetFeature"])]
		if target == nil {
			t.Fatalf("%v states no targetFeature element", el["@id"])
		}
		for _, id := range refIDs(el["ownedRelationship"]) {
			membership := byID[id]
			if refID(membership["memberElement"]) == target["@id"] {
				shape.membership, _ = membership["@type"].(string)
			}
		}
		if chained := refIDs(target["chainingFeature"]); len(chained) > 0 {
			if target["@type"] != "Feature" || refID(target["owner"]) != el["@id"] {
				t.Errorf("%v: the chain is a %v owned by %v, want a Feature the expression owns", el["@id"], target["@type"], refID(target["owner"]))
			}
			for i, chaining := range featureChainingsOf(t, byID, target) {
				if got := refID(chaining["chainingFeature"]); i >= len(chained) || got != chained[i] {
					t.Errorf("%v: FeatureChaining %d names %s, chainingFeature %v", el["@id"], i, name(got), chained)
				}
			}
			for _, id := range chained {
				shape.links = append(shape.links, name(id))
			}
			for _, id := range refIDs(target["ownedSpecialization"]) {
				shape.specializes = append(shape.specializes, name(refID(byID[id]["general"])))
			}
		} else {
			shape.links = []string{name(target["@id"].(string))}
		}
		owner := el
		for owner != nil {
			if qualified, _ := owner["qualifiedName"].(string); qualified != "" {
				break
			}
			owner = byID[refID(owner["owner"])]
		}
		key, _ := owner["qualifiedName"].(string)
		out[key] = append(out[key], shape)
	}
	return out
}

func (s writtenChainShape) String() string {
	text := s.source + " . " + strings.Join(s.links, ", ") + " through " + s.membership
	if len(s.specializes) > 0 {
		text += " specializing " + strings.Join(s.specializes, ", ")
	}
	return text
}

// KerML 8.2.5.8.2: `d.c.n` is one FeatureChainExpression on `d` owning one Feature chaining c and n;
// only `(d.c).n` applies a chain to a chain. An assignment's value has the same shape.
func TestAPIJSONWrittenFeatureChainIsOneExpression(t *testing.T) {
	t.Parallel()
	document, err := convert.Convert("chains.sysml", []byte(writtenChains), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	got := writtenChainShapes(t, document)
	want := map[string][]string{
		"P::one": {"P::d . P::C::c through Membership"},
		"P::two": {"P::d . P::C::c, P::N::n through OwningMembership"},
		"P::sum": {
			"P::d . P::C::c, P::N::n, P::M::m through OwningMembership",
			"<FeatureChainExpression> . P::N::n, P::M::m through OwningMembership",
			"P::d . P::C::c through Membership",
		},
		"P::a": {"P::d . P::C::c, P::N::n, P::M::m through OwningMembership"},
	}
	for owner, shapes := range want {
		var texts []string
		for _, shape := range got[owner] {
			texts = append(texts, shape.String())
		}
		if strings.Join(texts, "\n") != strings.Join(shapes, "\n") {
			t.Errorf("%s:\n--- got ---\n%s\n--- want ---\n%s", owner, strings.Join(texts, "\n"), strings.Join(shapes, "\n"))
		}
	}
	if len(got) != len(want) {
		t.Errorf("chain expressions under %d owners, want %d", len(got), len(want))
	}
}

// SysML 8.2.2.17.5: the assignment owns the chain of its written target as one Feature, beside
// the one chain expression of its value, and its target parameter is bound to `d`.
func TestAPIJSONAssignmentTargetChainBesideWrittenChain(t *testing.T) {
	t.Parallel()
	document, err := convert.Convert("chains.sysml", []byte(writtenChains), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("the api-json document does not parse: %v", err)
	}
	byID := elementsByID(elements)
	var targets int
	for _, chain := range chainFeatures(elements) {
		assignment := byID[refID(chain["owner"])]
		if assignment["@type"] != "AssignmentActionUsage" {
			continue
		}
		targets++
		var links []string
		for _, id := range refIDs(chain["chainingFeature"]) {
			links = append(links, byID[id]["qualifiedName"].(string))
		}
		if got := strings.Join(links, ", "); chain["@type"] != "Feature" || got != "P::C::c, P::N::n, P::M::m" {
			t.Errorf("the assignment owns a %v chaining %s, want a Feature chaining c, n, m", chain["@type"], got)
		}
		var bound []string
		for _, el := range elements {
			if el["@type"] == "FeatureReferenceExpression" && refID(byID[refID(el["owner"])]["owner"]) == assignment["@id"] {
				name, _ := byID[refID(el["referent"])]["qualifiedName"].(string)
				bound = append(bound, name)
			}
		}
		if got := strings.Join(bound, ", "); got != "P::d" {
			t.Errorf("the assignment's parameters are bound to %q, want its target parameter to P::d alone", got)
		}
	}
	if targets != 1 {
		t.Errorf("%d chains owned by an assignment, want 1", targets)
	}
}

// The chain a written expression or an assignment owns specializes Base::things (KerML 8.3.3.3
// checkFeatureSpecialization); no chain held for an implied Subsetting does.
func TestAPIJSONWrittenFeatureChainSpecializesThings(t *testing.T) {
	t.Parallel()
	opts := convert.Options{IncludeImplied: true}
	document, err := convert.ConvertWith("chains.sysml", []byte(writtenChains), convert.FormatSysML, convert.FormatAPIJSON, opts)
	if err != nil {
		t.Fatalf("to api-json with the implied relationships: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("the api-json document does not parse: %v", err)
	}
	things := libraryID(t, "Base::things")
	byID := elementsByID(elements)
	var written, held int
	for _, chain := range chainFeatures(elements) {
		var generals []string
		for _, id := range refIDs(chain["ownedSpecialization"]) {
			generals = append(generals, refID(byID[id]["general"]))
		}
		if owner := byID[refID(chain["owner"])]["@type"]; owner == "FeatureChainExpression" || owner == "AssignmentActionUsage" {
			written++
			if len(generals) != 1 || generals[0] != things {
				t.Errorf("the written chain %v specializes %v, want Base::things (%s) alone", chain["@id"], generals, things)
			}
			continue
		}
		if relationship := byID[refID(chain["owningRelationship"])]; relationship["@type"] == "Subsetting" && relationship["isImplied"] == true {
			held++
			if len(generals) != 0 {
				t.Errorf("the chain %v held for an implied Subsetting specializes %v", chain["@id"], generals)
			}
		}
	}
	if written != 5 || held == 0 {
		t.Errorf("checked %d written chains and %d held for implied Subsettings, want 5 and some", written, held)
	}
}

// The Turtle states the same structure, and the notation comes back from it with the source text
// gone: `d.c.n` unparenthesized, `(d.c).n.m` in the parentheses that make it a chain on a chain.
func TestWrittenFeatureChainTurtleRoundTrip(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("chains.sysml", []byte(writtenChains), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	for _, want := range []string{
		"sysml:targetFeature expr:P__two_pvalue_ptargetFeature ;",
		"expr:P__two_pvalue_ptargetFeature\n    a sysml:Feature ;",
		"sysml:chainingFeature elmt:P__C__c, elmt:P__N__n ;",
		"sysml:chainingFeature elmt:P__C__c, elmt:P__N__n, elmt:P__M__m ;",
		"sysml:targetFeature elmt:P__C__c ;",
	} {
		if !strings.Contains(string(turtle), want) {
			t.Errorf("the turtle does not state %q", want)
		}
	}
	if got := strings.Count(string(turtle), "a sysml:FeatureChainExpression ;"); got != 6 {
		t.Errorf("%d FeatureChainExpressions, want 6", got)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("turtle to notation: %v", err)
	}
	if string(back) != writtenChains {
		t.Errorf("the turtle did not round-trip:\n--- want ---\n%s\n--- got ---\n%s", writtenChains, back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("back to turtle: %v", err)
	}
	if !bytes.Equal(withoutSourceText(t, again), withoutSourceText(t, turtle)) {
		t.Error("the turtle of the notation read back differs from the first")
	}
}

// The element form reads back to the same notation, and to the same elements again.
func TestWrittenFeatureChainAPIJSONRoundTrip(t *testing.T) {
	t.Parallel()
	document, err := convert.Convert("chains.sysml", []byte(writtenChains), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("api-json to notation: %v", err)
	}
	for _, want := range []string{
		"attribute one = d.c;",
		"attribute two = d.c.n;",
		"attribute sum = d.c.n.m + (d.c).n.m;",
		"assign d.c.n.m := d.c.n.m + 1;",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("%s did not read back:\n%s", want, back)
		}
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("back to api-json: %v", err)
	}
	first, second := writtenChainShapes(t, document), writtenChainShapes(t, again)
	for owner, shapes := range first {
		if len(second[owner]) != len(shapes) {
			t.Errorf("%s: %d chain expressions read back, want %d", owner, len(second[owner]), len(shapes))
			continue
		}
		for i, shape := range shapes {
			if second[owner][i].String() != shape.String() {
				t.Errorf("%s: read back as %s, want %s", owner, second[owner][i], shape)
			}
		}
	}
}

// A chain written after an invocation beside a written chain reaching the same feature reads back:
// the links of the owned chain are noted once, from the chain, not again each as a chain of its own.
func TestWrittenFeatureChainBesideInvocationChain(t *testing.T) {
	t.Parallel()
	const src = `package A {
	part def Counter { attribute count : ScalarValues::Integer := 0; }
	state def Counting { part counter : Counter; }
	calc def Increment { in c : Counter; return : Counter; c }
	action a {
		state counting : Counting;
		assign counting.counter.count := Increment(counting.counter).count;
		attribute v = Increment(counting.counter).count + counting.counter.count;
	}
}
`
	turtle, err := convert.Convert("a.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("a.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("turtle to notation: %v", err)
	}
	for _, want := range []string{
		"assign counting.counter.count := Increment(counting.counter).count;",
		"attribute v = Increment(counting.counter).count + counting.counter.count;",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("%s did not read back:\n%s", want, back)
		}
	}
}

// A call reached through a computed receiver keeps the chain its receiver groups: `(F().a).b.g(1)`
// is a chain applied to a chain, which read back bare would be the one chain `F().a.b.g`.
func TestWrittenFeatureChainGroupedInAComputedReceiver(t *testing.T) {
	t.Parallel()
	const src = `package P {
    part def G {
        calc g {
            in x : ScalarValues::Integer;
            return : ScalarValues::Integer = x;
        }
    }
    part def B {
        part b : G;
    }
    part def A {
        part a : B;
    }
    calc def F {
        return : A;
    }
    attribute flat = F().a.b.g(1);
    attribute grouped = (F().a).b.g(1);
}
`
	turtle, err := convert.Convert("p.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("p.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("turtle to notation: %v", err)
	}
	if string(back) != src {
		t.Fatalf("the turtle did not round-trip:\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	again, err := convert.Convert("p.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("back to turtle: %v", err)
	}
	if !bytes.Equal(withoutSourceText(t, again), withoutSourceText(t, turtle)) {
		t.Error("the turtle of the notation read back differs from the first")
	}
}

// KerML 8.3.3.3.4 deriveFeatureType: the chain a written expression owns has the types of its last
// chaining feature, so the interchange form states its `type` as it states that feature's.
func TestAPIJSONWrittenFeatureChainEndingAtAnUntypedFeatureStatesItsType(t *testing.T) {
	t.Parallel()
	const src = `package P {
    part def C {
        attribute n;
    }
    part def D {
        part c : C;
    }
    part d : D;
    attribute v = d.c.n;
}
`
	for _, implied := range []bool{false, true} {
		graph, err := convert.ModelGraph([]convert.Input{{Name: "p.sysml", Data: []byte(src)}},
			convert.Options{IncludeImplied: implied})
		if err != nil {
			t.Fatalf("include implied %v: %v", implied, err)
		}
		document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
		if err != nil {
			t.Fatalf("include implied %v: %v", implied, err)
		}
		var elements []map[string]json.RawMessage
		if err := json.Unmarshal(document, &elements); err != nil {
			t.Fatal(err)
		}
		var last, lastID, chain json.RawMessage
		for _, element := range elements {
			if string(element["qualifiedName"]) == `"P::C::n"` {
				last, lastID = element["type"], element["@id"]
			}
		}
		chains := 0
		for _, element := range elements {
			var links []map[string]json.RawMessage
			if string(element["@type"]) != `"Feature"` || json.Unmarshal(element["chainingFeature"], &links) != nil {
				continue
			}
			// The written chain is the one of two links ending at `n`; an implied Subsetting's chains end elsewhere.
			if len(links) == 2 && bytes.Equal(links[1]["@id"], lastID) {
				chains++
				chain = element["type"]
			}
		}
		if chains != 1 || last == nil {
			t.Fatalf("include implied %v: %d chains ending at `n`, typed %s, want one and a stated type", implied, chains, last)
		}
		if !bytes.Equal(chain, last) {
			t.Errorf("include implied %v: the chain states type %s, its last chaining feature %s", implied, chain, last)
		}
	}
}

// A graph read from a document can end one written chain at another that ends back at it; neither
// then has a last chaining feature to take its types from, and the document is still written.
func TestAPIJSONWrittenFeatureChainsEndingAtEachOtherAreWritten(t *testing.T) {
	t.Parallel()
	const src = `package P {
	part def C {
		attribute n;
	}
	part def D {
		part c : C;
	}
	part d : D;
	attribute v = d.c.n;
	attribute w = d.c.n;
}
`
	graph, err := convert.ModelGraph([]convert.Input{{Name: "p.sysml", Data: []byte(src)}}, convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	ends := map[string]string{
		"P__v_pvalue_ptargetFeature_pfc1": "P__w_pvalue_ptargetFeature",
		"P__w_pvalue_ptargetFeature_pfc1": "P__v_pvalue_ptargetFeature",
	}
	crossed := 0
	for _, element := range elements {
		if end, ok := ends[fmt.Sprint(element["@id"])]; ok {
			element["chainingFeature"] = map[string]any{"@id": end}
			crossed++
		}
	}
	if crossed != len(ends) {
		t.Fatalf("crossed %d chainings, want %d", crossed, len(ends))
	}
	if document, err = json.Marshal(elements); err != nil {
		t.Fatal(err)
	}
	read, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := export.WriteAPIJSONWithOptions(read, export.APIJSONOptions{Interchange: true}); err != nil {
		t.Fatal(err)
	}
}
