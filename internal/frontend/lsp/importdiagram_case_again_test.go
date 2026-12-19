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
				edge := regexp.MustCompile(`strokeColor=#236FA1;([^"]*" edge="1" parent="frame" source="` + id + `")`)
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
	t.Parallel()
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

// A draw.io file recoloring a role colored by the Style in its declaration and resetting the color
// of the copy another case draws of it, in either order: the one Style is about both, so nothing is written.
func TestImportDiagramRecolorsARoleAndResetsItsSpecializationsBesideTheElements(t *testing.T) {
	t.Parallel()
	src := strings.Replace(caseRoleModel("Base::driver 1", "Base 300", "Trip 600", "Leaf 900"),
		"actor driver;", "actor driver { @DiagramLayout::Style { fill = \"#B3D9FF\"; line = \"#236FA1\"; } }", 1)
	for _, c := range []struct{ recolored, reset string }{{"Base", "Trip"}, {"Trip", "Base"}} {
		t.Run(c.recolored+" recolored, "+c.reset+" reset", func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "Trips::trips")
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::trips", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edited := exported.Artifact
			for through, fill := range map[string]string{c.recolored: "fillColor=#00FF00;", c.reset: ""} {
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
		})
	}
}

// TestImportDiagramRecolorsAMemberApartInTwoNestedViews recolors a member in one view and its inheritor's,
// styled on its own, in a view nested beside it: each view's Style is its own, so both are written.
func TestImportDiagramRecolorsAMemberApartInTwoNestedViews(t *testing.T) {
	t.Parallel()
	const cases = `package Trips {
	private import OpenSysMLRenderings::*;
	private import DiagramLayout::*;
	use case def Base {
		subject s;
		actor driver;
	}
	use case def Trip :> Base;
	part def Site;
	view v : StandardViewDefinitions::GeneralView {
		expose Site;
		view n : CaseView {
			expose Base; expose Trip;
			metadata Layout about Base { x = 300; y = 400; }
			metadata Layout about Trip { x = 600; y = 400; }
			metadata Layout about Base::driver { x = 1; y = 400; }
			metadata Layout about Trip::driver { x = 1; y = 500; }
			metadata Style about Base::driver { fill = "#B3D9FF"; }
		}
		view o : CaseView {
			expose Base; expose Trip;
			metadata Layout about Base { x = 300; y = 800; }
			metadata Layout about Trip { x = 600; y = 800; }
			metadata Layout about Base::driver { x = 1; y = 800; }
			metadata Layout about Trip::driver { x = 1; y = 900; }
			metadata Style about Base::driver { fill = "#B3D9FF"; }
			metadata Style about Trip::driver { fill = "#C0C0C0"; }
		}
	}
}
`
	const parts = `package Trips {
	private import DiagramLayout::*;
	part def Base {
		part valve { @DiagramLayout::Style { fill = "#B3D9FF"; } }
	}
	part def Trip :> Base;
	view v : StandardViewDefinitions::GeneralView {
		expose Base::**; expose Trip::**;
		view n : StandardViewDefinitions::GeneralView {
			expose Trip::**;
			metadata Style about Trip::valve { fill = "#C0C0C0"; }
		}
	}
}
`
	for _, c := range []struct {
		name, src     string
		first, second string
		inline        bool
		want          *strings.Replacer
	}{
		{"two case views, in the views", cases, "n4", "n14", false, strings.NewReplacer(`about Base::driver { fill = "#B3D9FF"; }
		}
		view o`, `about Base::driver { fill = "#FF0000"; }
		}
		view o`, "#C0C0C0", "#00FF00")},
		{"a declaration's Style and a nested view's, beside the elements", parts, "n1", "n6", true,
			strings.NewReplacer("#B3D9FF", "#FF0000", "#C0C0C0", "#00FF00")},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", c.src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::v", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edited := exported.Artifact
			for _, recolor := range []struct{ was, id, now string }{{"#B3D9FF", c.first, "#FF0000"}, {"#C0C0C0", c.second, "#00FF00"}} {
				node := regexp.MustCompile(`(<object id="` + recolor.id + `"[^>]*>\s*<mxCell style="[^"]*fillColor=)` + recolor.was + `;`)
				if !node.MatchString(edited) {
					t.Fatalf("no node %s filled %s in the export:\n%s", recolor.id, recolor.was, edited)
				}
				edited = node.ReplaceAllString(edited, "${1}"+recolor.now+";")
			}
			params := &ImportDiagramParams{TextDocument: doc, View: "Trips::v", Content: edited}
			if c.inline {
				params = &ImportDiagramParams{TextDocument: doc, Inline: true, Content: edited}
			}
			out, err := s.ImportDiagram(params)
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil {
				t.Fatalf("import = %+v, want both recolors written", out)
			}
			if applied, want := applyWorkspaceEdit(t, c.src, out.Edit, docURI), c.want.Replace(c.src); applied != want {
				t.Errorf("import wrote:\n%s\nwant:\n%s", applied, want)
			}
		})
	}
}

