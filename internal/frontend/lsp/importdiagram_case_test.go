//go:build !sysml_lsp_core

package lsp

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

// moveCell sets the x of the cell with id in a draw.io export, as a user dragging it would.
func moveCell(t *testing.T, document, id string, x float64) string {
	t.Helper()
	cell := regexp.MustCompile(`(?s)(<object id="` + regexp.QuoteMeta(id) + `" [^>]*>.*?<mxGeometry x=")([^"]*)(")`)
	if !cell.MatchString(document) {
		t.Fatalf("no cell %s in the export:\n%s", id, document)
	}
	return cell.ReplaceAllString(document, "${1}"+strconv.FormatFloat(x, 'f', -1, 64)+"${3}")
}

// A moved cell of a case's role imports as the Layout a drag of that node in the panel
// writes: one naming the role as that case's, which moves it and its specializations' alone.
// In a view placing nothing the import states where the file left every other node too, so
// only the role moved leaves its place.
func TestImportDiagramPlacesACasesRolePerCase(t *testing.T) {
	tests := []struct {
		name, role string
		layouts    []string
		move       string
		written    string
		layoutsNow int
		moved      []string
	}{
		{"the declaring case's", "driver", nil, "Base", "about Trips::Base::driver {", 1, []string{"Base"}},
		{"an inheriting case's", "driver", nil, "Trip", "about Trips::Trip::driver {", 1, []string{"Trip"}},
		{"an inheriting case's beside the declaring case's Layout", "driver", []string{"Base::driver 1", "Trip::driver 300"}, "Trip",
			"about Trip::driver {", 2, []string{"Trip", "Leaf"}},
		{"a leaf's under its general's Layout", "driver", []string{"Base::driver 1", "Trip::driver 300"}, "Leaf",
			"about Trips::Leaf::driver {", 3, []string{"Leaf"}},
		{"the declaring case's beside an inheriting case's Layout", "driver", []string{"Trip::driver 300", "Base::driver 1"}, "Base",
			"about Base::driver {", 2, []string{"Base", "Commute"}},
		{"a sibling's", "driver", []string{"Base::driver 1"}, "Commute", "about Trips::Commute::driver {", 2, []string{"Commute"}},
		{"a quoted name", "'test driver'", []string{"Base::'test driver' 1"}, "Leaf", "about Trips::Leaf::'test driver' {", 2, []string{"Leaf"}},
		{"a subject", "s", []string{"Base::s 1"}, "Trip", "about Trips::Trip::s {", 2, []string{"Trip", "Leaf"}},
	}
	xs := func(r *RenderResult, role string) map[string]float64 {
		got := map[string]float64{}
		for owner, n := range caseRoles(r, role) {
			if n.X != nil {
				got[owner] = *n.X
			}
		}
		return got
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := caseRoleModel(tt.layouts...)
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			node, ok := caseRoles(drawn, tt.role)[tt.move]
			if !ok {
				t.Fatalf("no %s drawn for %s in %+v", tt.role, tt.move, drawn.Nodes)
			}
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: moveCell(t, exported.Artifact, node.ID, 777)})
			if err != nil {
				t.Fatal(err)
			}
			kept := len(out.Edits) - 1
			if out.Edit == nil || out.Refused != nil || kept < 0 || kept > 0 && tt.layouts != nil {
				t.Fatalf("result = %+v, want one edit, and in a view placing nothing one of each other node", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			if !strings.Contains(applied, tt.written) || strings.Count(applied, "Layout about") != tt.layoutsNow+kept {
				t.Errorf("want %d Layouts, one %q, in:\n%s", tt.layoutsNow, tt.written, applied)
			}
			tellChanged(t, s, docURI, applied, 2)
			before, after := xs(drawn, tt.role), xs(render(t, s, docURI, drawn.View), tt.role)
			if tt.layouts == nil {
				// The view placed nothing before: every case's role is placed now, the others off the moved one's.
				if len(after) != 4 {
					t.Fatalf("x of %s per case = %v after the import, want one of each case", tt.role, after)
				}
				for owner, x := range after {
					if owner != tt.move && x != after[tt.move] {
						before[owner] = x
					}
				}
			}
			want := maps.Clone(before)
			for _, owner := range tt.moved {
				want[owner] = after[tt.move]
			}
			if after[tt.move] == before[tt.move] || !maps.Equal(after, want) {
				t.Errorf("x of %s per case = %v after the import, want those of %v moved from %v", tt.role, after, tt.moved, before)
			}
		})
	}
}

