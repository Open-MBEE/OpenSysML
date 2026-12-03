package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// TestSetRouteRefusesAnNaryDot states a Route about a connection def of three ends in the view
// drawing it as a dot and segments: no rendering follows it, so the edit is refused, not written.
func TestSetRouteRefusesAnNaryDot(t *testing.T) {
	const exposes = "expose Tri; expose Bi; expose A; expose B; expose C;"
	for _, c := range []struct{ name, views, in string }{
		{"the view rendered", "view n : GeneralView { " + exposes + " }", "P::n"},
		{"a nested view", "view v : GeneralView { view n : GeneralView { " + exposes + " } }", "P::v::n"},
		{"a nested view of another kind", "view v : GeneralView { view n : GridView { " + exposes + " } }", "P::v::n"},
		{"a view already stating one", "view n : GeneralView { " + exposes + " metadata Route about Tri { points = (10, 10); } }", "P::n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := loadContent(t, "model.sysml", `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def A; part def B; part def C;
	connection def Tri { end part a : A; end part b : B; end part c : C; }
	connection def Bi { end part a : A; end part b : B; }
	`+c.views+`
}
`)
			route := &semantics.Route{Points: []semantics.Waypoint{{X: 150, Y: 80}}}
			res, err := Apply(m, []Operation{SetRoute("P::Tri", c.in, route)})
			if err == nil || !strings.Contains(err.Error(), "as a dot with a segment to each of its ends, which no Route steers") {
				t.Errorf("a Route about the dot: %v, want it refused as one nothing steers; wrote:\n%s", err, res.Content)
			}
			if _, err := Apply(m, []Operation{SetRoute("P::Tri", c.in, nil)}); err != nil && strings.Contains(c.views, "metadata Route") {
				t.Errorf("clearing the Route the view states is refused: %v", err)
			}
			if _, err := Apply(m, []Operation{SetRoute("P::Bi", c.in, route)}); err != nil {
				t.Errorf("a Route about the line of two ends is refused: %v", err)
			}
		})
	}
}
