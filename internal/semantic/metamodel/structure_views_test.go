package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// The properties ViewDefinition, ViewUsage, ViewpointDefinition and ViewpointUsage derive
// (SysML 8.3.26.7 to 8.3.26.11) are served over a declared model.
func TestSymbolStructureServesViewAndViewpointProperties(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "views.sysml", `package V {
	metadata def Safety;
	part def Stakeholder;
	package Model {
		part def Brake { @Safety; }
		part def Seat;
		package Inner { part def Pedal { @Safety; } }
	}
	concern def Clarity { stakeholder who : Stakeholder; }
	concern def Sharper :> Clarity;
	concern clear : Sharper { stakeholder reader : Stakeholder; }
	viewpoint def VPD { frame concern c1 : Clarity; }
	viewpoint def Unframed;
	concern typed : Sharper;
	viewpoint vpu : VPD { frame clear; }
	viewpoint both { frame clear; frame typed; }
	rendering def RD;
	rendering shared : RD;
	view def VD {
		viewpoint sat : VPD;
		ref viewpoint referenced : VPD;
		requirement plain;
		filter @Safety;
		view sub;
		part notAView;
		render shared;
	}
	view def Bare;
	view vw : VD {
		expose Model::*;
		viewpoint also : VPD;
		render rendering own : RD;
	}
	view inheriting : VD { expose Model::**; }
	view unfiltered : Bare { expose Model::*; expose Model::Seat; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	var describe func(value Value) string
	describe = func(value Value) string {
		switch value.Kind {
		case SequenceValue:
			parts := make([]string, 0, len(value.Values))
			for _, v := range value.Values {
				parts = append(parts, describe(v))
			}
			return "[" + strings.Join(parts, " ") + "]"
		case ElementValue:
			class, _ := structure.Metaclass(value.Element)
			if sym, ok := structure.SymbolOf(value.Element); ok && sym != nil && sym.Name != "" {
				return symbols.FQNOf(sym)
			}
			if sym := value.Element.Symbol; sym != nil && sym.Name != "" {
				return symbols.FQNOf(sym)
			}
			return "<" + class + ">"
		case NullValue:
			return "null"
		}
		return "?"
	}
	cases := []struct{ carrier, class, property, want string }{
		{"VD", "ViewDefinition", "satisfiedViewpoint", "[V::VD::sat]"},
		{"VD", "ViewDefinition", "view", "[V::VD::sub Views::View::self Views::View::subviews]"},
		{"VD", "ViewDefinition", "viewCondition", "[<OperatorExpression>]"},
		// ViewRenderingMembership::referencedRendering serves the owned RenderingUsage,
		// which `render shared;` names after the rendering it subsets.
		{"VD", "ViewDefinition", "viewRendering", "V::VD::shared"},
		{"Bare", "ViewDefinition", "satisfiedViewpoint", "[]"},
		{"Bare", "ViewDefinition", "viewCondition", "[]"},
		{"Bare", "ViewDefinition", "viewRendering", "null"},
		{"vw", "ViewUsage", "satisfiedViewpoint", "[V::vw::also]"},
		{"vw", "ViewUsage", "viewCondition", "[]"},
		{"vw", "ViewUsage", "viewRendering", "V::vw::own"},
		// The definition's filter is an inherited viewCondition of includeAsExposed.
		{"vw", "ViewUsage", "exposedElement", "[V::Model::Brake]"},
		{"inheriting", "ViewUsage", "viewRendering", "V::VD::shared"},
		{"inheriting", "ViewUsage", "satisfiedViewpoint", "[]"},
		{"inheriting", "ViewUsage", "exposedElement", "[V::Model::Brake V::Model::Inner::Pedal]"},
		{"unfiltered", "ViewUsage", "exposedElement", "[V::Model::Brake V::Model::Seat V::Model::Inner]"},
		{"unfiltered", "ViewUsage", "viewRendering", "null"},
		{"VPD", "ViewpointDefinition", "viewpointStakeholder", "[V::Clarity::who]"},
		{"Unframed", "ViewpointDefinition", "viewpointStakeholder", "[]"},
		// RequirementUsage::stakeholderParameter of a framed concern is the list read here.
		{"vpu", "ViewpointUsage", "viewpointStakeholder", "[V::clear::reader]"},
		{"both", "ViewpointUsage", "viewpointStakeholder", "[V::clear::reader V::Clarity::who]"},
		{"typed", "RequirementUsage", "stakeholderParameter", "[V::Clarity::who]"},
		{"clear", "RequirementUsage", "stakeholderParameter", "[V::clear::reader]"},
	}
	for _, c := range cases {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, c.carrier))
		value, ok := e.Property(element, c.class, c.property)
		if !ok || !value.Success {
			reason, _ := e.Explain(element, c.class, c.property)
			t.Errorf("%s: %s::%s is not served: %+v", c.carrier, c.class, c.property, reason)
			continue
		}
		if got := describe(value); got != c.want {
			t.Errorf("%s: %s::%s = %s, want %s", c.carrier, c.class, c.property, got, c.want)
		}
	}
}
