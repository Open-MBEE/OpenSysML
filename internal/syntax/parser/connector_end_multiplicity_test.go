package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// declarationDump parses one declaration, which must parse clean, and dumps it on one line.
func declarationDump(t *testing.T, file, src string) string {
	t.Helper()
	p := New(source.New(file, []byte(src)))
	root := p.ParseFile()
	for _, d := range p.Diagnostics {
		t.Errorf("offset %d: %s", d.Span.Offset, d.Message)
	}
	if len(root.Members) != 1 {
		t.Fatalf("%d members, want the one declaration", len(root.Members))
	}
	// One space for each run of white space, so a part matches at any depth.
	return strings.Join(strings.Fields(ast.Dump(root.Members[0])), " ")
}

// requireInOrder fails unless dump holds each part, one after the other.
func requireInOrder(t *testing.T, dump string, parts ...string) {
	t.Helper()
	rest := dump
	for _, part := range parts {
		i := strings.Index(rest, part)
		if i < 0 {
			t.Fatalf("dump lacks %q, in order:\n%s", part, dump)
		}
		rest = rest[i+len(part):]
	}
}

// A `chains` clause holds a feature chain, on a feature itself named `chain` too.
func TestChainsRelationship(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"after other clauses", `feature self: Anything[1] subsets things chains things.that;`,
			[]string{`name="self"`, `kind="typing" target=Anything`, `kind="subsets" target=things`, `kind="chains"`, `FeatureChainExpr member="that"`, `FeatureReference name="things"`}},
		{"with a body", `feature subendshot : Occurrence [0..*] chains self.suboccurrences.endShot { }`,
			[]string{`name="subendshot"`, `kind="chains"`, `FeatureChainExpr member="endShot"`, `FeatureChainExpr member="suboccurrences"`, `FeatureReference name="self"`}},
		{"feature named chain", `private feature chain chains source.target;`,
			[]string{`visibility="private"`, `name="chain"`, `kind="chains"`, `FeatureChainExpr member="target"`, `FeatureReference name="source"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireInOrder(t, declarationDump(t, "t.kerml", tc.src), tc.want...)
		})
	}
}

// A connector end carries the multiplicity written before it, whichever keyword
// introduces the ends and whether the end is a name or a feature chain.
func TestConnectorEndMultiplicities(t *testing.T) {
	const one, optional = `(Multiplicity range=false (LiteralInteger value="1"))`,
		`(Multiplicity range=true (LiteralInteger value="0") (LiteralInteger value="1"))`
	for _, tc := range []struct {
		name, file, src string
		want            []string
	}{
		{"succession first then", "t.kerml", `private succession causalOrdering first [1] causes.startShot then [1] effects;`,
			[]string{`visibility="private"`, `kind="succession" name="causalOrdering"`, `ConnectorEnd`, one, `FeatureChainExpr member="startShot"`, `ConnectorEnd target="effects"`, one}},
		{"succession without first", "t.kerml", `succession s a then b;`,
			[]string{`kind="succession" name="s"`, `ConnectorEnd target="a"`, `ConnectorEnd target="b"`}},
		{"anonymous succession", "t.kerml", `succession [1] ifTest then [0..1] thenClause;`,
			[]string{`kind="succession" name=""`, `ConnectorEnd target="ifTest"`, one, `ConnectorEnd target="thenClause"`, optional}},
		{"succession with named bounds and a body", "t.kerml", `succession s first [nCauses] causes.startShot then [nEffects] effects { }`,
			[]string{`kind="succession" name="s"`, `ConnectorEnd`, `FeatureReference name="nCauses"`, `FeatureChainExpr member="startShot"`, `ConnectorEnd target="effects"`, `FeatureReference name="nEffects"`}},
		{"binding with its own multiplicity", "t.sysml", `binding [1] bind [0..*] base.edges = [0..*] be;`,
			[]string{`kind="binding" name=""`, `(Multiplicity range=false`, `ConnectorEnd`, `LiteralInfinity`, `FeatureChainExpr member="edges"`, `FeatureReference name="base"`, `ConnectorEnd target="be"`, `LiteralInfinity`}},
		{"binding with bounded ends", "t.sysml", `binding [1] bind [0..1] tf.edges = [0..1] tfe;`,
			[]string{`kind="binding" name=""`, `ConnectorEnd`, optional, `FeatureChainExpr member="edges"`, `ConnectorEnd target="tfe"`, optional}},
		{"typed connection", "t.sysml", `connection :MatesWith connect [1] be to [1] be;`,
			[]string{`kind="connection" name=""`, `kind="typing" target=MatesWith`, `ConnectorEnd target="be"`, one, `ConnectorEnd target="be"`, one}},
		{"untyped connection", "t.sysml", `connection connect [1] be to [1] be;`,
			[]string{`kind="connection" name=""`, `ConnectorEnd target="be"`, one, `ConnectorEnd target="be"`, one}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dump := declarationDump(t, tc.file, tc.src)
			requireInOrder(t, dump, tc.want...)
			if got := strings.Count(dump, "(ConnectorEnd"); got != 2 {
				t.Errorf("%d connector ends, want 2:\n%s", got, dump)
			}
		})
	}
}
