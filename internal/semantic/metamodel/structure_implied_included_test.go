package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const impliedIncludedModel = `package P {
	part def Vehicle { attribute mass : ScalarValues::Real = 1.0; part wheel[4]; }
	part car : Vehicle { attribute redefines mass = 2.0; }
	calc def Inc { in x : ScalarValues::Real; x + 1 }
	action def Run { in c : ScalarValues::Boolean; action a; action b; first a then b; }
}`

// impliedIncludedCounts counts the model's implied relationships and its elements with isImpliedIncluded,
// checking validateElementIsImpliedIncluded on each element reached through its owned ones.
func impliedIncludedCounts(t *testing.T, newModel func(*resolve.Resolver) *semantics.Model) (implied, included int) {
	t.Helper()
	const name = "implied_included.sysml"
	p := parser.New(source.New(name, []byte(impliedIncludedModel)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	index := libs.NewModelIndex()
	index.AddDocumentWithKind(name, root, source.KindSysML)
	resolver := resolve.New(index)
	model := newModel(resolver)
	resolver.SetModel(model)
	resolver.ResolveDocument(name, root)
	e := New(resolver, model, Options{Structure: NewSymbolStructure(resolver, model)})
	pkg := testSymbol(t, index.DocumentRoot(name), "P")
	seen := map[Element]bool{}
	var walk func(Element)
	walk = func(element Element) {
		if seen[element] {
			return
		}
		seen[element] = true
		owns := false
		for _, rel := range valueElements(t, testProperty(t, e, element, "Element", "ownedRelationship")) {
			if value := testProperty(t, e, rel, "Relationship", "isImplied"); value.Boolean {
				owns = true
				implied++
			}
			walk(rel)
		}
		isIncluded := testProperty(t, e, element, "Element", "isImpliedIncluded").Boolean
		if isIncluded {
			included++
		}
		if owns && !isIncluded {
			t.Errorf("validateElementIsImpliedIncluded: %#v owns an implied relationship and is not isImpliedIncluded", element)
		}
		for _, owned := range valueElements(t, testProperty(t, e, element, "Element", "ownedElement")) {
			walk(owned)
		}
	}
	walk(ElementOf(pkg))
	return implied, included
}

// A default model states neither flag; one including implied relationships owns them through the
// reflective structure and is complete wherever it owns one (KerML 8.3.2.1.2).
func TestSymbolStructureStatesImpliedRelationshipsOnlyWhereIncluded(t *testing.T) {
	if implied, included := impliedIncludedCounts(t, semantics.NewModel); implied != 0 || included != 0 {
		t.Errorf("a default model has %d implied relationships and %d elements including them", implied, included)
	}
	implied, included := impliedIncludedCounts(t, func(r *resolve.Resolver) *semantics.Model {
		m := semantics.NewModel(r)
		m.IncludeImpliedRelationships()
		return m
	})
	if implied == 0 || included == 0 {
		t.Errorf("a model including implied relationships has %d of them and %d elements including them", implied, included)
	}
}
