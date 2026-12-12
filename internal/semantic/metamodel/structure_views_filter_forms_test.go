package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A view with no viewCondition exposes a library element that owns metadata: with no
// condition to evaluate, includeAsExposed reads no metadata (SysML 8.3.26.11).
func TestExposedElementKeepsATaggedLibraryElementWithoutAFilter(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "views.sysml", `package V {
	view one { expose NPR7150::SWERequirements::SWE033; }
	view all { expose NPR7150::SWERequirements::*; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	for _, carrier := range []string{"one", "all"} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		value, ok := e.Property(element, "ViewUsage", "exposedElement")
		if !ok || !value.Success {
			reason, _ := e.Explain(element, "ViewUsage", "exposedElement")
			t.Errorf("%s: exposedElement is not served: %+v", carrier, reason)
			continue
		}
		found := false
		for _, exposed := range value.Values {
			if symbol := exposed.Element.Symbol; symbol != nil && symbol.Name == "SWE033" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: exposedElement does not hold SWE033 among its %d elements", carrier, len(value.Values))
		}
	}
}

// `@@T` in a filter condition tests the metadata `@T` tests (KerML 7.4.9.2: its operand
// is the candidate's metadata, the annotations then the reflective metaobject).
func TestStructureFilterEvaluatesMetaclassification(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "metaclassify.sysml", `package V {
	metadata def Safety;
	metadata def Critical :> Safety;
	package Model {
		requirement r1;
		part p1 { @Critical; }
		part p2;
	}
	metadata Safety about Model::p2;
	view byMetaclass { expose Model::*; filter @@SysML::RequirementUsage; }
	view byMetadata { expose Model::*; filter @@Safety; }
	view negated { expose Model::*; filter not @@Safety; }
	view bracket { expose Model::*[@@Safety]; }
	package Imports { import Model::*[@@SysML::PartUsage]; }
	package Filtered { import Model::*; filter @@Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	name := func(carrier string, member Element) string {
		symbol, ok := structure.SymbolOf(member)
		if !ok || symbol == nil {
			t.Fatalf("%s: a member has no symbol", carrier)
		}
		return symbol.Name
	}
	for _, c := range []struct{ carrier, want string }{
		{"byMetaclass", "r1"},
		{"byMetadata", "p1"},
		{"negated", "r1 p2"},
		{"bracket", "p1"},
	} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, c.carrier))
		value, ok := e.Property(element, "ViewUsage", "exposedElement")
		if !ok || !value.Success {
			reason, _ := e.Explain(element, "ViewUsage", "exposedElement")
			t.Errorf("%s: exposedElement is not served: %+v", c.carrier, reason)
			continue
		}
		var names []string
		for _, exposed := range value.Values {
			names = append(names, name(c.carrier, exposed.Element))
		}
		if got := strings.Join(names, " "); got != c.want {
			t.Errorf("%s: exposed elements = %q, want %q", c.carrier, got, c.want)
		}
	}
	for _, c := range []struct{ carrier, want string }{
		{"Imports", "p1 p2"},
		{"Filtered", "p1"},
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
			names = append(names, name(c.carrier, member))
		}
		if got := strings.Join(names, " "); got != c.want {
			t.Errorf("%s: imported members = %q, want %q", c.carrier, got, c.want)
		}
	}
}
