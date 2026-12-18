package view

import (
	"strings"
	"testing"
)

// The model of the report: a package declares both the actions and the
// successions between them, and an ActionFlowView exposes the package's content.
const packageSuccessionModel = `package ActionPkg {
	action def IsStreaming;
	action def TriggerRecord;
	action def StoreVideo;

	action isStreaming : IsStreaming;
	action triggerRecord : TriggerRecord;
	action storeVideo : StoreVideo;

	first isStreaming then triggerRecord;
	first triggerRecord then storeVideo;
}
package ActionViewPkg {
	private import StandardViewDefinitions::*;
	private import ActionPkg::**;

	view def ActionView :> ActionFlowView {
	}
	view actionView : ActionView {
		expose ActionPkg::**;
	}
}`

// successionsOf lists the succession edges of a rendering as `from -> to [label]`
// over the names of the roots they join.
func successionsOf(t *testing.T, rendering *Rendering) []string {
	t.Helper()
	var out []string
	for _, edge := range rendering.Edges {
		if edge.Kind != EdgeSuccession {
			continue
		}
		from, to := rootIndex(rendering, edge.From), rootIndex(rendering, edge.To)
		if from < 0 || to < 0 {
			t.Fatalf("succession %+v joins no two roots", edge)
		}
		line := rendering.Roots[from].Name + " -> " + rendering.Roots[to].Name
		if edge.Label != "" {
			line += " [" + edge.Label + "]"
		}
		out = append(out, line)
	}
	return out
}

// A package's successions between its own action usages are drawn between the
// actions an ActionFlowView exposes, in every form the rendering is written in.
func TestActionFlowViewDrawsPackageOwnedSuccessions(t *testing.T) {
	rendering := renderSource(t, "ActionViewPkg::actionView", packageSuccessionModel)
	want := []string{"ActionPkg::isStreaming -> ActionPkg::triggerRecord", "ActionPkg::triggerRecord -> ActionPkg::storeVideo"}
	if got := successionsOf(t, rendering); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("successions = %q, want %q (notices %v)", got, want, rendering.Notices)
	}
	for _, edge := range rendering.Edges {
		if edge.ElementID == "" || !edge.Origin.Located() {
			t.Errorf("succession %+v carries no element id or origin", edge)
		}
	}
	bare := *rendering
	bare.Edges = nil
	for _, form := range []Form{FormPlantUML, FormDot, FormMermaid, FormD2} {
		text, err := rendering.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		without, err := bare.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if strings.Count(text, "\n") < strings.Count(without, "\n")+2 {
			t.Errorf("%s does not draw the two successions:\n%s", form, text)
		}
	}
}

// A part's successions are drawn as a package's: a named one is labelled, one with
// an undrawn end is left out, and an action's own are still drawn once.
func TestActionFlowViewDrawsPartOwnedSuccessions(t *testing.T) {
	const model = `package M {
	private import StandardViewDefinitions::*;
	part def Camera {
		action focus;
		action shoot;
		action store;
		succession ready first focus then shoot;
		first shoot then store;
	}
	action def Other { action x; action y; first x then y; }
	view all : ActionFlowView { expose Camera::**; }
	view some : ActionFlowView { expose Camera::focus; expose Camera::store; expose Other::x; expose Other::y; }
}`
	all := renderSource(t, "M::all", model)
	want := []string{"M::Camera::focus -> M::Camera::shoot [ready]", "M::Camera::shoot -> M::Camera::store"}
	if got := successionsOf(t, all); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("successions = %q, want %q (notices %v)", got, want, all.Notices)
	}
	some := renderSource(t, "M::some", model)
	want = []string{"M::Other::x -> M::Other::y"}
	if got := successionsOf(t, some); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("successions = %q, want %q (notices %v)", got, want, some.Notices)
	}
}

// A positional `then`, a calculation end and a feature-chain end: the first two
// are drawn between the roots they name, the last orders another feature's
// actions and is not drawn on the type.
func TestActionFlowViewNamespaceSuccessionForms(t *testing.T) {
	const model = `package M {
    private import StandardViewDefinitions::*;
    part def Rig {
        action a;
        then action b;
        calc c;
        first b then c;
    }
    part rig : Rig;
    succession first rig.c then rig.a;
    part def Host {
        part inner : Rig;
        action last;
        then inner.a;
        first inner.b then last;
    }
    view w : ActionFlowView { expose Rig::**; expose Host::last; }
    view v : ActionFlowView { expose Rig::**; }
}
`
	want := []string{"M::Rig::a -> M::Rig::b", "M::Rig::b -> M::Rig::c"}
	rendering := renderSource(t, "M::v", model)
	if got := successionsOf(t, rendering); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("successions = %q, want %q (notices %v)", got, want, rendering.Notices)
	}
	if got := successionsOf(t, renderSource(t, "M::w", model)); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("successions with chained ends exposed = %q, want %q", got, want)
	}
}
