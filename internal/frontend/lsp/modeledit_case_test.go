//go:build !sysml_lsp_core

package lsp

import (
	"maps"
	"strings"
	"testing"
)

// caseRoleModel is four cases sharing Base's roles, in a view stating layouts.
func caseRoleModel(layouts ...string) string {
	var stated strings.Builder
	for _, layout := range layouts {
		cut := strings.LastIndex(layout, " ")
		stated.WriteString("\t\tmetadata DiagramLayout::Layout about " + layout[:cut] + " { x = " + layout[cut+1:] + "; y = 5; }\n")
	}
	return `package Trips {
	private import OpenSysMLRenderings::*;
	use case def Base {
		subject s;
		actor driver;
		actor 'test driver';
	}
	use case def Trip :> Base;
	use case def Commute :> Base;
	use case def Leaf :> Trip;
	view trips : CaseView {
		expose Base; expose Trip; expose Commute; expose Leaf;
` + stated.String() + `	}
}
`
}

// caseRoles are the nodes named role of a case rendering, by the case each is joined to.
func caseRoles(r *RenderResult, role string) map[string]RenderNode {
	cases, roles := map[string]string{}, map[string]RenderNode{}
	for _, n := range r.Nodes {
		if name, ok := strings.CutPrefix(n.Name, "Trips::"); ok {
			cases[n.ID] = name
		}
	}
	for _, n := range r.Nodes {
		if n.Name != role {
			continue
		}
		for _, e := range r.Edges {
			if owner, ok := cases[e.To]; ok && e.From == n.ID {
				roles[owner] = n
			} else if owner, ok := cases[e.From]; ok && e.To == n.ID {
				roles[owner] = n
			}
		}
	}
	return roles
}

// dragTo is the setLayout a client sends for a node dragged to x, as the VS Code panel's
// placementOperations builds it: by the name an inherited node is placed as, else its own.
func dragTo(n RenderNode, viewName string, x float64) ModelEditOperation {
	op := ModelEditOperation{Kind: EditSetLayout, Target: n.FQN, View: viewName, Layout: &ModelEditLayout{X: float(x), Y: float(5)}}
	origin := n.Origin
	if n.PlacedAs != nil {
		op.Target, origin = n.PlacedAs.Target, n.PlacedAs.Origin
	}
	if origin != nil {
		op.DeclaredIn, op.Digest = origin.URI, origin.Digest
	}
	return op
}

// A drag of a case's role writes a Layout naming it as that case's: it moves the node of
// that case and of the cases specializing it, and leaves a general's or a sibling's alone.
func TestApplyModelEditSetLayoutOfACasesRolePerCase(t *testing.T) {
	tests := []struct {
		name, role string
		layouts    []string
		drag       string
		written    string
		layoutsNow int
		want       map[string]float64
	}{
		{"the declaring case's", "driver", nil, "Base",
			"about Trips::Base::driver { x = 50; y = 5; }", 1, map[string]float64{"Base": 50, "Trip": 50, "Commute": 50, "Leaf": 50}},
		{"an inheriting case's", "driver", nil, "Trip",
			"about Trips::Trip::driver { x = 50; y = 5; }", 1, map[string]float64{"Trip": 50, "Leaf": 50}},
		{"a leaf's", "driver", nil, "Leaf",
			"about Trips::Leaf::driver { x = 50; y = 5; }", 1, map[string]float64{"Leaf": 50}},
		{"the declaring case's beside an inheriting case's Layout", "driver", []string{"Trip::driver 10"}, "Base",
			"about Trips::Base::driver { x = 50; y = 5; }", 2, map[string]float64{"Base": 50, "Trip": 10, "Commute": 50, "Leaf": 10}},
		{"a leaf's under its general's Layout", "driver", []string{"Trip::driver 10"}, "Leaf",
			"about Trips::Leaf::driver { x = 50; y = 5; }", 2, map[string]float64{"Trip": 10, "Leaf": 50}},
		{"a sibling's beside the declaring case's Layout", "driver", []string{"Base::driver 1"}, "Commute",
			"about Trips::Commute::driver { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Trip": 1, "Commute": 50, "Leaf": 1}},
		{"an inheriting case's again, in place", "driver", []string{"Trip::driver 10", "Base::driver 1"}, "Trip",
			"about Trip::driver { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Trip": 50, "Commute": 1, "Leaf": 50}},
		{"the declaring case's again, in place", "driver", []string{"Trip::driver 10", "Base::driver 1"}, "Base",
			"about Base::driver { x = 50; y = 5; }", 2, map[string]float64{"Base": 50, "Trip": 10, "Commute": 50, "Leaf": 10}},
		{"a quoted name, an inheriting case's", "'test driver'", nil, "Trip",
			"about Trips::Trip::'test driver' { x = 50; y = 5; }", 1, map[string]float64{"Trip": 50, "Leaf": 50}},
		{"a quoted name, the declaring case's beside an inheriting case's Layout", "'test driver'", []string{"Trip::'test driver' 10"}, "Base",
			"about Trips::Base::'test driver' { x = 50; y = 5; }", 2, map[string]float64{"Base": 50, "Trip": 10, "Commute": 50, "Leaf": 10}},
		{"a quoted name, an inheriting case's again, in place", "'test driver'", []string{"Trip::'test driver' 10", "Base::'test driver' 1"}, "Trip",
			"about Trip::'test driver' { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Trip": 50, "Commute": 1, "Leaf": 50}},
		{"a subject", "s", []string{"Base::s 1"}, "Leaf",
			"about Trips::Leaf::s { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 50}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := caseRoleModel(tt.layouts...)
			s, docURI := renderServer(t, "trips.sysml", src)
			drawn := render(t, s, docURI, "Trips::trips")
			node, ok := caseRoles(drawn, tt.role)[tt.drag]
			if !ok {
				t.Fatalf("no %s drawn for %s in %+v", tt.role, tt.drag, drawn.Nodes)
			}
			out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(node, drawn.View, 50))
			applied, redrawn := redraw(t, s, docURI, src, out, 2, drawn.View)
			if !strings.Contains(applied, tt.written) || strings.Count(applied, "Layout about") != tt.layoutsNow {
				t.Errorf("want %d Layouts, one %q, in:\n%s", tt.layoutsNow, tt.written, applied)
			}
			got := map[string]float64{}
			for owner, n := range caseRoles(redrawn, tt.role) {
				if n.X != nil {
					got[owner] = *n.X
				}
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("x of %s per case after the drag = %v, want %v", tt.role, got, tt.want)
			}
		})
	}
}

