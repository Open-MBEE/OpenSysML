package lsp

import (
	"maps"
	"strings"
	"testing"
)

// caseRoleEdges are the edges joining the role named role to each case of a case rendering.
func caseRoleEdges(r *RenderResult, role string) map[string]RenderEdge {
	edges := map[string]RenderEdge{}
	for owner, n := range caseRoles(r, role) {
		for _, e := range r.Edges {
			if e.From == n.ID || e.To == n.ID {
				edges[owner] = e
			}
		}
	}
	return edges
}

// steerTo is the setRoute a client sends for an edge steered through x, as the VS Code
// panel's placementOperations builds it: by the name an inherited edge is placed as.
func steerTo(e RenderEdge, viewName string, x float64) ModelEditOperation {
	op := ModelEditOperation{Kind: EditSetRoute, Target: e.FQN, View: viewName, Route: []RenderPoint{{X: x, Y: 5}, {X: x, Y: 9}}}
	origin := e.Origin
	if e.PlacedAs != nil {
		op.Target, origin = e.PlacedAs.Target, e.PlacedAs.Origin
	}
	if origin != nil {
		op.DeclaredIn, op.Digest = origin.URI, origin.Digest
	}
	return op
}

// A Route naming a role as one case's steers the edge of that case and of those specializing
// it, over the declaring case's in either order; a steered edge writes its own case's Route.
func TestApplyModelEditSetRouteOfACasesRolePerCase(t *testing.T) {
	tests := []struct {
		name, role string
		routes     []string
		before     map[string]float64
		drag       string
		written    string
		routesNow  int
		want       map[string]float64
	}{
		{"the declaring case's", "driver", nil, map[string]float64{}, "Base",
			"about Trips::Base::driver { points = (50, 5, 50, 9); }", 1, map[string]float64{"Base": 50, "Trip": 50, "Commute": 50, "Leaf": 50}},
		{"an inheriting case's", "driver", nil, map[string]float64{}, "Trip",
			"about Trips::Trip::driver { points = (50, 5, 50, 9); }", 1, map[string]float64{"Trip": 50, "Leaf": 50}},
		{"an inheriting case's alone stated", "driver", []string{"Trip::driver 10"}, map[string]float64{"Trip": 10, "Leaf": 10}, "Leaf",
			"about Trips::Leaf::driver { points = (50, 5, 50, 9); }", 2, map[string]float64{"Trip": 10, "Leaf": 50}},
		{"an inheriting case's over the declaring case's", "driver", []string{"Base::driver 1", "Trip::driver 10"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}, "Trip",
			"about Trip::driver { points = (50, 5, 50, 9); }", 2, map[string]float64{"Base": 1, "Trip": 50, "Commute": 1, "Leaf": 50}},
		{"an inheriting case's over the declaring case's, stated first", "driver", []string{"Trip::driver 10", "Base::driver 1"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}, "Base",
			"about Base::driver { points = (50, 5, 50, 9); }", 2, map[string]float64{"Base": 50, "Trip": 10, "Commute": 50, "Leaf": 10}},
		{"a sibling's beside the declaring case's", "driver", []string{"Base::driver 1"},
			map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 1}, "Commute",
			"about Trips::Commute::driver { points = (50, 5, 50, 9); }", 2, map[string]float64{"Base": 1, "Trip": 1, "Commute": 50, "Leaf": 1}},
		{"a quoted name", "'test driver'", []string{"Trip::'test driver' 10", "Base::'test driver' 1"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}, "Leaf",
			"about Trips::Leaf::'test driver' { points = (50, 5, 50, 9); }", 3, map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 50}},
		{"a subject", "s", []string{"Base::s 1"}, map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 1}, "Leaf",
			"about Trips::Leaf::s { points = (50, 5, 50, 9); }", 2, map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 50}},
	}
	routeX := func(r *RenderResult, role string) map[string]float64 {
		got := map[string]float64{}
		for owner, e := range caseRoleEdges(r, role) {
			if len(e.Route) > 0 {
				got[owner] = e.Route[0].X
			}
		}
		return got
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := caseRoleModel()
			var stated strings.Builder
			for _, route := range tt.routes {
				cut := strings.LastIndex(route, " ")
				stated.WriteString("\t\tmetadata DiagramLayout::Route about " + route[:cut] + " { points = (" + route[cut+1:] + ", 5, " + route[cut+1:] + ", 9); }\n")
			}
			src = strings.Replace(src, "\t}\n}\n", stated.String()+"\t}\n}\n", 1)
			s, docURI := renderServer(t, "trips.sysml", src)
			drawn := render(t, s, docURI, "Trips::trips")
			if got := routeX(drawn, tt.role); !maps.Equal(got, tt.before) {
				t.Errorf("x of the route of %s per case = %v, want %v", tt.role, got, tt.before)
			}
			edge, ok := caseRoleEdges(drawn, tt.role)[tt.drag]
			if !ok {
				t.Fatalf("no edge of %s drawn for %s in %+v", tt.role, tt.drag, drawn.Edges)
			}
			out := applyModelEdit(t, s, docURI, drawn.Version, steerTo(edge, drawn.View, 50))
			applied, redrawn := redraw(t, s, docURI, src, out, 2, drawn.View)
			if !strings.Contains(applied, tt.written) || strings.Count(applied, "Route about") != tt.routesNow {
				t.Errorf("want %d Routes, one %q, in:\n%s", tt.routesNow, tt.written, applied)
			}
			if got := routeX(redrawn, tt.role); !maps.Equal(got, tt.want) {
				t.Errorf("x of the route of %s per case after the drag = %v, want %v", tt.role, got, tt.want)
			}
		})
	}
}
