package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A `#M` prefix on a dependency is an Annotation the dependency owns, so it is among the
// ownedAnnotations includeAsMember reads (KerML 8.3.4.13.4).
func TestSymbolStructureFilteredImportReadsPrefixMetadataOfDependency(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "prefix-dependency.sysml", `package S {
	metadata def Safety;
	package Model {
		part def A;
		part def B;
		#Safety dependency Tagged from A to B;
		dependency Plain from A to B;
		#Safety part def C;
	}
	package Bracket { import Model::*[@Safety]; }
	package Filtered { import Model::*; filter @Safety; }
	view exposed { expose Model::*; filter @Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "S")
	for _, carrier := range []string{"Bracket", "Filtered"} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		value, ok := e.Property(element, "Namespace", "importedMembership")
		if !ok || !value.Success {
			reason, _ := e.Explain(element, "Namespace", "importedMembership")
			t.Errorf("%s: Namespace::importedMembership is not served: %+v", carrier, reason)
			continue
		}
		var names []string
		for _, membership := range value.Values {
			member, ok := e.importedMember(membership.Membership)
			if !ok {
				t.Fatalf("%s: an imported membership has no member", carrier)
			}
			symbol, ok := structure.SymbolOf(member)
			if !ok || symbol == nil {
				t.Fatalf("%s: an imported member has no symbol", carrier)
			}
			names = append(names, symbol.Name)
		}
		if got := strings.Join(names, " "); got != "Tagged C" {
			t.Errorf("%s: imported members = %q, want %q", carrier, got, "Tagged C")
		}
	}
	view := structure.ElementFor(testSymbol(t, pkg.Scope, "exposed"))
	value, ok := e.Property(view, "ViewUsage", "exposedElement")
	if !ok || !value.Success {
		reason, _ := e.Explain(view, "ViewUsage", "exposedElement")
		t.Fatalf("ViewUsage::exposedElement is not served: %+v", reason)
	}
	var names []string
	for _, exposed := range value.Values {
		if symbol, ok := structure.SymbolOf(exposed.Element); ok && symbol != nil {
			names = append(names, symbol.Name)
		}
	}
	if got := strings.Join(names, " "); got != "Tagged C" {
		t.Errorf("exposed elements = %q, want %q", got, "Tagged C")
	}
}
