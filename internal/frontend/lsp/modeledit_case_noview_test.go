//go:build !sysml_lsp_core

package lsp

import (
	"slices"
	"strings"
	"testing"
)

// In no view a dragged role or its steered edge writes the Layout or Route in the body of the
// case it was moved for, by the role's own name, and on the declaration for the declaring
// case: the edit moves that case's and its specializations', and no general's or sibling's.
func TestApplyModelEditInNoViewOfACasesRolePerCase(t *testing.T) {
	tests := []struct {
		moved   string
		written string
		follow  map[string]bool
	}{
		{"Base", "actor driver { @DiagramLayout::%s }", map[string]bool{"Base": true, "Trip": true, "Commute": true, "Leaf": true}},
		{"Trip", "use case def Trip :> Base { metadata DiagramLayout::%s }", map[string]bool{"Trip": true, "Leaf": true}},
		{"Leaf", "use case def Leaf :> Trip { metadata DiagramLayout::%s }", map[string]bool{"Leaf": true}},
	}
	for _, kind := range []string{EditSetLayout, EditSetRoute} {
		for _, tt := range tests {
			t.Run(kind+" through "+tt.moved, func(t *testing.T) {
				src := caseRoleModel()
				s, docURI := renderServer(t, "trips.sysml", src)
				drawn := render(t, s, docURI, "#case")
				op, body := dragTo(caseRoles(drawn, "driver")[tt.moved], "", 50), "Layout about driver { x = 50; y = 5; }"
				if kind == EditSetRoute {
					op, body = steerTo(caseRoleEdges(drawn, "driver")[tt.moved], "", 50), "Route about driver { points = (50, 5, 50, 9); }"
				}
				if tt.moved == "Base" {
					body = strings.Replace(body, " about driver", "", 1)
				}
				applied, redrawn := redraw(t, s, docURI, src, applyModelEdit(t, s, docURI, drawn.Version, op), 2, "#case")
				if want := strings.Replace(tt.written, "%s", body, 1); !strings.Contains(flat(applied), want) {
					t.Errorf("want %q written in:\n%s", want, applied)
				}
				if diags := publishedDiagnostics(t, "trips.sysml", applied); len(diags) != 0 {
					t.Errorf("diagnostics after the edit = %v, want none", diags)
				}
				for _, owner := range []string{"Base", "Trip", "Commute", "Leaf"} {
					var got bool
					if n := caseRoles(redrawn, "driver")[owner]; kind == EditSetLayout {
						got = n.X != nil && *n.X == 50
					} else if e := caseRoleEdges(redrawn, "driver")[owner]; len(e.Route) > 0 {
						got = e.Route[0].X == 50
					}
					if got != tt.follow[owner] {
						t.Errorf("%s's driver follows the edit = %v, want %v", owner, got, tt.follow[owner])
					}
				}
			})
		}
	}
}

// A second no-view edit through the same case rewrites the statement in its body, and one
// through the declaring case leaves it standing beside the declaration's own.
func TestApplyModelEditInNoViewRewritesACasesOwnStatement(t *testing.T) {
	src := caseRoleModel()
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "#case")
	steps := []struct {
		owner string
		x     float64
	}{{"Trip", 50}, {"Trip", 60}, {"Base", 70}}
	applied, version := src, 1
	for _, step := range steps {
		edge := caseRoleEdges(drawn, "driver")[step.owner]
		out := applyModelEdit(t, s, docURI, drawn.Version, steerTo(edge, "", step.x))
		version++
		applied, drawn = redraw(t, s, docURI, applied, out, version, "#case")
	}
	for _, want := range []string{
		"use case def Trip :> Base { metadata DiagramLayout::Route about driver { points = (60, 5, 60, 9); } }",
		"actor driver { @DiagramLayout::Route { points = (70, 5, 70, 9); } }",
	} {
		if !strings.Contains(flat(applied), want) {
			t.Errorf("want %q in:\n%s", want, applied)
		}
	}
	if n := strings.Count(applied, "DiagramLayout::Route"); n != 2 {
		t.Errorf("%d Routes written, want Trip's and the declaration's:\n%s", n, applied)
	}
	for owner, x := range map[string]float64{"Base": 70, "Commute": 70, "Trip": 60, "Leaf": 60} {
		if e := caseRoleEdges(drawn, "driver")[owner]; len(e.Route) == 0 || e.Route[0].X != x {
			t.Errorf("route of %s's driver = %v, want through x = %v", owner, e.Route, x)
		}
	}
}