// rerouteEdgeOf steers the edge at the cell with id through two points at x in a draw.io
// export, as a user dragging its waypoints would.
func rerouteEdgeOf(t *testing.T, document, id string, x float64) string {
	t.Helper()
	edge := regexp.MustCompile(`(?s)(<mxCell [^>]*edge="1"[^>]*(?:source|target)="` + regexp.QuoteMeta(id) + `"[^>]*>\s*)<mxGeometry.*?(\s*</mxCell>)`)
	if !edge.MatchString(document) {
		t.Fatalf("no edge at cell %s in the export:\n%s", id, document)
	}
	at := strconv.FormatFloat(x, 'f', -1, 64)
	return edge.ReplaceAllString(document, `${1}<mxGeometry relative="1" as="geometry"><Array as="points"><mxPoint x="`+at+`" y="40"/><mxPoint x="`+at+`" y="90"/></Array></mxGeometry>${2}`)
}

// A re-routed edge of a case's role imports as the Route steering it in the panel writes:
// one naming the role as that case's, which steers its edge and its specializations' alone.
func TestImportDiagramSteersACasesRolePerCase(t *testing.T) {
	tests := []struct {
		name    string
		routes  []string
		move    string
		written string
		steered []string
	}{
		{"the declaring case's", nil, "Base", "Route about Trips::Base::driver {", []string{"Base", "Trip", "Commute", "Leaf"}},
		{"an inheriting case's", nil, "Trip", "Route about Trips::Trip::driver {", []string{"Trip", "Leaf"}},
		{"a leaf's beside the declaring case's Route", []string{"Base::driver"}, "Leaf", "Route about Trips::Leaf::driver {", []string{"Leaf"}},
		{"the declaring case's beside an inheriting case's Route", []string{"Trip::driver", "Base::driver"}, "Base", "Route about Base::driver {", []string{"Base", "Commute"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stated strings.Builder
			for _, route := range tt.routes {
				stated.WriteString("\t\tmetadata DiagramLayout::Route about " + route + " { points = (1, 5, 1, 9); }\n")
			}
			src := strings.Replace(caseRoleModel(), "\t}\n}\n", stated.String()+"\t}\n}\n", 1)
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			node, ok := caseRoles(drawn, "driver")[tt.move]
			if !ok {
				t.Fatalf("no driver drawn for %s in %+v", tt.move, drawn.Nodes)
			}
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: rerouteEdgeOf(t, exported.Artifact, node.ID, 777)})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || out.Refused != nil || len(out.Edits) != 1 {
				t.Fatalf("result = %+v, want one edit", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			if !strings.Contains(applied, tt.written) || strings.Count(applied, "Route about") != len(tt.routes)+1-strings.Count(src, tt.written) {
				t.Errorf("want %q among the Routes of:\n%s", tt.written, applied)
			}
			tellChanged(t, s, docURI, applied, 2)
			var got []string
			for owner, e := range caseRoleEdges(render(t, s, docURI, drawn.View), "driver") {
				if len(e.Route) > 0 && e.Route[0].X != 1 {
					got = append(got, owner)
				}
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tt.steered))
			if !slices.Equal(got, want) {
				t.Errorf("cases whose driver edge the import steers = %v, want %v", got, want)
			}
		})
	}
}

// An inline import writes a moved or re-routed role as the panel does in no view: on the
// declaration for the declaring case, in the body of the case it is drawn for otherwise.
func TestImportDiagramInlineOfACasesInheritedRole(t *testing.T) {
	edits := map[string]func(t *testing.T, document, id string, x float64) string{
		"Layout%s { x = 777;":       moveCell,
		"Route%s { points = (777, ": rerouteEdgeOf,
	}
	for written, edited := range edits {
		for _, owner := range []string{"Base", "Trip", "Leaf"} {
			t.Run(written+" of "+owner, func(t *testing.T) {
				src := caseRoleModel()
				s, docURI := renderServer(t, "trips.sysml", src)
				doc := protocol.TextDocumentIdentifier{URI: docURI}
				node := caseRoles(render(t, s, docURI, "Trips::trips"), "driver")[owner]
				exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
				if err != nil {
					t.Fatal(err)
				}
				out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: true, Content: edited(t, exported.Artifact, node.ID, 777)})
				if err != nil {
					t.Fatal(err)
				}
				// A moved node of a view placing nothing imports with the place of every other node.
				if moved := strings.HasPrefix(written, "Layout"); out.Edit == nil || out.Refused != nil || len(out.Edits) == 0 || len(out.Edits) > 1 && !moved {
					t.Fatalf("result = %+v, want one edit", out)
				}
				applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
				want := "actor driver {\n\t\t\t@DiagramLayout::" + strings.Replace(written, "%s", "", 1)
				if owner != "Base" {
					want = "use case def " + owner + " :> " + map[string]string{"Trip": "Base", "Leaf": "Trip"}[owner] +
						" {\n\t\tmetadata DiagramLayout::" + strings.Replace(written, "%s", " about driver", 1)
				}
				if !strings.Contains(applied, want) {
					t.Errorf("want %q in:\n%s", want, applied)
				}
			})
		}
	}
}