// TestImportDiagramClearsARoleInOneNestedViewAndRecolorsItInAnother clears the Style one nested view
// states of a specialization's role and recolors the role in another: the cleared node stays cleared.
func TestImportDiagramClearsARoleInOneNestedViewAndRecolorsItInAnother(t *testing.T) {
	t.Parallel()
	const src = `package Trips {
	private import OpenSysMLRenderings::*;
	private import DiagramLayout::*;
	use case def Base {
		subject s;
		actor driver;
	}
	use case def Trip :> Base;
	part def Site;
	view v : StandardViewDefinitions::GeneralView {
		expose Site;
		view n : CaseView {
			expose Base; expose Trip;
			metadata Layout about Base { x = 300; y = 400; }
			metadata Layout about Trip { x = 600; y = 400; }
			metadata Layout about Base::driver { x = 1; y = 400; }
			metadata Layout about Trip::driver { x = 1; y = 500; }
			metadata Style about Trip::driver { fill = "#C0C0C0"; }
		}
		view o : CaseView {
			expose Base; expose Trip;
			metadata Layout about Base { x = 300; y = 800; }
			metadata Layout about Trip { x = 600; y = 800; }
			metadata Layout about Base::driver { x = 1; y = 800; }
			metadata Layout about Trip::driver { x = 1; y = 900; }
		}
	}
}
`
	const cleared, empty = "n7", "metadata Style about Trip::driver { }"
	for _, c := range []struct {
		name, recolored string
		inline, emptied bool
		written         string
	}{
		{"its general's, beside the elements", "n11", true, true, "actor driver {\n\t\t\t@DiagramLayout::Style { fill = \"#00FF00\"; }\n\t\t}"},
		{"its own, beside the elements", "n14", true, true, "use case def Trip :> Base {\n\t\tmetadata DiagramLayout::Style about driver { fill = \"#00FF00\"; }\n\t}"},
		// One stated in the other view draws nothing of the cleared one, whose Style is removed.
		{"its general's, in the other view", "n11", false, false, "metadata DiagramLayout::Style about Trips::Base::driver { fill = \"#00FF00\"; }"},
		{"its own, in the other view", "n14", false, false, "metadata DiagramLayout::Style about Trips::Trip::driver { fill = \"#00FF00\"; }"},
		{"its general's, in the same view", "n4", false, true, "metadata DiagramLayout::Style about Trips::Base::driver { fill = \"#00FF00\"; }"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::v", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edited := exported.Artifact
			for id, edit := range map[string][2]string{cleared: {"fillColor=#C0C0C0;", ""}, c.recolored: {"", "fillColor=#00FF00;"}} {
				node := regexp.MustCompile(`(<object id="` + id + `"[^>]*>\s*<mxCell style="[^"]*)` + edit[0])
				if !node.MatchString(edited) {
					t.Fatalf("no driver %s to edit in the export:\n%s", id, edited)
				}
				edited = node.ReplaceAllString(edited, "${1}"+edit[1])
			}
			params := &ImportDiagramParams{TextDocument: doc, View: "Trips::v", Content: edited}
			if c.inline {
				params = &ImportDiagramParams{TextDocument: doc, Inline: true, Content: edited}
			}
			out, err := s.ImportDiagram(params)
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil {
				t.Fatalf("import = %+v, want the clear and the recolor written", out)
			}
			applied := applyWorkspaceEdit(t, src, out.Edit, docURI)
			if !strings.Contains(applied, c.written) {
				t.Errorf("import wrote no %q:\n%s", c.written, applied)
			}
			if strings.Contains(applied, "#C0C0C0") || strings.Contains(applied, empty) != c.emptied {
				t.Errorf("import left an empty Style in the cleared view = %v, want %v, and no fill of it:\n%s", !c.emptied, c.emptied, applied)
			}
		})
	}
}

