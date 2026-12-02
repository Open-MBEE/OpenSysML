package repl

import (
	"strings"
	"testing"
)

// familyModel is a product line the spec's way: an anonymous assertion owned by the
// abstract family, a definition asserting over its own variation, and configurations
// that redefine the variation points to one variant each.
const familyModel = `
package Fam {
    part def E; part def T;
    variation part def EngineChoices :> E { variant part e4 : E; variant part e6 : E; }
    abstract part fam {
        part engine : EngineChoices[1];
        variation part trans : T { variant man : T; variant auto : T; }
        assert constraint { (engine == EngineChoices::e4 and trans == trans::man) xor (engine == EngineChoices::e6 and trans == trans::auto) }
    }
    part good :> fam {
        part redefines engine = EngineChoices::e4;
        part redefines trans = trans::man;
    }
    part bad :> fam {
        part redefines engine = EngineChoices::e6;
        part redefines trans = trans::man;
    }
    part def FamDef {
        part engine : EngineChoices[1];
        assert constraint { engine == EngineChoices::e6 }
    }
    part fromDef : FamDef;
    part plain { part engine : EngineChoices[1]; }
    part noVariation { attribute x : ScalarValues::Integer; assert constraint { x > 0 } }
}
`

func TestConfigureAFamilyOverItsAssertions(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	all := run(t, s, "%configure Fam::fam all")
	wants(t, all, "✓ Abstract part fam permits 2 selections of variants, which are all of them",
		"Fam::fam::engine = Fam::EngineChoices::e4", "Fam::fam::trans = Fam::fam::trans::man",
		"Fam::fam::engine = Fam::EngineChoices::e6", "Fam::fam::trans = Fam::fam::trans::auto")

	one := run(t, s, "%configure Fam::fam")
	wants(t, one, "✓ Abstract part fam permits a selection of variants", "One witness: use %configure Fam::fam all")
}

func TestConfigureAFamilyNamesTheRefusingAssertion(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	chosen := run(t, s, "%configure Fam::fam engine=e6 trans=man")
	wants(t, chosen, "✗ the chosen variants are not consistent with Abstract part fam",
		"In the conflict: Fam::fam::engine = Fam::EngineChoices::e6, Fam::fam::trans = Fam::fam::trans::man",
		"Against: required condition { engine == EngineChoices::e4 and trans == trans::man xor engine == EngineChoices::e6 and trans == trans::auto } of fam at ")
}

func TestConfigureAConfigurationAgainstItsFamily(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	bad := run(t, s, "%configure Fam::bad")
	wants(t, bad, "✗ Part bad permits no selection of variants consistent with the values it fixes",
		"Already fixed:", "Fam::bad::engine = Fam::EngineChoices::e6  (declared)", "Fam::bad::trans = Fam::fam::trans::man  (declared)",
		"In the conflict: Fam::bad::engine = Fam::EngineChoices::e6, Fam::bad::trans = Fam::fam::trans::man",
		"Against: required condition {", "of fam at ")

	good := run(t, s, "%configure Fam::good")
	wants(t, good, "✓ Part good permits a selection of variants", "Fam::good::engine = Fam::EngineChoices::e4  (declared)")

	all := run(t, s, "%configure Fam::bad all")
	wants(t, all, "✗ Part bad permits no selection of variants consistent with the values it fixes")
}

func TestConfigureAUsageOverItsDefinitionsAssertion(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	out := run(t, s, "%configure Fam::fromDef all")
	wants(t, out, "✓ Part fromDef permits 1 selection of variants, which are all of them", "::engine = Fam::EngineChoices::e6")
	def := run(t, s, "%configure Fam::FamDef all")
	wants(t, def, "✓ Part def FamDef permits 1 selection of variants, which are all of them", "Fam::FamDef::engine = Fam::EngineChoices::e6")
}

func TestConfigureAPartAssertingNothing(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	out := run(t, s, "%configure Fam::plain all")
	wants(t, out, "error: part plain: asserts nothing about its objects")
	rejects(t, out, "no satisfaction assertion")
}

func TestConfigureAPartReadingNoVariation(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, familyModel)
	out := run(t, s, "%configure Fam::noVariation")
	wants(t, out, "Part noVariation: ", "Use %check Fam::noVariation for satisfiability")
	checked := run(t, s, "%check Fam::noVariation")
	wants(t, checked, "✓ Part noVariation")
}

// assertedModel carries the other assertion kinds a family may state: a requirement
// with an assumption, satisfactions binding a requirement's subject, and a nested
// part asserting about its own objects.
const assertedModel = `
package Asserted {
    private import ScalarValues::*;
    part def T;
    requirement def Bounded { subject s; attribute x : Integer; assume constraint { x > 0 } require constraint { x < 10 } }
    part vacuous { attribute x : Integer = 0; requirement bounded : Bounded { attribute :>> x = vacuous::x; } }
    part within { attribute x : Integer = 5; requirement bounded : Bounded { attribute :>> x = within::x; } }
    part beyond { attribute x : Integer = 20; requirement bounded : Bounded { attribute :>> x = beyond::x; } }

    part def Lander { attribute verticalSpeed : Real; }
    requirement def Touchdown { subject craft : Lander; require constraint { craft.verticalSpeed <= 1.5 } }
    requirement touchdown : Touchdown;
    part soft { part lander : Lander { attribute :>> verticalSpeed = 1.0; } assert satisfy touchdown by lander; }
    part hard { part lander : Lander { attribute :>> verticalSpeed = 2.0; } assert satisfy touchdown by lander; }

    requirement def Documented;
    requirement documented : Documented;
    abstract part free {
        variation part trans : T { variant man : T; variant auto : T; }
        assert satisfy documented by trans;
    }

    part def Powered { attribute power : Integer; }
    requirement def Limit { subject p : Powered; require constraint { p.power < 10 } }
    requirement limit : Limit;
    part pair {
        part slow : Powered { attribute :>> power = 20; }
        part fast : Powered { attribute :>> power = 5; }
        assert satisfy limit by slow;
        assert satisfy limit by fast;
    }
    part def Car { attribute mass : Integer = 5; requirement light { require constraint { mass < 10 } } assert satisfy light; }
    part def Truck { attribute mass : Integer = 50; requirement light { require constraint { mass < 10 } } assert satisfy light; }

    part def Engine { attribute power : Integer; assert constraint { power > 0 } }
    abstract part nested {
        variation part trans : T { variant man : T; variant auto : T; }
        part engine : Engine;
        assert constraint { trans == trans::man }
    }
}
`