// An inline import of an element the exported view states itself rewrites the view's
// statement, the one the view draws by: a move moves the node and cleared waypoints clear.
func TestImportDiagramInlineOverTheViewsOwnStatement(t *testing.T) {
	src := strings.Replace(caseRoleModel("Base::driver 1"), "\t}\n}\n",
		"\t\tmetadata DiagramLayout::Route about Base::driver { points = (1, 5, 1, 9); }\n\t}\n}\n", 1)
	unrouted := regexp.MustCompile(`(?s)(<mxCell [^>]*edge="1"[^>]*(?:source|target)="ID"[^>]*>\s*)<mxGeometry.*?(\s*</mxCell>)`)
	tests := []struct {
		name    string
		edit    func(t *testing.T, document, id string) string
		written string
	}{
		{"a moved node", func(t *testing.T, document, id string) string { return moveCell(t, document, id, 777) },
			"metadata DiagramLayout::Layout about Base::driver { x = 777; y = 5; }"},
		{"cleared waypoints", func(_ *testing.T, document, id string) string {
			edge := regexp.MustCompile(strings.Replace(unrouted.String(), "ID", regexp.QuoteMeta(id), 1))
			return edge.ReplaceAllString(document, `${1}<mxGeometry relative="1" as="geometry"/>${2}`)
		}, "metadata DiagramLayout::Layout about Base::driver { x = 1; y = 5; }\n\t}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			node := caseRoles(drawn, "driver")["Base"]
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: true, Content: tt.edit(t, exported.Artifact, node.ID)})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || len(out.Refused) != 0 || len(out.Edits) != 1 {
				t.Fatalf("result = %+v, want one edit", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			if !strings.Contains(applied, tt.written) || strings.Contains(applied, "@DiagramLayout") {
				t.Fatalf("want %q and nothing inline in:\n%s", tt.written, applied)
			}
			tellChanged(t, s, docURI, applied, 2)
			again := render(t, s, docURI, drawn.View)
			moved := *caseRoles(again, "driver")["Base"].X != *node.X
			routed := len(caseRoleEdges(again, "driver")["Base"].Route) > 0
			if moved != (tt.name == "a moved node") || routed != (tt.name == "a moved node") {
				t.Errorf("moved = %v, routed = %v after %s", moved, routed, tt.name)
			}
		})
	}
}

// A moved note about two cases' roles is imported whole: the import edits it by its own
// declaration, through no one case.
func TestImportDiagramMovesANoteAboutTwoCasesRoles(t *testing.T) {
	const note = `metadata DiagramLayout::Note about Trip::driver, Commute::driver { text = "drives"; x = 10; y = 5; }`
	src := strings.Replace(caseRoleModel(), "\t}\n}\n", "\t\t"+note+"\n\t}\n}\n", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	cell := regexp.MustCompile(`<mxCell id="([^"]+)"[^>]*value="drives"`).FindStringSubmatch(exported.Artifact)
	if cell == nil {
		t.Fatalf("no note cell in:\n%s", exported.Artifact)
	}
	moved := regexp.MustCompile(`(?s)(<mxCell id="`+cell[1]+`".*?<mxGeometry x=")[^"]*`).ReplaceAllString(exported.Artifact, "${1}777")
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: moved})
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit == nil || len(out.Refused) != 0 {
		t.Fatalf("result = %+v, want the note moved", out)
	}
	if applied := applyWorkspaceEdit(t, src, out.Edit, docURI); !strings.Contains(applied, "x = 777") {
		t.Fatalf("want the note at 777 in:\n%s", applied)
	}
}

