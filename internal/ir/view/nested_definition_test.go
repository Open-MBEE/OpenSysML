package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// nestedDefinitionModel is a requirements group: a requirement definition
// owning two more, exposed through one filtered expose per kind of element.
const nestedDefinitionModel = `package Group {
	private import StandardViewDefinitions::*;
	private import Views::*;
	part def Material;
	part def Machine;
	requirement def Level1 {
		requirement def Level1_1 {
			requirement def Level1_1_1;
		}
		requirement def Level1_2;
		requirement check;
		part def Fixture;
	}
	requirement def Level2 {
		subject machine : Machine;
		actor material : Material;
	}
	view grouped : GeneralView {
		%s
	}
}`

const nestedDefinitionExposes = `expose Group::**[@SysML::RequirementDefinition];
		expose Group::**[@SysML::ActorMembership];
		expose Group::**[@SysML::SubjectMembership];`

func renderNestedDefinitions(t *testing.T, members string) *Rendering {
	t.Helper()
	return renderSource(t, "Group::grouped", fmt.Sprintf(nestedDefinitionModel, members))
}

// A general graph joins a definition to the definitions it owns, as it joins it
// to the usages it owns (SysML v2 Figure 70).
func TestGeneralGraphLinksNestedDefinitionToOwner(t *testing.T) {
	rendering := renderNestedDefinitions(t, nestedDefinitionExposes)
	if rendering.Kind != KindRequirement {
		t.Fatalf("kind = %s, want %s", rendering.Kind, KindRequirement)
	}
	text := textWithQualifiers(t, rendering)
	for _, want := range []string{
		"Group::Level1 +-- Group::Level1::Level1_1\n",
		"Group::Level1 +-- Group::Level1::Level1_2\n",
		"Group::Level1::Level1_1 +-- Group::Level1::Level1_1::Level1_1_1\n",
		"Group::Level2 o-- Group::Machine: «subject» machine\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendering lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "+-- Group::Level2") {
		t.Errorf("a definition its package owns is linked to an owner:\n%s", text)
	}
}

// The filter clause of an expose bounds what that expose brings in: a member
// one expose brings in is drawn under its owner whatever the others state.
func TestWalkAdmitsMemberOfAnyExposeClause(t *testing.T) {
	for _, render := range []string{"asTreeDiagram", "asInterconnectionDiagram"} {
		t.Run(render, func(t *testing.T) {
			rendering := renderNestedDefinitions(t, nestedDefinitionExposes+"\n\t\trender Views::"+render+";")
			level1 := findNode(t, rendering.Roots, "Group::Level1")
			for _, want := range []string{"Level1_1", "Level1_2", "Level1_1_1"} {
				if !nodeNames(level1.Children)[want] {
					t.Errorf("%s is not drawn under Level1; under it: %v", want, nodeNames(level1.Children))
				}
			}
			for _, hidden := range []string{"check", "Fixture"} {
				if nodeNames(rendering.Roots)[hidden] {
					t.Errorf("%s is drawn, though no expose admits it", hidden)
				}
			}
			for _, root := range rendering.Roots {
				if strings.Contains(root.Name, "Level1_") {
					t.Errorf("%s is drawn apart from its owner", root.Name)
				}
			}
		})
	}
}

