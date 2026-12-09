package semantics

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const writtenChainSrc = `
	package P {
		part def M { attribute m : ScalarValues::Integer; }
		part def N { part n : M; }
		part def C { part c : N; }
		part d : C;
		attribute one = d.c;
		attribute two = d.c.n;
		attribute three = d.c.n.m;
		attribute operand = d.c.n.m + 1;
		attribute parenthesized = (d.c).n;
		action a {
			action plain assign d.c := d.c;
			action chained assign d.c.n.m := d.c.n.m + 1;
		}
	}
`

// KerML 8.2.5.8.2: `d.c.n` is one FeatureChainExpression on `d` owning one Feature chaining c and n
// (8.2.4.3.5), which specializes Base::things (8.3.3.3); `(d.c).n` applies a chain to a chain.
func TestWrittenFeatureChainIsOneExpressionOwningOneChain(t *testing.T) {
	for _, build := range []struct {
		name  string
		build func(*testing.T, string) (*Model, *symbols.Scope)
	}{
		{"walked", buildModelWithStdlib},
		{"unwalked", buildModelWithStdlibUnwalked},
	} {
		t.Run(build.name, func(t *testing.T) {
			m, root := build.build(t, writtenChainSrc)
			pkg, _ := root.LookupLocal("P")
			d := member(t, m, pkg, "d")
			c := member(t, m, member(t, m, pkg, "C"), "c")
			n := member(t, m, member(t, m, pkg, "N"), "n")
			mm := member(t, m, member(t, m, pkg, "M"), "m")
			things := m.libSymbol(baseThingsFQN)
			if things == nil {
				t.Fatal("no Base::things")
			}
			// chains collects the FeatureChainExpressions owned under sym, outermost first.
			var chains func(sym *symbols.Symbol) []*symbols.Symbol
			chains = func(sym *symbols.Symbol) []*symbols.Symbol {
				var out []*symbols.Symbol
				owned, _ := m.ReflectiveElements(sym, "ownedElement")
				for _, el := range owned {
					if m.MetaclassOf(el).Name == "FeatureChainExpression" {
						out = append(out, el)
					}
					out = append(out, chains(el)...)
				}
				return out
			}
			check := func(name string, expr *symbols.Symbol, links ...*symbols.Symbol) {
				t.Helper()
				arguments := m.ExpressionArguments(expr)
				if len(arguments) != 1 || m.MetaclassOf(arguments[0]).Name != "FeatureReferenceExpression" {
					t.Fatalf("%s: the chain is applied to %v, want one FeatureReferenceExpression", name, arguments)
				}
				if referent, _ := m.ReflectiveElements(arguments[0], "referent"); len(referent) != 1 || referent[0] != d {
					t.Errorf("%s: the chain is applied to %v, want d", name, referent)
				}
				var membership *symbols.Symbol
				for _, ms := range m.OwnedMemberships(expr) {
					if m.MetaclassOf(ms).Name != "ParameterMembership" {
						membership = ms
						break
					}
				}
				if membership == nil {
					t.Fatalf("%s: the expression owns no member for its target", name)
				}
				target, _ := m.ReflectiveElements(expr, "targetFeature")
				member, _ := m.ReflectiveElements(membership, "memberElement")
				if len(target) != 1 || len(member) != 1 || target[0] != member[0] {
					t.Fatalf("%s: targetFeature %v, first non-parameter member %v", name, target, member)
				}
				chain := m.ExpressionChainFeature(expr)
				if len(links) == 1 {
					if chain != nil || target[0] != links[0] || m.MetaclassOf(membership).Name != "Membership" {
						t.Errorf("%s: targets %v through a %s, chain %v; want the feature through a Membership",
							name, target[0], m.MetaclassOf(membership).Name, chain)
					}
					return
				}
				if chain == nil || target[0] != chain || m.MetaclassOf(membership).Name != "OwningMembership" ||
					m.MetaclassOf(chain).Name != "Feature" {
					t.Fatalf("%s: targets %v through a %s, chain %v; want the owned chain Feature",
						name, target[0], m.MetaclassOf(membership).Name, chain)
				}
				if got := m.ChainingFeatures(chain); !slices.Equal(got, links) {
					t.Errorf("%s: the chain has %d chainings %v, want %d", name, len(got), got, len(links))
				}
				chainings, _ := m.ReflectiveElements(chain, "ownedFeatureChaining")
				if len(chainings) != len(links) {
					t.Errorf("%s: the chain owns %d FeatureChainings, want %d", name, len(chainings), len(links))
				}
				if got := m.ImpliedSpecializations(chain); !slices.Equal(got, []*symbols.Symbol{things}) {
					t.Errorf("%s: the chain's implied generals are %v, want Base::things alone", name, got)
				}
				// Feature::type of a chain is the types of its last chaining feature (KerML 8.3.3.3.4).
				want, _ := m.ReflectiveFeatureTypes(links[len(links)-1])
				if got, ok := m.ReflectiveFeatureTypes(chain); !ok || len(want) == 0 || !slices.Equal(got, want) {
					t.Errorf("%s: the chain is typed by %v, want %v as its last chaining feature", name, got, want)
				}
			}
			valueChains := func(name string, want int) []*symbols.Symbol {
				t.Helper()
				feature := member(t, m, pkg, name)
				got := chains(feature)
				if len(got) != want {
					t.Fatalf("%s: %d FeatureChainExpressions, want %d", name, len(got), want)
				}
				return got
			}
			check("one", valueChains("one", 1)[0], c)
			check("two", valueChains("two", 1)[0], c, n)
			check("three", valueChains("three", 1)[0], c, n, mm)
			check("operand", valueChains("operand", 1)[0], c, n, mm)

			// `(d.c).n`: the outer expression is applied to the inner one, each targeting one feature.
			nested := valueChains("parenthesized", 2)
			if arguments := m.ExpressionArguments(nested[0]); len(arguments) != 1 || arguments[0] != nested[1] {
				t.Errorf("parenthesized: the outer chain is applied to %v, want the inner chain", arguments)
			}
			if target, _ := m.ReflectiveElements(nested[0], "targetFeature"); len(target) != 1 || target[0] != n {
				t.Errorf("parenthesized: the outer chain targets %v, want n", target)
			}
			check("parenthesized inner", nested[1], c)

			// `assign d.c.n.m := v` binds its target parameter to `d` and owns the chain of c, n and m
			// (SysML 8.2.2.17.5), a Feature like the one its value's expression owns.
			a := member(t, m, pkg, "a")
			plain := chains(member(t, m, a, "plain"))
			if len(plain) != 1 {
				t.Fatalf("plain assignment: %d FeatureChainExpressions, want the value alone", len(plain))
			}
			check("assignment value d.c", plain[0], c)
			chained := chains(member(t, m, a, "chained"))
			if len(chained) != 1 {
				t.Fatalf("chained assignment: %d FeatureChainExpressions, want the value alone", len(chained))
			}
			check("assignment value d.c.n.m", chained[0], c, n, mm)
			var targets []*symbols.Symbol
			for _, ms := range m.OwnedMemberships(member(t, m, a, "chained")) {
				owned, _ := m.ReflectiveElements(ms, "ownedRelatedElement")
				for _, el := range owned {
					if m.MetaclassOf(el).Name == "Feature" {
						targets = append(targets, el)
					}
				}
			}
			if len(targets) != 1 {
				t.Fatalf("chained assignment: owns %d Features, want its target chain alone", len(targets))
			}
			if got := m.ChainingFeatures(targets[0]); !slices.Equal(got, []*symbols.Symbol{c, n, mm}) {
				t.Errorf("assignment target: the chain has chainings %v, want c, n, m", got)
			}
			if got := m.ImpliedSpecializations(targets[0]); !slices.Equal(got, []*symbols.Symbol{things}) {
				t.Errorf("assignment target: the chain's implied generals are %v, want Base::things alone", got)
			}
		})
	}
}

// The chain an implied Subsetting holds (the one a chain expression's result subsets, KerML
// 8.3.4.8.4) is no written Feature: it specializes nothing of its own, Base::things included.
func TestImpliedSubsettingChainsDoNotSpecializeThings(t *testing.T) {
	m, root := buildModelWithStdlib(t, writtenChainSrc)
	pkg, _ := root.LookupLocal("P")
	things := m.libSymbol(baseThingsFQN)
	for _, name := range []string{"one", "two", "three"} {
		expr := m.ValueExpression(member(t, m, pkg, name))
		var held int
		for _, sym := range append(m.ExpressionParameters(expr), m.ExpressionResult(expr), member(t, m, pkg, name)) {
			chain := m.impliedSubsettedChain(sym)
			if chain == nil {
				continue
			}
			held++
			if chain == m.ExpressionChainFeature(expr) {
				t.Errorf("%s: the implied chain is the written one", name)
			}
			if got := m.ImpliedSpecializations(chain); slices.Contains(got, things) {
				t.Errorf("%s: a chain held for an implied Subsetting specializes Base::things", name)
			}
		}
		if held == 0 {
			t.Errorf("%s: no chain is held for an implied Subsetting", name)
		}
	}
}