// Removing the last waypoint through an inheriting case in no view keeps the declaration's
// Route: the case states an empty one, automatic for itself and the cases specializing it.
func TestApplyModelEditInNoViewClearsACasesRouteAlone(t *testing.T) {
	const inline = "actor driver { @DiagramLayout::Route { points = (1, 5, 1, 9); } }"
	src := strings.Replace(caseRoleModel(), "actor driver;", inline, 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "#case")
	op := steerTo(caseRoleEdges(drawn, "driver")["Trip"], "", 50)
	op.Route = nil
	applied, redrawn := redraw(t, s, docURI, src, applyModelEdit(t, s, docURI, drawn.Version, op), 2, "#case")
	for _, want := range []string{inline, "use case def Trip :> Base { metadata DiagramLayout::Route about driver { } }"} {
		if !strings.Contains(flat(applied), want) {
			t.Errorf("want %q in:\n%s", want, applied)
		}
	}
	if diags := publishedDiagnostics(t, "trips.sysml", applied); len(diags) != 0 {
		t.Errorf("diagnostics after the clear = %v, want none", diags)
	}
	for owner, routed := range map[string]bool{"Base": true, "Commute": true, "Trip": false, "Leaf": false} {
		if got := len(caseRoleEdges(redrawn, "driver")[owner].Route) > 0; got != routed {
			t.Errorf("%s's edge routed = %v, want %v", owner, got, routed)
		}
	}
	// Leaf is automatic only by specializing Trip: its own Route steers it again, alone.
	out := applyModelEdit(t, s, docURI, redrawn.Version, steerTo(caseRoleEdges(redrawn, "driver")["Leaf"], "", 60))
	_, redrawn = redraw(t, s, docURI, applied, out, 3, "#case")
	for owner, x := range map[string]float64{"Base": 1, "Commute": 1, "Leaf": 60} {
		if e := caseRoleEdges(redrawn, "driver")[owner]; len(e.Route) == 0 || e.Route[0].X != x {
			t.Errorf("route of %s's driver = %v, want through x = %v", owner, e.Route, x)
		}
	}
	if e := caseRoleEdges(redrawn, "driver")["Trip"]; len(e.Route) != 0 {
		t.Errorf("route of Trip's driver = %v, want automatic", e.Route)
	}
}

// Removing the last waypoint of a case's own Route in no view empties it in one step where the
// declaration states waypoints: the case and its specializations go automatic, never back to those.
func TestApplyModelEditInNoViewClearsACasesOwnRoute(t *testing.T) {
	const inline = "actor driver { @DiagramLayout::Route { points = (1, 5, 1, 9); } }"
	const own = "use case def Trip :> Base { metadata DiagramLayout::Route about driver { points = (7, 5, 7, 9); } }"
	src := strings.Replace(strings.Replace(caseRoleModel(), "actor driver;", inline, 1), "use case def Trip :> Base;", own, 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "#case")
	op := steerTo(caseRoleEdges(drawn, "driver")["Trip"], "", 50)
	op.Route = nil
	applied, redrawn := redraw(t, s, docURI, src, applyModelEdit(t, s, docURI, drawn.Version, op), 2, "#case")
	if want := strings.Replace(src, "{ points = (7, 5, 7, 9); }", "{ }", 1); applied != want {
		t.Errorf("after the clear:\n%s\nwant:\n%s", applied, want)
	}
	if diags := publishedDiagnostics(t, "trips.sysml", applied); len(diags) != 0 {
		t.Errorf("diagnostics after the clear = %v, want none", diags)
	}
	for owner, routed := range map[string]bool{"Base": true, "Commute": true, "Trip": false, "Leaf": false} {
		if got := len(caseRoleEdges(redrawn, "driver")[owner].Route) > 0; got != routed {
			t.Errorf("%s's edge routed = %v, want %v", owner, got, routed)
		}
	}
}

// flat joins text on single spaces, so a statement reads the same however the edit laid it out.
func flat(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// A case's own statement in another document is the one a rendering reads, so an edit in no
// view through that case rewrites it there rather than stating a second one in the case's body.
func TestApplyModelEditInNoViewRewritesACasesStatementInAnotherDocument(t *testing.T) {
	const stated = "package Placed {\n" +
		"\tmetadata DiagramLayout::Layout about Trips::Trip::driver { x = 10; y = 5; }\n" +
		"\tmetadata DiagramLayout::Route about Trips::Trip::driver { points = (10, 5, 10, 9); }\n}\n"
	src := caseRoleModel()
	statedURI := tempDocURI(t, "placed.sysml")
	s, docURI := renderServer(t, "trips.sysml", src)
	openDoc(t, s, statedURI, stated)
	drawn := render(t, s, docURI, "#case")
	out := applyModelEdit(t, s, docURI, drawn.Version,
		dragTo(caseRoles(drawn, "driver")["Trip"], "", 50), steerTo(caseRoleEdges(drawn, "driver")["Trip"], "", 50))
	if out.Stale || out.Refused != nil {
		t.Fatalf("result = %+v, want an edit", out)
	}
	if pin := documentChangeFor(t, out.Edit, docURI); len(pin.Edits) != 0 {
		t.Errorf("trips.sysml is edited, want the statements rewritten where they are: %+v", pin.Edits)
	}
	applied := applyDocumentChange(t, stated, documentChangeFor(t, out.Edit, statedURI))
	if strings.Count(applied, "metadata ") != 2 || !strings.Contains(applied, "Layout about Trips::Trip::driver { x = 50; y = 5; }") ||
		strings.Contains(applied, "points = (10, 5, 10, 9)") {
		t.Errorf("Trip's statements not rewritten in place:\n%s", applied)
	}
	tellChanged(t, s, statedURI, applied, 2)
	redrawn := render(t, s, docURI, "#case")
	for owner, n := range caseRoles(redrawn, "driver") {
		if placed := n.X != nil && *n.X == 50; placed != (owner == "Trip" || owner == "Leaf") {
			t.Errorf("%s's driver = %+v, want Trip's and Leaf's alone at 50", owner, n)
		}
	}
	before, after := caseRoleEdges(drawn, "driver"), caseRoleEdges(redrawn, "driver")
	if slices.Equal(before["Trip"].Route, after["Trip"].Route) || !slices.Equal(after["Trip"].Route, after["Leaf"].Route) ||
		len(after["Base"].Route) != 0 {
		t.Errorf("routes = %+v, want Trip's and Leaf's alone steered", after)
	}
}