// An inline import of the declaring case's role leaves a view's statement about an inheriting
// case's alone: the declaring case's node does not read it, so its edit goes beside the element.
func TestImportDiagramInlineBesideAViewsStatementAboutAnInheritingCase(t *testing.T) {
	src := strings.Replace(caseRoleModel("Trip::driver 1"), "\t}\n}\n",
		"\t\tmetadata DiagramLayout::Route about Trip::driver { points = (1, 5, 1, 9); }\n\t}\n}\n", 1)
	src = strings.Replace(src, "actor driver;", "actor driver { @DiagramLayout::Route { points = (2, 5, 2, 9); } }", 1)
	unrouted := `(?s)(<mxCell [^>]*edge="1"[^>]*(?:source|target)="ID"[^>]*>\s*)<mxGeometry.*?(\s*</mxCell>)`
	tests := []struct {
		name string
		edit func(t *testing.T, document, id string) string
	}{
		{"a moved node", func(t *testing.T, document, id string) string { return moveCell(t, document, id, 777) }},
		{"cleared waypoints", func(_ *testing.T, document, id string) string {
			edge := regexp.MustCompile(strings.Replace(unrouted, "ID", regexp.QuoteMeta(id), 1))
			return edge.ReplaceAllString(document, `${1}<mxGeometry relative="1" as="geometry"/>${2}`)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: true,
				Content: tt.edit(t, exported.Artifact, caseRoles(drawn, "driver")["Base"].ID)})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || len(out.Refused) != 0 {
				t.Fatalf("result = %+v, want the edit applied", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			for _, kept := range []string{"Layout about Trip::driver { x = 1; y = 5; }", "Route about Trip::driver { points = (1, 5, 1, 9); }"} {
				if !strings.Contains(applied, kept) || strings.Contains(applied, "about Base::driver") {
					t.Fatalf("want the view's body as it was in:\n%s", applied)
				}
			}
			if moved := tt.name == "a moved node"; strings.Contains(applied, "x = 777") != moved || strings.Contains(applied, "(2, 5, 2, 9)") != moved {
				t.Fatalf("want the edit of %s inline on Base's driver in:\n%s", tt.name, applied)
			}
		})
	}
}

// An inline import recoloring the declaring case's edge to a role beside a view's Style of
// an inheriting case's writes Base's Style beside the role, and the drawing follows it.
func TestImportDiagramInlineRecolorsARoleEdgeBesideAViewsStyleOfAnInheritingCase(t *testing.T) {
	src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"), "\t}\n}\n",
		"\t\tmetadata DiagramLayout::Style about Trip::driver { line = \"#FF0000\"; }\n\t}\n}\n", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	drawn := render(t, s, docURI, "Trips::trips")
	exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	edge := regexp.MustCompile(`(endArrow=none;)(" edge="1" parent="1" source="` + regexp.QuoteMeta(caseRoles(drawn, "driver")["Base"].ID) + `")`)
	if !edge.MatchString(exported.Artifact) {
		t.Fatalf("no uncolored edge of Base's driver in the export:\n%s", exported.Artifact)
	}
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: true,
		Content: edge.ReplaceAllString(exported.Artifact, "${1}strokeColor=#00FF00;${2}")})
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit == nil || len(out.Refused) != 0 || len(out.Edits) != 1 {
		t.Fatalf("result = %+v, want one edit", out)
	}
	applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
	if !strings.Contains(applied, `Style about Trip::driver { line = "#FF0000"; }`) || strings.Contains(applied, "Style about Base::driver") {
		t.Fatalf("want the view's body as it was in:\n%s", applied)
	}
	tellChanged(t, s, docURI, applied, 2)
	lines := map[string]string{}
	for owner, e := range caseRoleEdges(render(t, s, docURI, drawn.View), "driver") {
		if e.Style != nil {
			lines[owner] = e.Style.Line
		}
	}
	if want := map[string]string{"Base": "#00FF00", "Commute": "#00FF00", "Trip": "#FF0000", "Leaf": "#FF0000"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("line of driver's edge per case = %v, want %v in:\n%s", lines, want, applied)
	}
}