func TestConfigureAppliesARequirementUnderItsAssumption(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	wants(t, run(t, s, "%solve Asserted::vacuous"), "✓ Part vacuous has values satisfying it", "Asserted::vacuous::x = 0  (declared)")
	wants(t, run(t, s, "%solve Asserted::within"), "✓ Part within has values satisfying it")
	wants(t, run(t, s, "%solve Asserted::beyond"), "✗ Part beyond has no values consistent with the value already fixed",
		"In the conflict: Asserted::beyond::x = 20",
		"Against: required condition not { x > 0; not { x < 10 } } of Bounded at ")
}

func TestConfigureBindsASatisfactionsSubject(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	wants(t, run(t, s, "%solve Asserted::soft"), "✓ Part soft has values satisfying it", "Asserted::soft::'lander.verticalSpeed' = 1.0  (declared)")
	wants(t, run(t, s, "%solve Asserted::hard"), "✗ Part hard has no values consistent with the value already fixed",
		"In the conflict: Asserted::hard::'lander.verticalSpeed' = 2.0",
		"Against: required condition { craft.verticalSpeed <= 1.5 } of Touchdown at ")
}

func TestConfigureStatesTheNestedAssertions(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	out := run(t, s, "%configure Asserted::nested all")
	wants(t, out, "✓ Abstract part nested permits 1 selection of variants, which are all of them")
	rejects(t, out, "Not in the query")
	plain := run(t, s, "%solve Asserted::within")
	rejects(t, plain, "Not in the query")
}

// A family whose only assertion holds vacuously constrains no variation point:
// every selection is permitted, and %configure says so rather than listing them.
func TestConfigureAFamilyWhoseAssertionsStateNoCondition(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	wants(t, run(t, s, "%configure Asserted::free all"),
		"error: Abstract part free: no variation point is read. Use %check Asserted::free for satisfiability")
}

func TestConfigureBindsEachSatisfactionToItsOwnSubject(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	wants(t, run(t, s, "%solve Asserted::pair"), "✗ Part pair has no values consistent with the values already fixed",
		"Asserted::pair::'slow.power' = 20  (declared)", "Asserted::pair::'fast.power' = 5  (declared)",
		"In the conflict: Asserted::pair::'slow.power' = 20")
}

func TestConfigureASatisfactionWithoutBy(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, assertedModel)
	wants(t, run(t, s, "%solve Asserted::Car"), "✓ Part def Car has values satisfying it")
	wants(t, run(t, s, "%solve Asserted::Truck"), "✗ Part def Truck has no values consistent with the value already fixed",
		"In the conflict: Asserted::Truck::mass = 50")
}

// A variation point named `'a::b'` beside a nested one reached as `a.b` are two
// variation points, and a variant named `'x::y'` is one variant: each is chosen
// by its own name and reported under it.
func TestConfigureTellsAQuotedVariationPointFromThePath(t *testing.T) {
	requireSolver(t)
	s := checkSession(t, `
package Fam {
    part def E;
    abstract part fam {
        variation part 'a::b' : E { variant 'x::y' : E; variant z : E; }
        part a { variation part b : E { variant p : E; variant q : E; } }
        assert constraint { ('a::b' == 'a::b'::z and a.b == a.b::p) xor ('a::b' == 'a::b'::'x::y' and a.b == a.b::q) }
    }
}
`)
	wants(t, run(t, s, "%configure Fam::fam all"),
		"✓ Abstract part fam permits 2 selections of variants, which are all of them",
		"Fam::fam::'a::b' = Fam::fam::'a::b'::z", "Fam::fam::'a.b' = Fam::fam::a::b::p",
		"Fam::fam::'a::b' = Fam::fam::'a::b'::'x::y'", "Fam::fam::'a.b' = Fam::fam::a::b::q")
	wants(t, run(t, s, "%configure Fam::fam 'a::b'='x::y'"),
		"✓ the chosen variants are consistent with Abstract part fam",
		"Fam::fam::'a::b' = Fam::fam::'a::b'::'x::y'  (chosen)", "Fam::fam::'a.b' = Fam::fam::a::b::q")
	wants(t, run(t, s, "%configure Fam::fam a.b=p"),
		"Fam::fam::'a.b' = Fam::fam::a::b::p  (chosen)", "Fam::fam::'a::b' = Fam::fam::'a::b'::z")
	wants(t, run(t, s, "%configure Fam::fam 'a::b'='x::y' a.b=p"),
		"✗ the chosen variants are not consistent with Abstract part fam")
	// The path names neither: no variation point here is the member b of a.
	if out, _, err := s.RunMeta("%configure Fam::fam a::b=p"); err == nil && !strings.Contains(strings.Join(out, "\n"), "a::b is not a variation point") {
		t.Errorf("%%configure a::b=p = %v, want the path refused", out)
	}
}
