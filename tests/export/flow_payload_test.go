package export_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const flowPayloadModel = `package P {
    attribute def Prio;
    item def Fuel;
    part def A { out item i : Fuel; }
    part def B { in item j : Fuel; }
    part def Ctx {
        part x : A;
        part y : B;
        flow of Fuel from x.i to y.j;
        flow of Fuel[1] from x.i to y.j;
        flow f of fuel : Fuel from x.i to y.j {
            attribute w : Prio;
        }
        flow m of cmd : Prio from x.i to y.j;
        flow of cmd : Prio = m.cmd from x.i to y.j;
    }
}
`

// A flow's `of` clause is a PayloadFeature the flow owns through a
// FeatureMembership (SysML-textual-bnf FlowPayloadFeatureMember): typed by T
// for `of T`, and the declared feature for `of p : T`, which `m.cmd` reaches.
// Every form comes back from the graph alone as written.
func TestFlowPayloadIsAPayloadFeature(t *testing.T) {
	t.Parallel()
	turtle, back := graphOnlyRoundTrip(t, "p.sysml", []byte(flowPayloadModel))
	graph := string(turtle)
	for _, want := range []string{
		"elmt:P__Ctx___402___400\n    a sysml:PayloadFeature ;",
		"elmt:P__Ctx___402___400_om\n    a sysml:FeatureMembership ;",
		"elmt:P__Ctx___402___400_ft0\n    a sysml:FeatureTyping ;",
		"elmt:P__Ctx__f__fuel\n    a sysml:PayloadFeature ;",
		"elmt:P__Ctx__f__fuel_om\n    a sysml:FeatureMembership ;",
		"sysml:ownedMemberFeature elmt:P__Ctx__f__fuel ;",
		"elmt:P__Ctx__m__cmd\n    a sysml:PayloadFeature ;",
		"sysml:targetFeature elmt:P__Ctx__m__cmd ;",
	} {
		if !strings.Contains(graph, want) {
			t.Errorf("the graph should state %q:\n%s", want, graph)
		}
	}
	if strings.Contains(graph, "sysx:payload") {
		t.Errorf("a flow's payload is still the expression sysx:payload:\n%s", graph)
	}
	notation := string(back)
	for _, want := range []string{
		"flow of Fuel from x.i to y.j;\n",
		"flow of Fuel[1] from x.i to y.j;\n",
		"flow f of fuel : Fuel from x.i to y.j {\n",
		"flow m of cmd : Prio from x.i to y.j;\n",
		"flow of cmd : Prio = m.cmd from x.i to y.j;\n",
	} {
		if !strings.Contains(notation, want) {
			t.Errorf("the notation should contain %q:\n%s", want, notation)
		}
	}
	if strings.Contains(notation, "attribute fuel") || strings.Contains(notation, "attribute cmd") {
		t.Errorf("a payload came back as a body member:\n%s", notation)
	}
}

// The API's JSON form carries the payload feature under its FeatureMembership,
// and reads back to the same notation.
func TestFlowPayloadInAPIJSON(t *testing.T) {
	t.Parallel()
	doc, err := convert.Convert("p.sysml", []byte(flowPayloadModel), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	for _, want := range []string{
		`"@type": "PayloadFeature"`,
		`"ownedMemberFeature": {`,
	} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("the API JSON should contain %s", want)
		}
	}
	back, err := convert.Convert("p.json", doc, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back from api-json: %v", err)
	}
	for _, want := range []string{
		"flow of Fuel[1] from x.i to y.j;",
		"flow of cmd : Prio = m.cmd from x.i to y.j;",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation should contain %q:\n%s", want, back)
		}
	}
}

