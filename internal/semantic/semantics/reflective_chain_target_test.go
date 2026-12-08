package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// buildModelWithStdlibUnwalked builds a model over the standard library the way
// the gRPC service and the REPL do: the resolver has walked no document, so
// every name is read on demand.
func buildModelWithStdlibUnwalked(t *testing.T, src string) (*Model, *symbols.Scope) {
	t.Helper()
	idx := stdlibIndex(t)
	name := "t.sysml"
	p := parser.New(source.New(name, []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx.AddDocument(name, root)
	r := resolve.New(idx)
	m := NewModel(r)
	r.SetModel(m)
	return m, idx.DocumentRoot(name)
}

const chainTargetSrc = `
	package P {
		port def PowerPort { out attribute power : ScalarValues::Real; }
		action def Consume { in power : ScalarValues::Real; in gain : ScalarValues::Real; }
		part def Pt { attribute q : ScalarValues::Real; part inner : In; }
		part def In { attribute z : ScalarValues::Real; calc f { in x : ScalarValues::Real; x } }
		calc def F { in a : ScalarValues::Real; return r : ScalarValues::Real = a; }
		part def Motor {
			port powerPort : PowerPort;
			part p : Pt;
			perform action consume : Consume {
				in power = powerPort.power;
				in gain = 0.5;
			}
			action boost : Consume {
				in power = powerPort.power * 2.0;
			}
			attribute call = F(p.q);
			attribute nested = p.inner.z;
			attribute reached = p.inner.f(1);
			calc viaParameter { in pp : Pt; return r : ScalarValues::Real = pp.q; }
		}
	}
`

// KerML 1.1 Beta 2 §8.3.4.8.4 deriveFeatureChainExpressionTargetFeature: the
// targetFeature of a FeatureChainExpression is the memberElement of its first
// ownedMembership that is not a ParameterMembership. The Membership names the
// chain's member as a member of its operand, read on demand when the document
// walk has not recorded it — for a parameter binding, an operator's operand, an
// invocation's argument and a chain from a parameter alike.
func TestFeatureChainExpressionTargetFeatureIsReadOnDemand(t *testing.T) {
	for _, build := range []struct {
		name  string
		build func(*testing.T, string) (*Model, *symbols.Scope)
	}{
		{"walked", buildModelWithStdlib},
		{"unwalked", buildModelWithStdlibUnwalked},
	} {
		t.Run(build.name, func(t *testing.T) {
			m, root := build.build(t, chainTargetSrc)
			pkg, _ := root.LookupLocal("P")
			motor := member(t, m, pkg, "Motor")
			power := member(t, m, member(t, m, pkg, "PowerPort"), "power")
			q := member(t, m, member(t, m, pkg, "Pt"), "q")
			z := member(t, m, member(t, m, pkg, "In"), "z")
			powerPort := member(t, m, motor, "powerPort")
			chainOf := func(expr *symbols.Symbol) *symbols.Symbol {
				t.Helper()
				if expr == nil {
					t.Fatal("no expression")
				}
				if m.MetaclassOf(expr).Name == "FeatureChainExpression" {
					return expr
				}
				for _, arg := range m.ExpressionArguments(expr) {
					if m.MetaclassOf(arg).Name == "FeatureChainExpression" {
						return arg
					}
				}
				t.Fatalf("%s has no FeatureChainExpression operand", m.MetaclassOf(expr).Name)
				return nil
			}
			for _, c := range []struct {
				name string
				expr *symbols.Symbol
				want *symbols.Symbol
			}{
				{"parameter binding", m.ValueExpression(member(t, m, member(t, m, motor, "consume"), "power")), power},
				{"operator operand", m.ValueExpression(member(t, m, member(t, m, motor, "boost"), "power")), power},
				{"invocation argument", m.ValueExpression(member(t, m, motor, "call")), q},
				{"chain from a parameter", m.ValueExpression(member(t, m, member(t, m, motor, "viaParameter"), "r")), q},
			} {
				chain := chainOf(c.expr)
				got, ok := m.ReflectiveElements(chain, "targetFeature")
				if !ok || len(got) != 1 || got[0] != c.want {
					t.Errorf("%s: targetFeature = %v (%v), want %s", c.name, got, ok, c.want.Name)
				}
				var membership *symbols.Symbol
				for _, ms := range m.OwnedMemberships(chain) {
					if m.MetaclassOf(ms).Name != "ParameterMembership" {
						membership = ms
						break
					}
				}
				if membership == nil || m.MetaclassOf(membership).Name != "Membership" {
					t.Errorf("%s: the first non-parameter membership is %v", c.name, membership)
					continue
				}
				if el, ok := m.ReflectiveElements(membership, "memberElement"); !ok || len(el) != 1 || el[0] != c.want {
					t.Errorf("%s: Membership.memberElement = %v", c.name, el)
				}
			}
			// A chain of several names targets the chain Feature it owns (KerML 8.2.5.8.2 OwnedFeatureChainMember).
			nested := m.ValueExpression(member(t, m, motor, "nested"))
			owned := m.ExpressionChainFeature(nested)
			if got, ok := m.ReflectiveElements(nested, "targetFeature"); !ok || len(got) != 1 || owned == nil || got[0] != owned {
				t.Errorf("nested chain: targetFeature = %v (%v), want the owned chain %v", got, ok, owned)
			}
			if links := m.ChainingFeatures(owned); len(links) != 2 || links[0] != member(t, m, member(t, m, pkg, "Pt"), "inner") || links[1] != z {
				t.Errorf("nested chain chains %d features, want inner and z", len(links))
			}
			// The chain's operand names the feature the chain starts from.
			operand := m.ExpressionArguments(chainOf(m.ValueExpression(member(t, m, member(t, m, motor, "consume"), "power"))))
			if got, ok := m.ReflectiveElements(operand[0], "referent"); !ok || len(got) != 1 || got[0] != powerPort {
				t.Errorf("operand referent = %v (%v), want powerPort", got, ok)
			}
			// A call reached through its receiver chains the receiver's features (§8.3.4.8.8).
			reached := m.ValueExpression(member(t, m, motor, "reached"))
			links := m.ChainingFeatures(m.ExpressionChainFeature(reached))
			if len(links) != 3 || links[0] != member(t, m, motor, "p") || links[1] != member(t, m, member(t, m, pkg, "Pt"), "inner") || links[2] != member(t, m, member(t, m, pkg, "In"), "f") {
				t.Errorf("reached call chains %d features", len(links))
			}
		})
	}
}

// A guard resolves in the trigger scope (symbols.TriggerScope), so a chain from the
// accept's parameter reflects targetFeature and referent with or without a document walk.
func TestTransitionGuardChainTargetFeatureIsReadOnDemand(t *testing.T) {
	const src = `
	package P {
		attribute def Request { attribute ids : ScalarValues::Integer; }
		state def Machine {
			state idle;
			state busy;
			transition t first idle accept origin : Request if origin.ids > 0 then busy;
		}
	}
`
	for _, build := range []struct {
		name  string
		build func(*testing.T, string) (*Model, *symbols.Scope)
	}{
		{"walked", buildModelWithStdlib},
		{"unwalked", buildModelWithStdlibUnwalked},
	} {
		t.Run(build.name, func(t *testing.T) {
			m, root := build.build(t, src)
			pkg, _ := root.LookupLocal("P")
			ids := member(t, m, member(t, m, pkg, "Request"), "ids")
			trans := member(t, m, member(t, m, pkg, "Machine"), "t")
			guard, ok := m.ReflectiveElements(trans, "guardExpression")
			if !ok || len(guard) != 1 {
				t.Fatalf("guardExpression = %v (%v)", guard, ok)
			}
			args := m.ExpressionArguments(guard[0])
			if len(args) != 2 || m.MetaclassOf(args[0]).Name != "FeatureChainExpression" {
				t.Fatalf("guard operands = %d, first %s", len(args), m.MetaclassOf(args[0]).Name)
			}
			if got, ok := m.ReflectiveElements(args[0], "targetFeature"); !ok || len(got) != 1 || got[0] != ids {
				t.Errorf("targetFeature = %v (%v), want Request::ids", got, ok)
			}
			operand := m.ExpressionArguments(args[0])
			if got, ok := m.ReflectiveElements(operand[0], "referent"); !ok || len(got) != 1 || got[0].Name != "origin" {
				t.Errorf("operand referent = %v (%v), want the accept parameter origin", got, ok)
			}
		})
	}
}

// A feature that is no chain is asked for its chaining features without its owned relationships being derived.
func TestChainingFeaturesOfAPlainFeatureDerivesNoOwnedRelationships(t *testing.T) {
	m, root := buildModel(t, `package P {
		part def A { part a { part inner; } }
	}`)
	a := nested(t, sym(t, root, "P").Scope, "A", "a")
	if links := m.ChainingFeatures(a); links == nil || len(links) != 0 {
		t.Fatalf("ChainingFeatures(a) = %v, want an empty list", links)
	}
	if _, derived := m.memberships[a]; derived {
		t.Errorf("asking a plain feature for its chaining features derived its owned memberships")
	}
	if len(m.OwnedRelationships(a)) == 0 {
		t.Errorf("a owns no relationship, want the membership of its nested part")
	}
}
