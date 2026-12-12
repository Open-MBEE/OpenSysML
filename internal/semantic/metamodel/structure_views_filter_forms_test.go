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
	assertFilterForms(t, `package V {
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
}`, []filterFormCase{
		{"byMetaclass", "r1"},
		{"byMetadata", "p1"},
		{"negated", "r1 p2"},
		{"bracket", "p1"},
	}, []filterFormCase{
		{"Imports", "p1 p2"},
		{"Filtered", "p1"},
	})
}

// With a metaclass test the candidate's metadata is not read, which a library element that
// owns metadata does not give.
func TestStructureFilterTestsTheMetaclassOfATaggedLibraryElement(t *testing.T) {
	assertFilterForms(t, `package V {
	view byDefinition { expose NPR7150::SWERequirements::SWE033; filter @@SysML::RequirementDefinition; }
	view byUsage { expose NPR7150::SWERequirements::SWE033; filter @SysML::RequirementUsage; }
	view negated { expose NPR7150::SWERequirements::SWE033; filter not @SysML::PartUsage; }
	view either { expose NPR7150::SWERequirements::SWE033; filter @SysML::RequirementDefinition or @SysML::PartUsage; }
	package Imports { import NPR7150::SWERequirements::SWE033; filter @SysML::RequirementDefinition; }
}`, []filterFormCase{
		{"byDefinition", "SWE033"},
		{"byUsage", ""},
		{"negated", "SWE033"},
		{"either", "SWE033"},
	}, []filterFormCase{
		{"Imports", "SWE033"},
	})
}

// The last of an element's metadata is an instance of its reflective metaclass (KerML
// 8.4.4.9.7), and every metaclass specializes Metaobjects::Metaobject (KerML 7.4.13).
func TestStructureFilterClassifiesTheMetaclassByALibraryType(t *testing.T) {
	assertFilterForms(t, `package V {
	metadata def Safety;
	package Model {
		requirement r1;
		part p1 { @Safety; }
		part p2;
	}
	view metaobject { expose Model::*; filter @@Metaobjects::Metaobject; }
	view object { expose Model::*; filter @Objects::Object; }
	view semantic { expose Model::*; filter @Metaobjects::SemanticMetadata; }
	view safety { expose Model::*; filter @Safety; }
	package Imports { import Model::*[@Metaobjects::Metaobject]; }
}`, []filterFormCase{
		{"metaobject", "r1 p1 p2"},
		{"object", "r1 p1 p2"},
		{"semantic", ""},
		{"safety", "p1"},
	}, []filterFormCase{
		{"Imports", "r1 p1 p2"},
	})
}

// A classification with no first operand has `self` for it (KerML 7.4.9.2), so stating
// `self` tests the same element.
func TestStructureFilterTakesAnExplicitSelf(t *testing.T) {
	assertFilterForms(t, `package V {
	metadata def Safety;
	package Model {
		requirement r1;
		part p1 { @Safety; }
		part p2;
	}
	view byMetadata { expose Model::*; filter self @ Safety; }
	view byMetaclass { expose Model::*; filter self @@ SysML::PartUsage; }
	view negated { expose Model::*; filter not (self @@ Safety); }
}`, []filterFormCase{
		{"byMetadata", "p1"},
		{"byMetaclass", "p1 p2"},
		{"negated", "r1 p2"},
	}, nil)
}

// An operand is `self` by its referent, not its name: a view's own feature named `self`
// is not the candidate, and a package gives the name no referent at all.
func TestStructureFilterRefusesAnOperandThatIsNotSelf(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "forms.sysml", `package V {
	metadata def Safety;
	package Model {
		part p1 { @Safety; }
		part p2;
	}
	view shadowed { part self; expose Model::*; filter self @ Safety; }
	package Imports { import Model::*; filter self @ Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	for carrier, property := range map[string][2]string{
		"shadowed": {"ViewUsage", "exposedElement"},
		"Imports":  {"Namespace", "importedMembership"},
	} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		if value, ok := e.Property(element, property[0], property[1]); ok && value.Success {
			t.Errorf("%s: %s is answered with %d values, want it unanswered", carrier, property[1], len(value.Values))
		}
	}
}

// filterFormCase is a view or package of package V and the members it answers, in order.
type filterFormCase struct{ carrier, want string }

// assertFilterForms checks the exposedElement of each view and the importedMembership of
// each package of package V in source.
func assertFilterForms(t *testing.T, source string, views, packages []filterFormCase) {
	t.Helper()
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "forms.sysml", source)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	name := func(carrier string, member Element) string {
		symbol := member.Symbol
		if symbol == nil {
			symbol, _ = structure.SymbolOf(member)
		}
		if symbol == nil {
			t.Fatalf("%s: a member has no symbol", carrier)
		}
		return symbol.Name
	}
	for _, c := range views {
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
	for _, c := range packages {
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
