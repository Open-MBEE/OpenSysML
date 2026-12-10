package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const acceptPayloadDirectionModel = `package P {
	attribute def Sig;
	part def Sys {
		port t;
		action msg {
			action acc accept r : Sig via t;
			action bare accept Sig;
			action written subsets Actions::acceptActions {
				inout ref r : Sig redefines Actions::AcceptAction::payload;
			}
		}
		state s {
			state a; state b;
			transition tr first a accept x : Sig via t then b;
			transition tu first b accept Sig then a;
			transition tw first a accept when true then b;
		}
	}
}`

// The payload parameter of an accept action is `inout` and redefines the payload of
// Actions::AcceptAction (SysML 8.4.13.6; 8.3.17.2 validateAcceptActionUsageParameters).
func TestAcceptPayloadIsInoutAndRedefinesLibraryPayload(t *testing.T) {
	builds := map[string]func(*testing.T, string) (*Model, *symbols.Scope){
		"walked": buildModelWithStdlib, "unwalked": buildModelWithStdlibUnwalked,
	}
	const payload = "Actions::AcceptMessageAction::payload"
	for build, model := range builds {
		m, root := model(t, acceptPayloadDirectionModel)
		payloads := map[string]*symbols.Symbol{
			"acc::r":     nestedSym(t, root, "P::Sys::msg::acc::r"),
			"written::r": nestedSym(t, root, "P::Sys::msg::written::r"),
		}
		params := m.controlParameters(nestedSym(t, root, "P::Sys::msg::bare"))
		if len(params) == 0 {
			t.Fatalf("%s: the bare accept has no payload parameter", build)
		}
		payloads["bare"] = params[0]
		for _, name := range []string{"tr", "tu", "tw"} {
			parts := m.transitionPartsOf(nestedSym(t, root, "P::Sys::s::"+name))
			if parts == nil || parts.payload == nil {
				t.Fatalf("%s: the transition %s has no trigger payload", build, name)
			}
			payloads[name] = parts.payload
		}
		for name, sym := range payloads {
			if got, ok := ReflectiveDirection(sym); !ok || got != ast.DirInOut {
				t.Errorf("%s: %s: direction is %v (%v), want inout", build, name, got, ok)
			}
			redefined := append(m.RedefinedFeatures(sym), m.ImpliedRedefinitions(sym)...)
			if got := fqnsOf(m, redefined); got != payload {
				t.Errorf("%s: %s: redefines %v, want %s", build, name, got, payload)
			}
		}
	}
}