// A member is drawn when the expose that brought it in admits it and every
// filter of the view's body does; the clause of another expose does not count.
func TestWalkBodyFilterAndOpenExpose(t *testing.T) {
	cases := []struct {
		name, members string
		drawn, hidden []string
	}{
		{"body filter", "filter @SysML::RequirementDefinition;\n\t\texpose Group::**[@SysML::Definition];\n\t\texpose Group::**[@SysML::RequirementUsage];",
			[]string{"Level1_1", "Level1_2"}, []string{"check", "Fixture"}},
		{"open expose", "expose Group::Level1;\n\t\texpose Group::**[@SysML::PartDefinition];",
			[]string{"Fixture"}, []string{"Level1_1", "Level1_2", "check"}},
		{"two clauses", "expose Group::**[@SysML::RequirementDefinition];\n\t\texpose Group::**[@SysML::PartDefinition];",
			[]string{"Level1_1", "Level1_2", "Fixture"}, []string{"check"}},
		{"two clauses under a body filter", "filter @SysML::RequirementDefinition;\n\t\texpose Group::**[@SysML::RequirementDefinition];\n\t\texpose Group::**[@SysML::PartDefinition];",
			[]string{"Level1_1", "Level1_2"}, []string{"Fixture", "check"}},
		{"clause beside an open expose", "expose Group::Level1;\n\t\texpose Group::Level1::Level1_1::**[@SysML::RequirementDefinition];",
			[]string{"Level1_1", "Level1_2"}, []string{"Fixture", "check"}},
		{"one clause", "expose Group::**[@SysML::RequirementDefinition];",
			[]string{"Level1_1", "Level1_2"}, []string{"check", "Fixture"}},
		{"one clause, not recursive", "expose Group::*[@SysML::RequirementDefinition];",
			[]string{"Level1_1", "Level1_2"}, []string{"check", "Fixture"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderNestedDefinitions(t, tc.members+"\n\t\trender Views::asTreeDiagram;")
			under := nodeNames(findNode(t, rendering.Roots, "Group::Level1").Children)
			for _, want := range tc.drawn {
				if !under[want] {
					t.Errorf("%s is not drawn under Level1; under it: %v", want, under)
				}
			}
			for _, hidden := range tc.hidden {
				if under[hidden] {
					t.Errorf("%s is drawn under Level1, though the view's filters reject it", hidden)
				}
			}
		})
	}
}

// A nested definition a refinement draws beside its exposed owner is linked to
// that owner, as one the view exposes is; so is a nested usage.
func TestGeneralGraphLinksRelatedNestedMemberToOwner(t *testing.T) {
	rendering := renderSource(t, "Refined::refined", `package Refined {
	private import StandardViewDefinitions::*;
	private import ModelingMetadata::Refinement;
	requirement def Outer {
		requirement def Inner;
		requirement inner;
	}
	requirement def Detail;
	requirement def Other;
	#refinement dependency Detail to Outer::Inner;
	#refinement dependency Other to Outer::inner;
	view refined : GeneralView {
		expose Refined::*[@SysML::RequirementDefinition];
	}
}`)
	text := textWithQualifiers(t, rendering)
	for _, want := range []string{
		"Refined::Outer +-- Refined::Outer::Inner\n",
		"Refined::Outer *-- Refined::Outer::inner",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendering lacks %q:\n%s", want, text)
		}
	}
}

// A member an exposed element contains, inherited ones included, is drawn when
// it passes an expose's clause, though no expose brings it in itself.
func TestWalkDrawsContentsPassingAnExposeClause(t *testing.T) {
	const model = `package M {
	part def Wheel;
	part def Engine { part piston[4]; }
	part def Vehicle {
		part engine : Engine;
		part wheels : Wheel[4];
		attribute mass;
	}
	part car : Vehicle {
		part spare : Wheel;
	}
}
package V {
	private import Views::*;
	view shown { %s }
}`
	cases := []struct {
		name, members string
		drawn         []string
	}{
		{"element", "expose M::car[@SysML::PartUsage]; render asTreeDiagram;", []string{"spare", "engine", "piston", "wheels"}},
		{"element, interconnection", "expose M::car[@SysML::PartUsage]; render asInterconnectionDiagram;", []string{"spare", "engine", "piston", "wheels"}},
		{"members", "expose M::*[@SysML::PartUsage]; render asTreeDiagram;", []string{"spare", "engine", "piston", "wheels"}},
		{"recursive", "expose M::car::**[@SysML::PartUsage]; render asTreeDiagram;", []string{"spare", "engine", "piston", "wheels"}},
		{"beside an open expose", "expose M::car; expose M::Vehicle::**[@SysML::PartUsage]; render asTreeDiagram;", []string{"spare", "engine", "piston", "wheels"}},
		{"clause none passes", "expose M::car; expose M::Wheel[@SysML::PartDefinition]; render asTreeDiagram;", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "V::shown", fmt.Sprintf(model, tc.members))
			under := nodeNames(findNode(t, rendering.Roots, "M::car").Children)
			for _, want := range tc.drawn {
				if !under[want] {
					t.Errorf("%s is not drawn under car; under it: %v", want, under)
				}
			}
			if len(under) != len(tc.drawn) {
				t.Errorf("under car: %v, want %v", under, tc.drawn)
			}
		})
	}
}

