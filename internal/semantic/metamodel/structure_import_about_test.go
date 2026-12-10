package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// includeAsMember reads the imported element's ownedAnnotation (KerML 8.3.4.13.4): metadata
// stated `about` an element is not owned by it, so it does not pass a filter.
func TestSymbolStructureFilteredImportRefusesAboutMetadata(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "about-import.sysml", `package S {
	metadata def Safety;
	package Model {
		part def A { @Safety; }
		part def D;
	}
	metadata Safety about Model::D;
	package Bracket { import Model::*[@Safety]; }
	package Filtered { import Model::*; filter @Safety; }
	package Plain { import Model::*; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "S")
	for _, c := range []struct{ carrier, want string }{
		{"Bracket", "A"},
		{"Filtered", "A"},
		{"Plain", "A D"},
	} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, c.carrier))
		value, ok := e.Property(element, "Namespace", "importedMembership")
		if !ok || !value.Success {
			reason, _ := e.Explain(element, "Namespace", "importedMembership")
			t.Errorf("%s: Namespace::importedMembership is not served: %+v", c.carrier, reason)
			continue
		}
		var names []string
		for _, membership := range value.Values {
			member, ok := e.importedMember(membership.Membership)
			if !ok {
				t.Fatalf("%s: an imported membership has no member", c.carrier)
			}
			symbol, ok := structure.SymbolOf(member)
			if !ok || symbol == nil {
				t.Fatalf("%s: an imported member has no symbol", c.carrier)
			}
			names = append(names, symbol.Name)
		}
		if got := strings.Join(names, " "); got != c.want {
			t.Errorf("%s: imported members = %q, want %q", c.carrier, got, c.want)
		}
	}
}
