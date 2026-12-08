package symbolfacts

import (
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// shadowingModel declares names the standard library declares too: a root-level
// type named like the Items package, and a Parts::Part of its own.
const shadowingModel = `
part def Base {
	action inherited { first start; then done; }
}
part def Items :> Base;

package Parts {
	part def Core {
		action run { first start; then done; }
	}
	part def Part :> Core;
}
`

// modelWithLibrary indexes one document over the standard library, as every
// frontend does, and returns the index with a context over it.
func modelWithLibrary(t testing.TB, text string) (*symbols.Index, *Context) {
	t.Helper()
	base, _ := libs.SharedLibrary()
	idx := symbols.NewOverlay(base)
	file := source.New("model.sysml", []byte(text))
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("fixture does not parse: %v", p.Diagnostics)
	}
	idx.AddDocument("model.sysml", root)
	idx.ExpandWildcardImports()
	sc := NewContext(idx)
	sc.Positional = NewPositional(idx, func() []PositionalDocument {
		return []PositionalDocument{{File: file, Root: root, Scope: idx.DocumentRoot("model.sysml")}}
	})
	return idx, sc
}

func TestMemberChainPrefersTheModelOverALibraryHomonym(t *testing.T) {
	idx, sc := modelWithLibrary(t, shadowingModel)
	for _, tc := range []struct{ id, declaredUnder string }{
		{"Items::inherited", "Base::inherited"},
		{"Parts::Part::run", "Parts::Core::run"},
	} {
		sym, fqn := MemberChain(idx, sc.Semantics, tc.id)
		if sym == nil {
			t.Errorf("MemberChain(%q) found nothing; want %s", tc.id, tc.declaredUnder)
			continue
		}
		if fqn != tc.declaredUnder || idx.Library(sym) {
			t.Errorf("MemberChain(%q) = %s (library %v); want the model's %s", tc.id, fqn, idx.Library(sym), tc.declaredUnder)
		}
		if syms := LookupNamedMember(idx, sc.Semantics, tc.id); len(syms) != 1 || syms[0] != sym {
			t.Errorf("LookupNamedMember(%q) = %d symbols; want the one MemberChain found", tc.id, len(syms))
		}
	}
}

// A name below a model declaration of a library package's name is the model's to read, as a
// reference by it resolves (KerML 8.2.3.5): the library's member of that name is not reached.
func TestMemberChainDoesNotReachTheLibraryBelowANameTheModelDeclares(t *testing.T) {
	idx, sc := modelWithLibrary(t, shadowingModel)
	// The model's Items is a part def with no Item, and its Parts declares no parts.
	for _, id := range []string{"Items::Item::timeSlices", "Parts::parts::timeSlices"} {
		if sym, fqn := MemberChain(idx, sc.Semantics, id); sym != nil {
			t.Errorf("MemberChain(%q) = %q (library %v); want nothing", id, fqn, idx.Library(sym))
		}
	}
	// A name whose root the model does not declare still reaches the library.
	sym, fqn := MemberChain(idx, sc.Semantics, "Occurrences::Occurrence::timeSlices")
	if sym == nil || !idx.Library(sym) || fqn != "Occurrences::Occurrence::timeSlices" {
		t.Errorf("MemberChain(Occurrences::Occurrence::timeSlices) = %v (%q); want the library member", sym != nil, fqn)
	}
}

func TestMemberChainRejectsANameTheModelDeclaresTwice(t *testing.T) {
	idx, sc := modelWithLibrary(t, `
part def Base { action inherited { first start; then done; } }
part def Twice :> Base;
part def Twice :> Base;
`)
	if sym, fqn := MemberChain(idx, sc.Semantics, "Twice::inherited"); sym != nil {
		t.Errorf("MemberChain resolved an ambiguous prefix to %q", fqn)
	}
}

func TestMemberChainDoesNotWalkAroundADuplicateThroughItsPackage(t *testing.T) {
	idx, sc := modelWithLibrary(t, `
package Demo {
	part def A { action run { first start; then done; } }
	part def B { action run { first start; then done; } }
	part def Part :> A;
	part def Part :> B;
}
`)
	// Demo::Part is declared twice; the walk from the one Demo must not pick
	// either Part for it.
	if sym, fqn := MemberChain(idx, sc.Semantics, "Demo::Part::run"); sym != nil {
		t.Errorf("MemberChain resolved Demo::Part::run through the package to %q", fqn)
	}
}

// A return named by the parameter its position redefines is looked up under its
// qualified name in either spelling: the unquoted one Identity answers or the quoted one.
func TestLookupFindsAPositionallyNamedReturnInEitherSpelling(t *testing.T) {
	_, sc := modelWithLibrary(t, "package M;")
	plain := sc.Lookup("BaseFunctions::@::result")
	if len(plain) != 1 || sc.Identity(plain[0]) != "BaseFunctions::@::result" {
		t.Fatalf("Lookup(BaseFunctions::@::result) = %v, want the return of @", plain)
	}
	quoted := sc.Lookup("BaseFunctions::'@'::result")
	if len(quoted) != 1 || quoted[0] != plain[0] {
		t.Fatalf("Lookup(BaseFunctions::'@'::result) = %v, want the same return", quoted)
	}
}

// An id-only read takes an id exactly as reported: the quoted spelling of an owner is not found,
// and the refusal names the id the element is reported under.
func TestLookupIDNamesTheRecordedSpellingOfAQuotedID(t *testing.T) {
	_, sc := modelWithLibrary(t, "package 'HL Requirements' { part def A; part def B; part; part '@1'; }")
	for _, tc := range []struct{ id, recorded string }{
		{"'HL Requirements'::@2", "HL Requirements::@2"},
		{"'HL Requirements'::A", "HL Requirements::A"},
		{"'HL Requirements'::'@1'", "HL Requirements::'@1'"},
	} {
		if syms := sc.LookupID(tc.id); len(syms) > 0 {
			t.Errorf("LookupID(%s) found %d element(s), want none: an id is read as reported", tc.id, len(syms))
		}
		var unrecorded *UnrecordedIDError
		if err := sc.UnrecordedID(tc.id); !errors.As(err, &unrecorded) || unrecorded.Recorded != tc.recorded {
			t.Errorf("UnrecordedID(%s) = %v, want an UnrecordedIDError naming %s", tc.id, err, tc.recorded)
		}
		if len(sc.LookupID(tc.recorded)) != 1 {
			t.Errorf("LookupID(%s) did not find the element", tc.recorded)
		}
		if err := sc.UnrecordedID(tc.recorded); err != nil {
			t.Errorf("UnrecordedID(%s) = %v, want nil for the reported id", tc.recorded, err)
		}
	}
	for _, id := range []string{"'HL Requirements'::@9", "'No Such'::@0", "'HL Requirements'::Missing", "HL Requirements::@9"} {
		if err := sc.UnrecordedID(id); err != nil {
			t.Errorf("UnrecordedID(%s) = %v, want nil: no element is reported under either spelling", id, err)
		}
	}
}
