package repl

import (
	"strings"
	"testing"
)

// linkedFixture has reader reach endpoint through edge, a general and its one subsetter,
// two parts a binding makes one, and requirements and a view asking about them.
const linkedFixture = `package Probe {
    part def Leaf {}
    part def Link { ref part leaf : Leaf; }
    part def View { ref part link : Link; }
    part endpoint : Leaf { assert constraint Endpoint { true } }
    part edge : Link { ref part :>> leaf = endpoint; assert constraint Points { true } }
    part reader : View { ref part :>> link = edge; assert constraint Reads { link.leaf != endpoint } }

    part general : Leaf { assert constraint General { true } }
    part special :> general { assert constraint Special { true } }
    part toSpecial : Link { ref part :>> leaf = special; assert constraint Reads { leaf != general } }

    part one : Leaf { assert constraint One { true } }
    part other : Leaf { assert constraint Other { true } }
    bind one = other;
    part toOne : Link { ref part :>> leaf = one; assert constraint Reads { leaf != other } }

    requirement def LeafSpec { subject l : Leaf; require constraint { true } }
    requirement def LinkSpec { subject k : Link; require constraint { k.leaf == k.leaf } }
    requirement def ViewSpec { subject v : View; require constraint { v.link.leaf != endpoint } }
    package Satisfied {
        requirement leafSpec : LeafSpec;
        requirement linkSpec : LinkSpec;
        requirement viewSpec : ViewSpec;
        satisfy linkSpec by edge;
        satisfy leafSpec by endpoint;
        satisfy viewSpec by reader;
    }

    concern def LinkConcern { subject k : Link; require constraint { k.leaf == k.leaf } }
    concern def LeafConcern { subject l : Leaf; require constraint { true } }
    concern def ReaderConcern { subject v : View; require constraint { v.link.leaf != endpoint } }
    viewpoint def Perspective {
        frame concern links : LinkConcern;
        frame concern leaves : LeafConcern;
        frame concern readers : ReaderConcern;
    }
    view def Structure { satisfy requirement structure : Perspective; }
    view report : Structure { expose edge; expose endpoint; expose reader; }
}
`

// TestValidateReusesTheObjectAUsageDenotes checks that %validate is about the object a read of
// the usage reaches: one a reference, a subsetting usage or a binding already made.
func TestValidateReusesTheObjectAUsageDenotes(t *testing.T) {
	for _, tc := range []struct{ name, targets string }{
		{"reached by reference", "edge endpoint reader"},
		{"subsetted, general first", "general special toSpecial"},
		{"subsetted, special first", "special general toSpecial"},
		{"bound", "one other toOne"},
		{"bound, other first", "other one toOne"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSource(t, linkedFixture)
			var out string
			for _, target := range strings.Fields(tc.targets) {
				out = run(t, s, "%validate Probe::"+target)
			}
			wants(t, out, "✗ assert constraint Reads fails")
		})
	}
}

// TestValidateReusesAnObjectAnExpressionReached checks that an expression naming the usage
// first leaves %validate the same object.
func TestValidateReusesAnObjectAnExpressionReached(t *testing.T) {
	s := loadSource(t, linkedFixture)
	run(t, s, "%instantiate Probe::edge")
	wants(t, run(t, s, "%eval Probe::edge.leaf == Probe::endpoint"), "true")
	run(t, s, "%validate Probe::endpoint")
	wants(t, run(t, s, "%eval Probe::edge.leaf == Probe::endpoint"), "true")
}

// TestInstantiateStillMakesADistinctObject checks that %instantiate of a usage already
// reached by reference makes another object.
func TestInstantiateStillMakesADistinctObject(t *testing.T) {
	s := loadSource(t, linkedFixture)
	run(t, s, "%validate Probe::reader")
	wants(t, run(t, s, "%eval Probe::edge.leaf == Probe::endpoint"), "true")
	run(t, s, "%instantiate Probe::endpoint")
	wants(t, run(t, s, "%eval Probe::edge.leaf == Probe::endpoint"), "false")
}