// A role drawn for a case another document declares is placed as that case's, pinned to
// the text of the document declaring the case, and the Layout lands in the view's body.
func TestApplyModelEditSetLayoutOfARoleInheritedInAnotherDocument(t *testing.T) {
	const views = "package TripViews {\n\tprivate import OpenSysMLRenderings::*;\n\tview trips : CaseView {\n\t\texpose Trips::Base; expose Fleet::Trip;\n\t}\n}\n"
	s, viewsURI := renderServer(t, "views.sysml", views)
	baseURI, tripURI := tempDocURI(t, "base.sysml"), tempDocURI(t, "trip.sysml")
	openDoc(t, s, baseURI, "package Trips {\n\tuse case def Base {\n\t\tsubject s;\n\t\tactor driver;\n\t}\n}\n")
	openDoc(t, s, tripURI, "package Fleet {\n\tuse case def Trip :> Trips::Base;\n}\n")
	drawn := render(t, s, viewsURI, "TripViews::trips")
	var inherited RenderNode
	for _, n := range drawn.Nodes {
		if n.Name == "driver" && n.Inherited {
			inherited = n
		}
	}
	if inherited.PlacedAs == nil || inherited.PlacedAs.Target != "Fleet::Trip::driver" || inherited.PlacedAs.Origin == nil ||
		inherited.PlacedAs.Origin.URI != tripURI || inherited.FQN != "Trips::Base::driver" || inherited.Origin.URI != baseURI {
		t.Fatalf("Trip's driver = %+v, want it placed as Fleet::Trip::driver of trip.sysml", inherited)
	}
	out := applyModelEdit(t, s, viewsURI, drawn.Version, dragTo(inherited, drawn.View, 50))
	if out.Stale || out.Refused != nil {
		t.Fatalf("result = %+v, want an edit", out)
	}
	if pin := documentChangeFor(t, out.Edit, tripURI); len(pin.Edits) != 0 {
		t.Errorf("trip.sysml is edited, want it pinned alone: %+v", pin.Edits)
	}
	applied := applyDocumentChange(t, views, documentChangeFor(t, out.Edit, viewsURI))
	tellChanged(t, s, viewsURI, applied, 2)
	redrawn := render(t, s, viewsURI, drawn.View)
	if !strings.Contains(applied, "\t\tmetadata DiagramLayout::Layout about Fleet::Trip::driver { x = 50; y = 5; }\n\t}\n") {
		t.Errorf("Layout not stated about Trip's driver in the view body:\n%s", applied)
	}
	for _, n := range redrawn.Nodes {
		if n.Name == "driver" && (n.X != nil) != n.Inherited {
			t.Errorf("redrawn driver = %+v, want Trip's alone placed", n)
		}
	}
}