// TestImportDiagramRecolorsAMemberAndItsNestedCopyApartInEitherOrder recolors a member and the copy a nested
// view draws where one Style in the member's body draws both: refused in the same words beside the elements, written in the views.
func TestImportDiagramRecolorsAMemberAndItsNestedCopyApartInEitherOrder(t *testing.T) {
	t.Parallel()
	const src = `package Trips {
	private import DiagramLayout::*;
	part def Base {
		part valve { @DiagramLayout::Style { fill = "#B3D9FF"; } }
	}
	part def Trip :> Base;
	view v : StandardViewDefinitions::GeneralView {
		expose Base::**; expose Trip::**;
		view n : StandardViewDefinitions::GeneralView {
			expose Trip::**;
		}
	}
}
`
	const refusal = "one Style is about Trips::Base::valve and Trips::Trip::valve; edit them alike"
	// In the views, the nested view's copy takes a Style of its own there and v's copy follows the member's.
	written := strings.NewReplacer(`expose Trip::**;
		}
`, `expose Trip::**;
			metadata DiagramLayout::Style about Trips::Trip::valve { fill = "#00FF00"; }
		}
		metadata DiagramLayout::Style about Trips::Base::valve { fill = "#FF0000"; }
`).Replace(src)
	for _, c := range []struct {
		name           string
		inheritedFirst bool
		inline         bool
	}{
		{"beside the elements, the member's node first", false, true},
		{"beside the elements, the inherited copy's node first", true, true},
		{"in the views, the member's node first", false, false},
		{"in the views, the inherited copy's node first", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "Trips::v", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			edited := exported.Artifact
			for _, recolor := range [][2]string{{"n1", "#FF0000"}, {"n6", "#00FF00"}} {
				node := regexp.MustCompile(`(<object id="` + recolor[0] + `"[^>]*>\s*<mxCell style="[^"]*fillColor=)#B3D9FF;`)
				if !node.MatchString(edited) {
					t.Fatalf("no node %s filled #B3D9FF in the export:\n%s", recolor[0], edited)
				}
				edited = node.ReplaceAllString(edited, "${1}"+recolor[1]+";")
			}
			if c.inheritedFirst {
				cell := regexp.MustCompile(`(?s)[ \t]*<object id="n6".*?</object>\n`)
				moved, before := cell.FindString(edited), regexp.MustCompile(`[ \t]*<object id="n1"`)
				edited = cell.ReplaceAllString(edited, "")
				at := before.FindStringIndex(edited)
				if moved == "" || at == nil {
					t.Fatalf("no n1 and n6 cells in the export:\n%s", edited)
				}
				edited = edited[:at[0]] + moved + edited[at[0]:]
			}
			params := &ImportDiagramParams{TextDocument: doc, View: "Trips::v", Content: edited}
			if c.inline {
				params = &ImportDiagramParams{TextDocument: doc, Inline: true, Content: edited}
			}
			out, err := s.ImportDiagram(params)
			if err != nil {
				t.Fatal(err)
			}
			if !c.inline {
				if out.Edit == nil {
					t.Fatalf("import = %+v, want both recolors written", out)
				}
				if applied := applyWorkspaceEdit(t, src, out.Edit, docURI); applied != written {
					t.Errorf("import wrote:\n%s\nwant:\n%s", applied, written)
				}
				return
			}
			if out.Edit != nil || len(out.Refused) != 1 || out.Refused[0].Message != refusal {
				t.Fatalf("import = %+v, want nothing written and the one refusal %q", out, refusal)
			}
		})
	}
}