// TestSatisfyReusesAReferencedSubject checks that %satisfy is about the subject an earlier
// assertion already reached by reference.
func TestSatisfyReusesAReferencedSubject(t *testing.T) {
	s := loadSource(t, linkedFixture)
	wants(t, run(t, s, "%satisfy"), "✓ satisfy leafSpec by endpoint holds", "✗ satisfy viewSpec by reader fails")
}

// TestViewConcernsReuseAReferencedElement checks that a report judges its concerns on one
// object per exposed element, one an earlier concern reached by reference included.
func TestViewConcernsReuseAReferencedElement(t *testing.T) {
	s := loadSource(t, linkedFixture)
	wants(t, run(t, s, "%view Probe::report"), "concern links: conforms", "concern readers: violated")
}

// TestValidateReportsAUsageThatDenotesTooManyObjects checks that a usage its subsetters give
// more objects than it admits has no verdict, as a read of it has no value.
func TestValidateReportsAUsageThatDenotesTooManyObjects(t *testing.T) {
	s := loadSource(t, `package Probe {
    part def Leaf {}
    part general : Leaf [1] { assert constraint General { true } }
    part left :> general;
    part right :> general;
}
`)
	const violation = "multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1"
	wants(t, run(t, s, "%eval Probe::general == Probe::general"), violation)
	wants(t, run(t, s, "%validate Probe::general"), violation)
}

// TestACheckKeepsTheObjectsAUsageDenotes checks that a check of a usage denoting several objects,
// or none, is made on an object of its own and leaves the usage denoting what it did.
func TestACheckKeepsTheObjectsAUsageDenotes(t *testing.T) {
	const model = `package Probe {
    private import SequenceFunctions::*;
    part def Leaf {}
    part many : Leaf { assert constraint Many { true } }
    part m1 :> many;
    part m2 :> many;
    abstract part empty : Leaf { assert constraint Empty { true } }
    ref part sub :> empty;
    requirement def LeafSpec { subject l : Leaf; require constraint { true } }
    requirement leafSpec : LeafSpec;
    satisfy leafSpec by many;
}
`
	const none = "multiplicity violation: denotes 0 occurrences, not one"
	for _, tc := range []struct{ name, command, holds, query, want string }{
		{"several, size", "%validate Probe::many", "Probe::many is valid", "SequenceFunctions::size(Probe::many)", "= 2"},
		{"several, member", "%validate Probe::many", "Probe::many is valid", "SequenceFunctions::includes(Probe::many, Probe::m1)", "= true"},
		{"several, satisfy", "%satisfy", "satisfy leafSpec by many holds", "SequenceFunctions::size(Probe::many)", "= 2"},
		{"none", "%validate Probe::empty", "Probe::empty is valid", "SequenceFunctions::size(Probe::empty)", none},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSource(t, model)
			wants(t, run(t, s, "%eval "+tc.query), tc.want)
			wants(t, run(t, s, tc.command), tc.holds)
			wants(t, run(t, s, "%eval "+tc.query), tc.want)

			unread := loadSource(t, model)
			wants(t, run(t, unread, tc.command), tc.holds)
			wants(t, run(t, unread, "%eval "+tc.query), tc.want)
		})
	}
}

// TestAReferenceAndAnEmptyUsageAgreeAfterACheck checks that a reference first read by a behavior of
// the object a check makes for a usage denoting none answers as the usage does, not with that object.
func TestAReferenceAndAnEmptyUsageAgreeAfterACheck(t *testing.T) {
	const model = `package Probe {
    part def Leaf { attribute x = 1; }
    abstract part empty : Leaf {
        attribute n = 0;
        assert constraint Empty { true }
        perform action boot { first start; then assign n := saved.x; then done; }
    }
    ref part sub :> empty;
    ref part saved : Leaf = empty;
}
`
	const none = "multiplicity violation: denotes 0 occurrences, not one"
	s := loadSource(t, model)
	wants(t, run(t, s, "%validate Probe::empty"), "Probe::empty is valid")
	for _, query := range []string{"Probe::saved.x", "Probe::empty.x"} {
		wants(t, run(t, s, "%eval "+query), none)
	}
}
