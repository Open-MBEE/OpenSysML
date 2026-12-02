//go:build !sysml_lsp_core

package lsp

import (
	"regexp"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

// A draw.io file recoloring one case's role and its edge, imported and then imported again
// untouched, writes once: the second import states the other cases' nodes as they were drawn
// before the first, which the Style they all share no longer gives them, and is refused.
func TestImportDiagramOfARecoloredRoleAgainWritesNothing(t *testing.T) {
	for _, through := range []string{"Base", "Trip"} {
		for _, inline := range []bool{false, true} {
			name := through + "'s driver, in the view"
			if inline {
				name = through + "'s driver, beside the elements"
			}
			t.Run(name, func(t *testing.T) {
				src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"), "\t}\n}\n",
					"\t\tmetadata DiagramLayout::Style about "+through+"::driver { fill = \"#B3D9FF\"; line = \"#236FA1\"; }\n\t}\n}\n", 1)
				s, docURI := renderServer(t, "trips.sysml", src)
				doc := protocol.TextDocumentIdentifier{URI: docURI}
				drawn := render(t, s, docURI, "Trips::trips")
				exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
				if err != nil {
					t.Fatal(err)
				}
				id := regexp.QuoteMeta(caseRoles(drawn, "driver")[through].ID)
				node := regexp.MustCompile(`(<object id="` + id + `"[^>]*>\s*<mxCell style="[^"]*)fillColor=#B3D9FF;`)
				edge := regexp.MustCompile(`strokeColor=#236FA1;([^"]*" edge="1" parent="1" source="` + id + `")`)
				if !node.MatchString(exported.Artifact) || !edge.MatchString(exported.Artifact) {
					t.Fatalf("no colored node and edge of %s's driver in the export:\n%s", through, exported.Artifact)
				}
				edited := edge.ReplaceAllString(node.ReplaceAllString(exported.Artifact, "${1}fillColor=#00FF00;"), "strokeColor=#C000D0;${1}")
				out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: inline, Content: edited})
				if err != nil {
					t.Fatal(err)
				}
				if out.Edit == nil || len(out.Refused) != 0 || len(out.Edits) != 1 {
					t.Fatalf("first import = %+v, want one edit", out)
				}
				applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
				if want := `Style about ` + through + `::driver { fill = "#00FF00"; line = "#C000D0"; }`; !strings.Contains(applied, want) {
					t.Fatalf("want %q in:\n%s", want, applied)
				}
				tellChanged(t, s, docURI, applied, 2)
				again, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: inline, Content: edited})
				if err != nil {
					t.Fatal(err)
				}
				if again.Edit != nil || len(again.Refused) == 0 {
					t.Fatalf("second import = %+v, want it refused and nothing written", again)
				}
				if !strings.Contains(again.Refused[0].Message, "edit them alike") {
					t.Errorf("second import refused with %q, want the nodes named to edit alike", again.Refused[0].Message)
				}
			})
		}
	}
}

// A draw.io file recoloring a case's role and the role of a case specializing it, each with a
// Style of its own, differently: each Style is rewritten, as neither node follows the other's.
func TestImportDiagramRecolorsACasesRoleAndItsSpecializationsApart(t *testing.T) {
	for _, inline := range []bool{false, true} {
		name := "in the view"
		if inline {
			name = "beside the elements"
		}
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"), "\t}\n}\n",
				"\t\tmetadata DiagramLayout::Style about Base::driver { fill = \"#B3D9FF\"; }\n"+
					"\t\tmetadata DiagramLayout::Style about Trip::driver { fill = \"#FFCC00\"; }\n\t}\n}\n", 1)
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edited := exported.Artifact
			for through, colors := range map[string][2]string{"Base": {"#B3D9FF", "#00FF00"}, "Trip": {"#FFCC00", "#FF0000"}} {
				id := regexp.QuoteMeta(caseRoles(drawn, "driver")[through].ID)
				node := regexp.MustCompile(`(<object id="` + id + `"[^>]*>\s*<mxCell style="[^"]*)fillColor=` + colors[0] + `;`)
				if !node.MatchString(edited) {
					t.Fatalf("no node of %s's driver filled %s in the export:\n%s", through, colors[0], edited)
				}
				edited = node.ReplaceAllString(edited, "${1}fillColor="+colors[1]+";")
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: inline, Content: edited})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || len(out.Refused) != 0 {
				t.Fatalf("import = %+v, want both Styles rewritten", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			for _, want := range []string{`Style about Base::driver { fill = "#00FF00"; }`, `Style about Trip::driver { fill = "#FF0000"; }`} {
				if !strings.Contains(applied, want) {
					t.Errorf("want %q in:\n%s", want, applied)
				}
			}
		})
	}
}

// A draw.io file recoloring a role by the Style in its declaration and resetting the color of
// the role a specializing case inherits: the one Style is about both, so nothing is written.
func TestImportDiagramRecolorsARoleAndResetsItsSpecializationsBesideTheElements(t *testing.T) {
	src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"),
		"actor driver;", "actor driver { @DiagramLayout::Style { fill = \"#B3D9FF\"; line = \"#236FA1\"; } }", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	drawn := render(t, s, docURI, "Trips::trips")
	exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	edited := exported.Artifact
	for through, fill := range map[string]string{"Base": "fillColor=#00FF00;", "Trip": ""} {
		id := regexp.QuoteMeta(caseRoles(drawn, "driver")[through].ID)
		node := regexp.MustCompile(`(<object id="` + id + `"[^>]*>\s*<mxCell style="[^"]*)fillColor=#B3D9FF;`)
		if !node.MatchString(edited) {
			t.Fatalf("no node of %s's driver filled #B3D9FF in the export:\n%s", through, edited)
		}
		edited = node.ReplaceAllString(edited, "${1}"+fill)
	}
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: true, Content: edited})
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit != nil || len(out.Refused) != 1 || !strings.Contains(out.Refused[0].Message, "edit them alike") {
		t.Fatalf("import = %+v, want it refused with nothing written", out)
	}
}