// A recolored edge of a role is imported as the Style of the case whose edge it is: the
// view's statement naming it as that case's is rewritten, and no other case's is written.
func TestImportDiagramRecolorsARoleEdgeAsItsCases(t *testing.T) {
	src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"), "\t}\n}\n",
		"\t\tmetadata DiagramLayout::Style about Trip::driver { fill = \"#B3D9FF\"; line = \"#236FA1\"; italic = true; }\n\t}\n}\n", 1)
	src = strings.Replace(src, "actor driver;", "actor driver { @DiagramLayout::Style { fill = \"#EAB676\"; line = \"#963D14\"; bold = true; } }", 1)
	base, trip := `@DiagramLayout::Style { fill = "#EAB676"; line = "#963D14"; bold = true; }`,
		`Style about Trip::driver { fill = "#B3D9FF"; line = "#236FA1"; italic = true; }`
	tests := []struct {
		name, through string
		inline        bool
		want, kept    string
		lines         map[string]string
	}{
		{"an inheriting case's edge, beside the elements", "Trip", true,
			`Style about Trip::driver { fill = "#B3D9FF"; line = "#C000D0"; italic = true; }`, base,
			map[string]string{"Base": "#963D14", "Commute": "#963D14", "Trip": "#C000D0", "Leaf": "#C000D0"}},
		{"an inheriting case's edge, in the view", "Trip", false,
			`Style about Trip::driver { fill = "#B3D9FF"; line = "#C000D0"; italic = true; }`, base,
			map[string]string{"Base": "#963D14", "Commute": "#963D14", "Trip": "#C000D0", "Leaf": "#C000D0"}},
		{"the declaring case's edge, beside the elements", "Base", true,
			`@DiagramLayout::Style { fill = "#EAB676"; line = "#C000D0"; bold = true; }`, trip,
			map[string]string{"Base": "#C000D0", "Commute": "#C000D0", "Trip": "#236FA1", "Leaf": "#236FA1"}},
		{"the declaring case's edge, in the view", "Base", false,
			`Style about Trips::Base::driver { fill = "#EAB676"; line = "#C000D0"; bold = true; }`, trip,
			map[string]string{"Base": "#C000D0", "Commute": "#C000D0", "Trip": "#236FA1", "Leaf": "#236FA1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edge := regexp.MustCompile(`strokeColor=#[0-9A-F]{6};([^"]*" edge="1" parent="1" source="` + regexp.QuoteMeta(caseRoles(drawn, "driver")[tt.through].ID) + `")`)
			if !edge.MatchString(exported.Artifact) {
				t.Fatalf("no colored edge of %s's driver in the export:\n%s", tt.through, exported.Artifact)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: tt.inline,
				Content: edge.ReplaceAllString(exported.Artifact, "strokeColor=#C000D0;${1}")})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || len(out.Refused) != 0 || len(out.Edits) != 1 {
				t.Fatalf("result = %+v, want one edit", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			if !strings.Contains(applied, tt.want) || !strings.Contains(applied, tt.kept) || strings.Count(applied, "Style") != 2+strings.Count(tt.want, "Trips::Base") {
				t.Fatalf("want %q beside %q and no other Style in:\n%s", tt.want, tt.kept, applied)
			}
			tellChanged(t, s, docURI, applied, 2)
			again := render(t, s, docURI, drawn.View)
			lines := map[string]string{}
			for owner, e := range caseRoleEdges(again, "driver") {
				if e.Style != nil {
					lines[owner] = e.Style.Line
				}
			}
			if !reflect.DeepEqual(lines, tt.lines) {
				t.Errorf("line of driver's edge per case = %v, want %v", lines, tt.lines)
			}
			if len(again.Notices) != len(drawn.Notices) {
				t.Errorf("notices = %v, want those before: %v", again.Notices, drawn.Notices)
			}
		})
	}
}

