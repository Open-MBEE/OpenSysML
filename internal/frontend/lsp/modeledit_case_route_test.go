//go:build !sysml_lsp_core

package lsp

import (
	"maps"
	"slices"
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

// Removing the last waypoint of a role's edge a case inherits makes that edge automatic and
// leaves the other cases' as they are: where a general supplies waypoints the case's own Route
// states none, emptied or added, and where none does its own Route goes.
func TestApplyModelEditClearRouteOfACasesInheritedRole(t *testing.T) {
	statement := func(owner, body string) string {
		return "\t\tmetadata DiagramLayout::Route about " + owner + "::driver " + body + "\n"
	}
	const points = "{ points = (1, 5, 1, 9); }"
	tests := []struct {
		name   string
		stated []string
		clear  string
		left   string
		routed map[string]bool
	}{
		{"the declaring case supplies it", []string{"Base"}, "Trip",
			statement("Base", points) + statement("Trips::Trip", "{ }"),
			map[string]bool{"Base": true, "Commute": true, "Trip": false, "Leaf": false}},
		{"its general supplies it", []string{"Base", "Trip"}, "Leaf",
			statement("Base", points) + statement("Trip", points) + statement("Trips::Leaf", "{ }"),
			map[string]bool{"Base": true, "Commute": true, "Trip": true, "Leaf": false}},
		{"its own over the declaring case's", []string{"Base", "Trip"}, "Trip",
			statement("Base", points) + statement("Trip", "{ }"),
			map[string]bool{"Base": true, "Commute": true, "Trip": false, "Leaf": false}},
		{"its own alone", []string{"Trip"}, "Trip", "",
			map[string]bool{"Base": false, "Commute": false, "Trip": false, "Leaf": false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stated strings.Builder
			for _, owner := range tt.stated {
				stated.WriteString(statement(owner, points))
			}
			src := strings.Replace(caseRoleModel(), "\t}\n}\n", stated.String()+"\t}\n}\n", 1)
			s, docURI := renderServer(t, "trips.sysml", src)
			drawn := render(t, s, docURI, "Trips::trips")
			op := steerTo(caseRoleEdges(drawn, "driver")[tt.clear], drawn.View, 50)
			op.Route = nil
			out := applyModelEdit(t, s, docURI, drawn.Version, op)
			want := strings.Replace(caseRoleModel(), "\t}\n}\n", tt.left+"\t}\n}\n", 1)
			applied, _ := redraw(t, s, docURI, src, out, 2, "Trips::trips")
			if applied != want {
				t.Errorf("after clearing %s::driver:\n%s\nwant:\n%s", tt.clear, applied, want)
			}
			if diags := publishedDiagnostics(t, "trips.sysml", applied); len(diags) != 0 {
				t.Errorf("diagnostics after the clear = %v, want none", diags)
			}
			redrawn := render(t, s, docURI, "Trips::trips")
			for owner, routed := range tt.routed {
				if got := len(caseRoleEdges(redrawn, "driver")[owner].Route) > 0; got != routed {
					t.Errorf("%s's edge routed = %v, want %v", owner, got, routed)
				}
			}
		})
	}
}

// A Route stated in no view steers the declaring case's edge beside one naming the role as
// an inheriting case's, which keeps its own.
func TestApplyModelEditSetRouteInNoViewBesideAnInheritingCasesRoute(t *testing.T) {
	const inherited = "\tmetadata DiagramLayout::Route about Trip::driver { points = (10, 5, 10, 9); }\n"
	src := strings.Replace(caseRoleModel(), "\tview trips", inherited+"\tview trips", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "#case")
	edges := caseRoleEdges(drawn, "driver")
	if len(edges["Trip"].Route) == 0 || len(edges["Base"].Route) != 0 {
		t.Fatalf("routes drawn = %+v, want Trip's alone steered", edges)
	}
	out := applyModelEdit(t, s, docURI, drawn.Version, steerTo(edges["Base"], "", 50))
	applied, _ := redraw(t, s, docURI, src, out, 2, "Trips::trips")
	if !strings.Contains(applied, inherited) || !strings.Contains(applied, "@DiagramLayout::Route { points = (50, 5, 50, 9); }") {
		t.Errorf("want Trip's Route kept and one written on Base's driver, in:\n%s", applied)
	}
	redrawn := caseRoleEdges(render(t, s, docURI, "#case"), "driver")
	for owner, x := range map[string]float64{"Base": 50, "Commute": 50, "Trip": 10, "Leaf": 10} {
		if e := redrawn[owner]; len(e.Route) == 0 || e.Route[0].X != x {
			t.Errorf("route of %s's driver = %v, want through x = %v", owner, e.Route, x)
		}
	}
}

// An edit through one case of a statement naming other targets too splits that case's out, in a
// view and in none: the case edited and those following it change, the other target's keep theirs.
func TestApplyModelEditThroughOneCaseOfAStatementAboutTwo(t *testing.T) {
	statements := map[string]string{
		"Layout": "metadata DiagramLayout::Layout about %s { x = 10; y = 5; }",
		"Route":  "metadata DiagramLayout::Route about %s { points = (10, 5, 10, 9); }",
	}
	for _, about := range []string{"Trip::driver, Commute::driver", "Commute::driver, Trip::driver", "Base::driver, Commute::driver", "Commute::driver, Base::driver"} {
		for _, viewName := range []string{"Trips::trips", "#case"} {
			first, second, _ := strings.Cut(about, ", ")
			for _, through := range []string{strings.TrimSuffix(first, "::driver"), strings.TrimSuffix(second, "::driver")} {
				edits := map[string]func(r *RenderResult, view string) (string, ModelEditOperation){
					"drag": func(r *RenderResult, view string) (string, ModelEditOperation) {
						return "Layout", dragTo(caseRoles(r, "driver")[through], view, 50)
					},
					"steer": func(r *RenderResult, view string) (string, ModelEditOperation) {
						return "Route", steerTo(caseRoleEdges(r, "driver")[through], view, 50)
					},
					"remove the last waypoint": func(r *RenderResult, view string) (string, ModelEditOperation) {
						op := steerTo(caseRoleEdges(r, "driver")[through], view, 50)
						op.Route = nil
						return "Route", op
					},
				}
				for name, edit := range edits {
					t.Run(name+" through "+through+" in "+viewName+" about "+about, func(t *testing.T) {
						var stated strings.Builder
						for _, kind := range []string{"Layout", "Route"} {
							stated.WriteString("\t\t" + strings.Replace(statements[kind], "%s", about, 1) + "\n")
						}
						src := strings.Replace(caseRoleModel(), "\t}\n}\n", stated.String()+"\t}\n}\n", 1)
						view := viewName
						if viewName == "#case" {
							src = strings.Replace(caseRoleModel(), "\tview trips", stated.String()+"\tview trips", 1)
							view = ""
						}
						s, docURI := renderServer(t, "trips.sysml", src)
						drawn := render(t, s, docURI, viewName)
						kind, op := edit(drawn, view)
						out := applyModelEdit(t, s, docURI, drawn.Version, op)
						_, again := redraw(t, s, docURI, src, out, 2, viewName)
						for owner, e := range caseRoleEdges(drawn, "driver") {
							now, node := caseRoleEdges(again, "driver")[owner], caseRoles(again, "driver")[owner]
							was := caseRoles(drawn, "driver")[owner]
							if !caseFollows(owner, through, first, second) {
								if !slices.Equal(now.Route, e.Route) || placedX(node) != placedX(was) {
									t.Errorf("%s's driver is at x = %v routed %v after the edit, want it kept at %v routed %v", owner, placedX(node), now.Route, placedX(was), e.Route)
								}
								continue
							}
							switch {
							case name == "drag" && placedX(node) != 50:
								t.Errorf("%s's driver is at x = %v, want 50", owner, placedX(node))
							case name == "steer" && (len(now.Route) == 0 || now.Route[0].X != 50):
								t.Errorf("%s's %s = %v, want through x = 50", owner, kind, now.Route)
							case name == "remove the last waypoint" && len(now.Route) != 0:
								t.Errorf("%s's %s = %v, want none", owner, kind, now.Route)
							}
						}
					})
				}
			}
		}
	}
}

// caseFollows reports whether owner's role takes what is stated about through's: through is the
// nearest of the cases named, itself or a general, in the model of caseRoleModel.
func caseFollows(owner, through string, named ...string) bool {
	generals := map[string]string{"Leaf": "Trip", "Trip": "Base", "Commute": "Base"}
	for c := owner; c != ""; c = generals[c] {
		if slices.Contains(named, c+"::driver") {
			return c == through
		}
	}
	return false
}

// placedX is the x a Layout gives n, or -1 where none places it.
func placedX(n RenderNode) float64 {
	if n.X == nil {
		return -1
	}
	return *n.X
}