// A member an expose reaches and its clause rejects is not drawn by the clause
// of another expose, which admits only what no expose reaches.
func TestWalkKeepsOutMemberAnExposeRejects(t *testing.T) {
	const model = `package A {
	part x {
		part p1 { attribute deep; }
		attribute a1;
	}
	part y { attribute a2; }
}
package V {
	private import Views::*;
	view shown { %s }
}`
	cases := []struct {
		name, members string
		drawn         []string
	}{
		{"rejected by its expose", "expose A::x; expose A::x::**[@SysML::PartUsage]; expose A::y::**[@SysML::AttributeUsage]; render asTreeDiagram;", []string{"p1"}},
		{"rejected, interconnection", "expose A::x; expose A::x::**[@SysML::PartUsage]; expose A::y::**[@SysML::AttributeUsage]; render asInterconnectionDiagram;", []string{"p1"}},
		{"below a filtered members expose", "expose A::x; expose A::x::*[@SysML::PartUsage]; expose A::y::**[@SysML::AttributeUsage]; render asTreeDiagram;", []string{"p1"}},
		{"below a filtered element expose", "expose A::x; expose A::x::p1[@SysML::PartUsage]; expose A::y::**[@SysML::AttributeUsage]; render asTreeDiagram;", []string{"p1", "a1"}},
		{"admitted by another expose", "expose A::x; expose A::x::**[@SysML::PartUsage]; expose A::**[@SysML::AttributeUsage]; render asTreeDiagram;", []string{"p1", "deep", "a1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "V::shown", fmt.Sprintf(model, tc.members))
			under := nodeNames(findNode(t, rendering.Roots, "A::x").Children)
			for _, want := range tc.drawn {
				if !under[want] {
					t.Errorf("%s is not drawn under x; under it: %v", want, under)
				}
			}
			if len(under) != len(tc.drawn) {
				t.Errorf("under x: %v, want %v", under, tc.drawn)
			}
		})
	}
}

// An element the caller includes is drawn where the walk reaches it though the
// view's filters reject it, so a connection ending at it is drawn, not reported.
func TestWalkDrawsIncludedEndpointTheFiltersReject(t *testing.T) {
	const model = `package A {
	port def P;
	part x {
		part p1 { port o : P; }
		part p2 { port i : P; }
		part p3 { port unused : P; }
		connect p1.o to p2.i;
	}
}
package V {
	private import Views::*;
	view shown { %s render asInterconnectionDiagram; }
}`
	for _, members := range []string{
		"expose A::x; filter @SysML::PartUsage;",
		"expose A::x[@SysML::PartUsage];",
		"expose A::x; expose A::x::**[@SysML::PartUsage];",
	} {
		t.Run(members, func(t *testing.T) {
			r, idx := loadSources(t, []string{"inline.sysml"}, [][]byte{[]byte(fmt.Sprintf(model, members))})
			r.SetIncluded([]*symbols.Symbol{lookup(t, idx, "A::x::p1::o"), lookup(t, idx, "A::x::p2::i")})
			rendering, err := r.Render(lookup(t, idx, "V::shown"))
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			ports := map[string]string{}
			for name, pins := range pinnedPorts(rendering.Roots) {
				for _, pin := range pins {
					ports[name] = pin.ID
				}
			}
			if len(ports) != 2 || ports["o"] == "" || ports["i"] == "" {
				t.Fatalf("ports pinned: %v, want the included o and i only; nodes %v", ports, nodeNames(rendering.Roots))
			}
			if len(rendering.Edges) != 1 {
				t.Fatalf("edges = %+v, want the one connection", rendering.Edges)
			}
			if edge := rendering.Edges[0]; edge.FromPort != ports["o"] || edge.ToPort != ports["i"] {
				t.Errorf("edge joins %s and %s, want o %s and i %s", edge.FromPort, edge.ToPort, ports["o"], ports["i"])
			}
			if len(rendering.Notices) != 0 {
				t.Errorf("notices = %v, want none", rendering.Notices)
			}
		})
	}
}