// A role's node and its edge share the Style naming the role as their case's: an import
// changing both writes both changes, and one resetting a color a general's Style gives
// leaves the case an empty Style of its own, so the general's keeps coloring the others.
func TestImportDiagramRoleStyleSharedByNodeAndEdge(t *testing.T) {
	strokeOf := func(node, to string) func(string) string {
		return func(a string) string {
			return regexp.MustCompile(`strokeColor=#[0-9A-F]{6};([^"]*" edge="1" parent="1" source="`+node+`")`).ReplaceAllString(a, to+"${1}")
		}
	}
	stroke := func(to string) func(string) string { return strokeOf("n5", to) }
	tests := []struct {
		name   string
		styles []string
		edit   func(string) string
		want   []string
		lines  map[string]string
		fill   string
	}{
		{"node and edge recolored together", []string{`Trip::driver { fill = "#B3D9FF"; line = "#236FA1"; }`},
			func(a string) string {
				a = regexp.MustCompile(`(?s)(<object id="n5".*?)fillColor=#B3D9FF`).ReplaceAllString(a, "${1}fillColor=#00FF00")
				return stroke("strokeColor=#C000D0;")(a)
			},
			[]string{`Style about Trip::driver { fill = "#00FF00"; line = "#C000D0"; }`},
			map[string]string{"Trip": "#C000D0", "Leaf": "#C000D0"}, "#00FF00"},
		{"the declaring case's node and edge recolored together", []string{`Base::driver { fill = "#B3D9FF"; line = "#236FA1"; }`},
			func(a string) string {
				a = regexp.MustCompile(`(?s)(<object id="n2".*?)fillColor=#B3D9FF`).ReplaceAllString(a, "${1}fillColor=#00FF00")
				return strokeOf("n2", "strokeColor=#C000D0;")(a)
			},
			[]string{`Style about Base::driver { fill = "#00FF00"; line = "#C000D0"; }`},
			map[string]string{"Base": "#C000D0", "Commute": "#C000D0", "Trip": "#C000D0", "Leaf": "#C000D0"}, "#00FF00"},
		{"a general's color reset", []string{`Base::driver { line = "#236FA1"; }`}, stroke(""),
			[]string{`Style about Base::driver { line = "#236FA1"; }`, `Style about Trips::Trip::driver { }`},
			map[string]string{"Base": "#236FA1", "Commute": "#236FA1"}, ""},
		{"its own color reset beside a general's", []string{`Base::driver { line = "#236FA1"; }`, `Trip::driver { line = "#111111"; }`}, stroke(""),
			[]string{`Style about Base::driver { line = "#236FA1"; }`, `Style about Trip::driver { }`},
			map[string]string{"Base": "#236FA1", "Commute": "#236FA1"}, ""},
	}
	for _, tt := range tests {
		for _, inline := range []bool{false, true} {
			t.Run(tt.name+" inline="+strconv.FormatBool(inline), func(t *testing.T) {
				stated := ""
				for _, style := range tt.styles {
					stated += "\t\tmetadata DiagramLayout::Style about " + style + "\n"
				}
				src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"), "\t}\n}\n", stated+"\t}\n}\n", 1)
				s, docURI := renderServer(t, "trips.sysml", src)
				doc := protocol.TextDocumentIdentifier{URI: docURI}
				drawn := render(t, s, docURI, "Trips::trips")
				if id := caseRoles(drawn, "driver")["Trip"].ID; id != "n5" {
					t.Fatalf("Trip's driver is node %s, want n5", id)
				}
				exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
				if err != nil {
					t.Fatal(err)
				}
				content := tt.edit(exported.Artifact)
				if content == exported.Artifact {
					t.Fatalf("the edit changes nothing in:\n%s", exported.Artifact)
				}
				out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: inline, Content: content})
				if err != nil {
					t.Fatal(err)
				}
				if out.Edit == nil || len(out.Refused) != 0 || len(out.Edits) != 1 {
					t.Fatalf("result = %+v, want one edit", out)
				}
				applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
				for _, want := range tt.want {
					if !strings.Contains(applied, want) {
						t.Fatalf("want %q in:\n%s", want, applied)
					}
				}
				if got := strings.Count(applied, "Style"); got != len(tt.want) {
					t.Fatalf("%d Styles, want %d, in:\n%s", got, len(tt.want), applied)
				}
				tellChanged(t, s, docURI, applied, 2)
				again := render(t, s, docURI, drawn.View)
				lines := map[string]string{}
				for owner, e := range caseRoleEdges(again, "driver") {
					if e.Style != nil && e.Style.Line != "" {
						lines[owner] = e.Style.Line
					}
				}
				if !reflect.DeepEqual(lines, tt.lines) {
					t.Errorf("line of driver's edge per case = %v, want %v", lines, tt.lines)
				}
				fill := ""
				if node := caseRoles(again, "driver")["Trip"]; node.Style != nil {
					fill = node.Style.Fill
				}
				if fill != tt.fill {
					t.Errorf("fill of Trip's driver = %q, want %q", fill, tt.fill)
				}
				if len(again.Notices) != len(drawn.Notices) {
					t.Errorf("notices = %v, want those before: %v", again.Notices, drawn.Notices)
				}
			})
		}
	}
}