// An earlier release wrote `of Fuel` as the expression sysx:payload beside
// standard connector ends. That graph still reads back, source text stripped,
// with its payload.
func TestLegacyFlowPayloadStillReads(t *testing.T) {
	t.Parallel()
	legacy, err := os.ReadFile(filepath.Join("testdata", "legacy_flow_payload.ttl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(legacy), "sysx:payload") || strings.Contains(string(legacy), "PayloadFeature") {
		t.Fatal("the legacy fixture is written in today's shape")
	}
	back, err := convert.Convert("legacy.ttl", withoutSourceText(t, legacy), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("legacy graph refused: %v", err)
	}
	if !strings.Contains(string(back), "flow of Fuel from x.i to y.j;") {
		t.Errorf("the legacy payload was lost:\n%s", back)
	}
}

// A payload feature the notation has no place for is refused, not dropped:
// one owned by a usage that is no flow, and a flow stating both payload shapes.
func TestUnwritablePayloadFeaturesAreRefused(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("p.sysml", []byte(flowPayloadModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	flow := "elmt:P__Ctx___402\n    a sysml:FlowUsage ;"
	if !strings.Contains(string(turtle), flow) {
		t.Fatalf("the graph no longer states %q", flow)
	}
	for name, graph := range map[string]string{
		"owned by a connection": strings.Replace(string(turtle), flow, "elmt:P__Ctx___402\n    a sysml:ConnectionUsage ;", 1),
		"both shapes":           strings.Replace(string(turtle), flow, flow+"\n    sysx:payload \"Fuel\" ;", 1),
	} {
		back, err := convert.Convert("p.ttl", withoutSourceText(t, []byte(graph)), convert.FormatTurtle, convert.FormatSysML)
		if err == nil {
			t.Errorf("%s: converted instead of refused:\n%s", name, back)
		} else if !strings.Contains(err.Error(), "payload") {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}
}

// A flow or message stating no ends still has its payload: the head writes
// `of …` after the declaration (SysML-textual-bnf FlowDeclaration,
// MessageDeclaration), so the graph alone reads back with it.
func TestEndFreeFlowKeepsItsPayload(t *testing.T) {
	t.Parallel()
	const model = `package E {
    attribute def Prio;
    item def Fuel;
    part def A {
        message m of Fuel;
        message of Fuel[1];
        flow f of fuel : Fuel;
        message n [2] of Fuel;
        message h of level : Prio;
        flow g of cmd : Prio = h.level;
        message e;
    }
}
`
	_, back := graphOnlyRoundTrip(t, "e.sysml", []byte(model))
	for _, want := range []string{
		" m of Fuel;\n",
		" of Fuel[1];\n",
		" f of fuel : Fuel;\n",
		" n[2] of Fuel;\n",
		" h of level : Prio;\n",
		" g of cmd : Prio = h.level;\n",
		" e;\n",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation should contain %q:\n%s", want, back)
		}
	}
}

// A payload is written inside its flow's head, where it has no body: one the
// graph gives members or a body is refused rather than written without them.
func TestPayloadFeatureWithABodyIsRefused(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("p.sysml", []byte(flowPayloadModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	payload := "elmt:P__Ctx__m__cmd\n    a sysml:PayloadFeature ;"
	if !strings.Contains(string(turtle), payload) {
		t.Fatalf("the graph no longer states %q", payload)
	}
	member := `
elmt:P__Ctx__m__cmd__extra
    a sysml:AttributeUsage ;
    sysml:qualifiedName "P::Ctx::m::cmd::extra" ;
    sysml:declaredName "extra" ;
    sysml:owningRelationship elmt:P__Ctx__m__cmd__extra_om .

elmt:P__Ctx__m__cmd__extra_om
    a sysml:FeatureMembership ;
    sysml:membershipOwningNamespace elmt:P__Ctx__m__cmd ;
    sysml:owningRelatedElement elmt:P__Ctx__m__cmd ;
    sysml:memberElement elmt:P__Ctx__m__cmd__extra ;
    sysml:ownedRelatedElement elmt:P__Ctx__m__cmd__extra .
`
	for name, graph := range map[string]string{
		"a body":   withBody(t, string(turtle), payload),
		"a member": string(turtle) + member,
	} {
		back, err := convert.Convert("p.ttl", withoutSourceText(t, []byte(graph)), convert.FormatTurtle, convert.FormatSysML)
		if err == nil {
			t.Errorf("%s: converted instead of refused:\n%s", name, back)
		} else if !strings.Contains(err.Error(), "payload") {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}
}

// withBody gives the subject whose block begins with head sysx:hasBody true.
func withBody(t *testing.T, turtle, head string) string {
	t.Helper()
	at := strings.Index(turtle, head)
	end := at + strings.Index(turtle[at:], "\n\n")
	block := turtle[at:end]
	flipped := strings.Replace(block, `sysx:hasBody "false"^^xsd:boolean`, `sysx:hasBody "true"^^xsd:boolean`, 1)
	if flipped == block {
		t.Fatalf("%q states no sysx:hasBody", head)
	}
	return turtle[:at] + flipped + turtle[end:]
}

// A release before standard connector ends wrote a flow's ends as
// sysx:relatedFeature and its payload as the end of role "payload". That graph
// reads back with its payload, as does one stating the payload as sysx:payload
// beside such ends; two shapes that disagree are refused.
func TestLegacyEndFlowPayloadStillReads(t *testing.T) {
	t.Parallel()
	legacy, err := os.ReadFile(filepath.Join("testdata", "legacy_flow_ends.ttl"))
	if err != nil {
		t.Fatal(err)
	}
	graph := string(withoutSourceText(t, legacy))
	role := `    sysx:endRole "payload" .`
	ends := ", expr:LegacyFlow__Ctx___402_pflowPayload ;"
	if !strings.Contains(graph, "sysx:relatedFeature") || !strings.Contains(graph, role) || !strings.Contains(graph, ends) {
		t.Fatal("the legacy fixture no longer states its payload as an end role")
	}
	flow := "elmt:LegacyFlow__Ctx___402\n    a sysml:FlowUsage ;"
	if !strings.Contains(graph, flow) {
		t.Fatal("the legacy fixture's flow is not where the test looks")
	}
	// The same payload stated as sysx:payload beside the relatedFeature ends.
	separate := strings.Replace(graph, ends, " ;", 1)
	separate = strings.Replace(separate, " ;\n"+role, " .", 1)
	separate = strings.Replace(separate, flow, flow+"\n    sysx:payload expr:LegacyFlow__Ctx___402_pflowPayload ;", 1)
	for name, g := range map[string]string{"an end role": graph, "sysx:payload": separate} {
		back, err := convert.Convert("legacy.ttl", []byte(g), convert.FormatTurtle, convert.FormatSysML)
		if err != nil {
			t.Fatalf("%s: legacy graph refused: %v", name, err)
		}
		if !strings.Contains(string(back), "flow of Fuel from x.i to y.j;") {
			t.Errorf("%s: the legacy payload was lost:\n%s", name, back)
		}
	}
	conflict := strings.Replace(graph, flow, flow+"\n    sysx:payload \"Other\" ;", 1)
	if back, err := convert.Convert("legacy.ttl", []byte(conflict), convert.FormatTurtle, convert.FormatSysML); err == nil {
		t.Errorf("a payload end role and a disagreeing sysx:payload were converted:\n%s", back)
	}
}

// A payload's `ordered` and `nonunique` follow its multiplicity and come back from the graph alone;
// `of T[1]` has no place for them, so an unnamed payload stating one is written as declared.
func TestPayloadOrderingFlags(t *testing.T) {
	t.Parallel()
	const model = `package O {
    item def Fuel;
    part def A { out item i : Fuel[*]; }
    part def B { in item j : Fuel[*]; }
    part def Ctx {
        part x : A;
        part y : B;
        flow of p : Fuel[*] ordered from x.i to y.j;
        flow of Fuel[*] from x.i to y.j;
    }
}
`
	turtle, back := graphOnlyRoundTrip(t, "o.sysml", []byte(model))
	for _, want := range []string{
		"flow of p : Fuel[*] ordered from x.i to y.j;",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation should contain %q:\n%s", want, back)
		}
	}
	unnamed := "elmt:O__Ctx___403___400\n    a sysml:PayloadFeature ;"
	if !strings.Contains(string(turtle), unnamed) {
		t.Fatalf("the graph no longer states %q", unnamed)
	}
	flagged := strings.Replace(string(turtle), unnamed, unnamed+"\n    sysml:isOrdered \"true\"^^xsd:boolean ;", 1)
	back, err := convert.Convert("o.ttl", withoutSourceText(t, []byte(flagged)), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("an unnamed ordered payload was refused: %v", err)
	}
	if want := "flow of : Fuel[*] ordered from x.i to y.j;"; !strings.Contains(string(back), want) {
		t.Fatalf("the notation should contain %q:\n%s", want, back)
	}
	again, err := convert.Convert("o.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	second, err := convert.Convert("o.ttl", withoutSourceText(t, again), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(back) {
		t.Errorf("the written payload does not read back as written:\n%s\nfirst:\n%s", second, back)
	}
}

// A payload's declared id is annotated `about` it in its flow's body, since
// the head it is written in has no place for it, and so survives the graph
// alone; a payload owned by anything but a FeatureMembership is refused.
func TestPayloadIdentityAndMembership(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("p.sysml", []byte(flowPayloadModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	derived := `sysml:elementId "P__Ctx__m__cmd" ;`
	if !strings.Contains(string(turtle), derived) {
		t.Fatalf("the graph no longer states %q", derived)
	}
	declared := strings.Replace(string(turtle), derived, `sysml:elementId "external-cmd" ;
    sysx:declaredId "true"^^xsd:boolean ;`, 1)
	back, err := convert.Convert("p.ttl", withoutSourceText(t, []byte(declared)), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("a payload with a declared id was refused: %v", err)
	}
	if !strings.Contains(string(back), "about cmd") || !strings.Contains(string(back), `"external-cmd"`) {
		t.Errorf("the payload's id is not annotated about it:\n%s", back)
	}
	again, err := convert.Convert("p.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	if !strings.Contains(string(again), `sysml:elementId "external-cmd"`) {
		t.Errorf("the declared id did not survive the round trip:\n%s", back)
	}

	membership := "elmt:P__Ctx__m__cmd_om\n    a sysml:FeatureMembership ;"
	if !strings.Contains(string(turtle), membership) {
		t.Fatalf("the graph no longer states %q", membership)
	}
	owning := strings.Replace(string(turtle), membership, "elmt:P__Ctx__m__cmd_om\n    a sysml:OwningMembership ;", 1)
	if back, err := convert.Convert("p.ttl", withoutSourceText(t, []byte(owning)), convert.FormatTurtle, convert.FormatSysML); err == nil {
		t.Errorf("a payload under an OwningMembership was written after `of`:\n%s", back)
	}
}

// The multiplicity part of a declared payload may come before its typing, its
// `ordered` included: `of p[*] ordered : Fuel` declares p, as `of p : Fuel[*]
// ordered` does, and comes back in the spelling it was written in.
func TestPayloadMultiplicityPartBeforeTheTyping(t *testing.T) {
	t.Parallel()
	const model = `package Q {
    item def Fuel;
    part def A { out item i : Fuel[*]; }
    part def B { in item j : Fuel[*]; }
    part def Ctx {
        part x : A;
        part y : B;
        flow of p[*] ordered : Fuel from x.i to y.j;
    }
}
`
	turtle, back := graphOnlyRoundTrip(t, "q.sysml", []byte(model))
	if !strings.Contains(string(turtle), "elmt:Q__Ctx___402__p\n    a sysml:PayloadFeature ;") {
		t.Errorf("p is not declared as the payload:\n%s", turtle)
	}
	if !strings.Contains(string(back), "flow of p[*] ordered : Fuel from x.i to y.j;") {
		t.Errorf("the payload did not come back declared:\n%s", back)
	}
}

// A named payload is written `of p : T`: one the graph gives no typing would
// read back as a payload typed by p, so it is refused rather than renamed.
func TestUntypedNamedPayloadIsRefused(t *testing.T) {
	t.Parallel()
	const model = `package U {
    attribute def Prio;
    part def A { out attribute i : Prio; }
    part def B { in attribute j : Prio; }
    part def Ctx {
        part x : A;
        part y : B;
        flow m of cmd : Prio from x.i to y.j;
    }
}
`
	turtle, err := convert.Convert("u.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	graph := withoutTyping(t, string(turtle), "U__Ctx__m__cmd")
	if back, err := convert.Convert("p.ttl", withoutSourceText(t, []byte(graph)), convert.FormatTurtle, convert.FormatSysML); err == nil {
		t.Errorf("an untyped named payload was converted:\n%s", back)
	} else if !strings.Contains(err.Error(), "payload") {
		t.Errorf("refused for another reason: %v", err)
	}
}

// A payload named as a member of its flow's body is identified by its
// position, as any member whose name a sibling took first is (the model is
// one a validator refuses; conversion is structural, as for other duplicates).
func TestPayloadNamedLikeABodyMemberConverts(t *testing.T) {
	t.Parallel()
	const model = `package D {
    item def Fuel;
    part def A { out item i : Fuel; }
    part def B { in item j : Fuel; }
    part def Ctx {
        part x : A;
        part y : B;
        flow f of p : Fuel from x.i to y.j { attribute p : Fuel; }
    }
}
`
	out, err := convert.Convert("d.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("a payload named like a body member was refused: %v", err)
	}
	for _, want := range []string{`sysml:qualifiedName "D::Ctx::f::p"`, `sysx:positionalName "D::Ctx::f::@1"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the Turtle lacks %s:\n%s", want, out)
		}
	}
}

// withoutTyping removes the typing of the element id: its sysml:type, the
// FeatureTyping it owns, and every triple naming that FeatureTyping.
func withoutTyping(t *testing.T, turtle, id string) string {
	t.Helper()
	typing := "elmt:" + id + "_ft0"
	blocks := strings.Split(turtle, "\n\n")
	var kept []string
	removed := false
	for _, block := range blocks {
		if strings.HasPrefix(block, typing+"\n") {
			removed = true
			continue
		}
		if strings.HasPrefix(block, "elmt:"+id+"\n") {
			var lines []string
			for _, line := range strings.Split(block, "\n") {
				if strings.Contains(line, typing) || strings.HasPrefix(strings.TrimSpace(line), "sysml:type ") {
					continue
				}
				lines = append(lines, line)
			}
			last := len(lines) - 1
			lines[last] = strings.TrimSuffix(strings.TrimSuffix(lines[last], " ;"), " .") + " ."
			block = strings.Join(lines, "\n")
		}
		kept = append(kept, block)
	}
	if !removed {
		t.Fatalf("the graph states no %s", typing)
	}
	return strings.Join(kept, "\n\n")
}

// A succession flow that declares its payload states no sysx:endForm, as a
// flow does not, and is written back from its metaclass the same way.
func TestSuccessionFlowDeclaredPayloadComesBackFromTheGraphAlone(t *testing.T) {
	t.Parallel()
	const model = `package S {
    item def Fuel;
    part def A { out item i : Fuel; }
    part def B { in item j : Fuel; }
    part def Ctx {
        item cargo : Fuel;
        part x : A;
        part y : B;
        succession flow f of fuel : Fuel from x.i to y.j;
        succession flow of fuel : Fuel from x.i to y.j;
        succession flow g of fuel[1] ordered : Fuel from x.i to y.j;
        succession flow h of fuel : Fuel = cargo from x.i to y.j;
        succession flow k of fuel : Fuel from x.i to y.j {
            attribute w : Fuel;
        }
        succession flow n of Fuel from x.i to y.j;
    }
}
`
	turtle, back := graphOnlyRoundTrip(t, "s.sysml", []byte(model))
	for _, want := range []string{
		"elmt:S__Ctx__f\n    a sysml:SuccessionFlowUsage ;",
		"elmt:S__Ctx__f__fuel\n    a sysml:PayloadFeature ;",
	} {
		if !strings.Contains(string(turtle), want) {
			t.Errorf("the graph should state %q:\n%s", want, turtle)
		}
	}
	for _, want := range []string{
		"succession flow f of fuel : Fuel from x.i to y.j;\n",
		"succession flow of fuel : Fuel from x.i to y.j;\n",
		"succession flow g of fuel[1] ordered : Fuel from x.i to y.j;\n",
		"succession flow h of fuel : Fuel = cargo from x.i to y.j;\n",
		"succession flow k of fuel : Fuel from x.i to y.j {\n",
		"succession flow n of Fuel from x.i to y.j;\n",
	} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation should contain %q:\n%s", want, back)
		}
	}
}