// A member an exposed element inherits, or one below the reach of its filtered `::*` expose,
// is judged by the clause of that expose, not by the clause of another expose.
func TestWalkJudgesInheritedMemberByItsExpose(t *testing.T) {
	const model = `package A {
	part y { attribute a2; }
	part def D { attribute da; part dp { attribute dpa; } }
	part z : D { attribute za; part zp { attribute zpa; part zpp; } }
}
package V {
	private import Views::*;
	view shown { %s expose A::y::**[@SysML::AttributeUsage]; expose A::z; render %s; }
}`
	cases := []struct {
		name, expose, render string
		drawn                []string
	}{
		{"recursive, tree", "expose A::z::**[@SysML::PartUsage];", "asTreeDiagram", []string{"zp", "zpp", "dp"}},
		{"recursive, interconnection", "expose A::z::**[@SysML::PartUsage];", "asInterconnectionDiagram", []string{"zp", "zpp", "dp"}},
		{"members only", "expose A::z::*[@SysML::PartUsage];", "asTreeDiagram", []string{"zp", "zpp", "dp"}},
		{"element", "expose A::z[@SysML::PartUsage];", "asTreeDiagram", []string{"zp", "zpp", "dp"}},
		{"element, interconnection", "expose A::z[@SysML::PartUsage];", "asInterconnectionDiagram", []string{"zp", "zpp", "dp"}},
		{"no clause", "expose A::z::**;", "asTreeDiagram", []string{"za", "zp", "zpa", "zpp", "da", "dp", "dpa"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "V::shown", fmt.Sprintf(model, tc.expose, tc.render))
			z := findNode(t, rendering.Roots, "A::z")
			under := nodeNames(everyNode(z.Children))
			for _, want := range tc.drawn {
				if !under[want] {
					t.Errorf("%s is not drawn under z; under it: %v", want, under)
				}
			}
			if len(under) != len(tc.drawn) {
				t.Errorf("under z: %v, want %v", under, tc.drawn)
			}
		})
	}
}

// TestWalkJudgesAnnotationBelowAReachByItsExpose: a comment in the body of a member below what an
// expose reaches is judged by that expose's clause, not by the clause of an unrelated expose.
func TestWalkJudgesAnnotationBelowAReachByItsExpose(t *testing.T) {
	const model = `package A {
	part y { comment cy /* y */ }
	part def D { part dp { comment cdp /* dp */ } }
	part z : D { part zp { comment czp /* zp */ } }
}
package V {
	private import Views::*;
	view shown { %s expose A::y::**[@SysML::Comment]; expose A::z; render asTreeDiagram; }
}`
	cases := []struct {
		name, expose string
		drawn        []string
	}{
		{"members only", "expose A::z::*[@SysML::PartUsage];", []string{"zp", "dp"}},
		{"recursive", "expose A::z::**[@SysML::PartUsage];", []string{"zp", "dp"}},
		{"no clause", "expose A::z::**;", []string{"zp", "czp", "dp", "cdp"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "V::shown", fmt.Sprintf(model, tc.expose))
			z := findNode(t, rendering.Roots, "A::z")
			under := nodeNames(everyNode(z.Children))
			for _, want := range tc.drawn {
				if !under[want] {
					t.Errorf("%s is not drawn under z; under it: %v", want, under)
				}
			}
			if len(under) != len(tc.drawn) {
				t.Errorf("under z: %v, want %v", under, tc.drawn)
			}
			if !nodeNames(rendering.Roots)["A::y::cy"] {
				t.Errorf("cy, which the Comment expose brings in, is not drawn; nodes: %v", nodeNames(rendering.Roots))
			}
		})
	}
}
