//go:build !sysml_lsp_core

package lsp

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A statement about one case's role and a namesake case's, written by a shorter name that
// ends the first's, is about two: a drag through the first splits its own out.
func TestApplyModelEditThroughOneCaseOfAStatementAboutItsNamesake(t *testing.T) {
	const src = `package Trips {
	use case def Base {
		subject s;
		actor driver;
	}
	use case def Trip :> Base;
}
package Other {
	use case def Trip :> Trips::Base;
}
package Views {
	private import OpenSysMLRenderings::*;
	private import Other::Trip;
	view both : CaseView {
		expose Trips::Trip; expose Other::Trip;
		metadata DiagramLayout::Layout about Trips::Trip::driver, Trip::driver { x = 10; y = 5; }
	}
}
`
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Views::both")
	out := applyModelEdit(t, s, docURI, drawn.Version,
		ModelEditOperation{Kind: EditSetLayout, Target: "Trips::Trip::driver", View: "Views::both", Layout: &ModelEditLayout{X: float(50), Y: float(5)}})
	applied, _ := redraw(t, s, docURI, src, out, 2, "Views::both")
	for _, want := range []string{"Layout about Trip::driver { x = 10; y = 5; }", "Layout about Trips::Trip::driver { x = 50; y = 5; }"} {
		if strings.Count(applied, want) != 1 {
			t.Errorf("want one %q in:\n%s", want, applied)
		}
	}
}

// A note about two cases' roles reached by its own declaration is edited whole: the edit
// goes through no one case, so it is not refused as shared.
func TestApplyModelEditOfADeclaredNoteAboutTwoCasesRoles(t *testing.T) {
	t.Parallel()
	const note = `metadata DiagramLayout::Note about Trip::driver, Commute::driver { text = "drives"; x = 10; y = 5; }`
	src := strings.Replace(caseRoleModel(), "\t}\n}\n", "\t\t"+note+"\n\t}\n}\n", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Trips::trips")
	noteRange := spanToRange([]byte(src), source.Span{Offset: strings.Index(src, note), Len: len(note)})
	out := applyModelEdit(t, s, docURI, drawn.Version,
		ModelEditOperation{Kind: EditSetNote, Declaration: &noteRange, Note: &ModelEditNote{Text: "drives", X: 130, Y: 50}})
	if len(out.Refused) != 0 || out.Edit == nil {
		t.Fatalf("result = %+v, want the note moved", out)
	}
}

// A statement naming one case's role twice is about that case alone: an edit through it
// is applied, rewriting the statement.
func TestApplyModelEditThroughACaseOfAStatementRepeatingIt(t *testing.T) {
	t.Parallel()
	src := caseRoleModel("Trip::driver, Trip::driver 10")
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Trips::trips")
	out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(caseRoles(drawn, "driver")["Trip"], "Trips::trips", 50))
	if len(out.Refused) != 0 || out.Edit == nil {
		t.Fatalf("result = %+v, want the drag applied", out)
	}
}

// A statement about one case's role and the role an unrelated case declares under the same
// name is about two nodes: an edit through either, the declaring case included, splits its own out.
func TestApplyModelEditThroughOneCaseOfAStatementAboutAnotherCasesOwnRole(t *testing.T) {
	model := strings.Replace(caseRoleModel(), "\tview trips", "\tuse case def Other {\n\t\tsubject s;\n\t\tactor driver;\n\t}\n\tview trips", 1)
	model = strings.Replace(model, "expose Leaf;", "expose Leaf; expose Other;", 1)
	for _, about := range []string{"Trip::driver, Other::driver", "Base::driver, Other::driver", "Other::driver, Base::driver"} {
		first, second, _ := strings.Cut(about, ", ")
		for _, through := range []string{strings.TrimSuffix(first, "::driver"), strings.TrimSuffix(second, "::driver")} {
			for _, kind := range []string{"Layout", "Route"} {
				t.Run(kind+" through "+through+" about "+about, func(t *testing.T) {
					stated := "\t\tmetadata DiagramLayout::Layout about " + about + " { x = 10; y = 5; }\n" +
						"\t\tmetadata DiagramLayout::Route about " + about + " { points = (10, 5, 10, 9); }\n"
					src := strings.Replace(model, "\t}\n}\n", stated+"\t}\n}\n", 1)
					s, docURI := renderServer(t, "trips.sysml", src)
					drawn := render(t, s, docURI, "Trips::trips")
					op := dragTo(caseRoles(drawn, "driver")[through], "Trips::trips", 50)
					if kind == "Route" {
						op = steerTo(caseRoleEdges(drawn, "driver")[through], "Trips::trips", 50)
					}
					out := applyModelEdit(t, s, docURI, drawn.Version, op)
					_, again := redraw(t, s, docURI, src, out, 2, "Trips::trips")
					for owner, was := range caseRoles(drawn, "driver") {
						node, e := caseRoles(again, "driver")[owner], caseRoleEdges(again, "driver")[owner]
						follows := owner == through || through != "Other" && owner != "Other" && caseFollows(owner, through, first, second)
						switch {
						case !follows && (placedX(node) != placedX(was) || !slices.Equal(e.Route, caseRoleEdges(drawn, "driver")[owner].Route)):
							t.Errorf("%s's driver is at x = %v routed %v after the edit, want it kept at %v", owner, placedX(node), e.Route, placedX(was))
						case follows && kind == "Layout" && placedX(node) != 50:
							t.Errorf("%s's driver is at x = %v, want 50", owner, placedX(node))
						case follows && kind == "Route" && (len(e.Route) == 0 || e.Route[0].X != 50):
							t.Errorf("%s's Route = %v, want through x = 50", owner, e.Route)
						}
					}
				})
			}
		}
	}
}

// A Layout stated beside the cases about two of their roles, in a model with no view to draw it,
// is split by a drag through one case in the panel's own drawing, as a Route steered there is.
func TestApplyModelEditInNoViewOfAStatementAboutTwoCasesNoViewDraws(t *testing.T) {
	const src = `package InlineQA {
 private import DiagramLayout::*;
 part def Person;
 use case def Base {
   @DiagramLayout::Layout { x = 400; y = 30; }
   subject s : Person;
   actor driver : Person { @DiagramLayout::Layout { x = 80; y = 80; } }
 }
 use case def Commute :> Base { @DiagramLayout::Layout { x = 400; y = 370; } }
 use case def Leaf :> Trip { @DiagramLayout::Layout { x = 400; y = 540; } }
 use case def Trip :> Base { @DiagramLayout::Layout { x = 400; y = 200; } }
        metadata Layout about Trip::driver, Commute::driver { x = 160; y = 220; }
        metadata Route about Trip::driver, Commute::driver { points = (10, 5, 10, 9); }
}
`
	edits := map[string]func(n RenderNode, e RenderEdge) ModelEditOperation{
		"drag":  func(n RenderNode, _ RenderEdge) ModelEditOperation { return dragTo(n, "", 50) },
		"steer": func(_ RenderNode, e RenderEdge) ModelEditOperation { return steerTo(e, "", 50) },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			s, docURI := renderServer(t, "trips.sysml", src)
			drawn := render(t, s, docURI, "#case")
			var node RenderNode
			var edge RenderEdge
			for _, n := range drawn.Nodes {
				if n.Name == "driver" && n.PlacedAs != nil && n.PlacedAs.Target == "InlineQA::Trip::driver" {
					node = n
				}
			}
			for _, e := range drawn.Edges {
				if e.From == node.ID || e.To == node.ID {
					edge = e
				}
			}
			if node.ID == "" || edge.From == "" {
				t.Fatalf("the drawing has no driver of Trip joined to it: %+v", drawn.Nodes)
			}
			out := applyModelEdit(t, s, docURI, drawn.Version, edit(node, edge))
			applied, _ := redraw(t, s, docURI, src, out, 2, "#case")
			kept := map[string]string{
				"drag":  "metadata Layout about Commute::driver { x = 160; y = 220; }",
				"steer": "metadata Route about Commute::driver { points = (10, 5, 10, 9); }",
			}[name]
			own := map[string]string{"drag": "Layout about Trip::driver { x = 50; y = 5; }", "steer": "Route about Trip::driver { points = (50"}[name]
			if !strings.Contains(applied, kept) || !strings.Contains(applied, own) {
				t.Errorf("the model after the edit, want %q kept and %q split out:\n%s", kept, own, applied)
			}
		})
	}
}

// A Layout stated beside the cases naming one case's role twice is about that role alone: a
// drag through the case in the panel's own drawing rewrites the statement in place.
func TestApplyModelEditInNoViewOfAStatementRepeatingACasesRole(t *testing.T) {
	const src = `package InlineQA {
 private import DiagramLayout::*;
 part def Person;
 use case def Base {
   @DiagramLayout::Layout { x = 400; y = 30; }
   subject s : Person;
   actor driver : Person { @DiagramLayout::Layout { x = 80; y = 80; } }
 }
 use case def Commute :> Base { @DiagramLayout::Layout { x = 400; y = 370; } }
 use case def Leaf :> Trip { @DiagramLayout::Layout { x = 400; y = 540; } }
 use case def Trip :> Base { @DiagramLayout::Layout { x = 400; y = 200; } }
        metadata Layout about Trip::driver, Trip::driver { x = 160; y = 220; }
}
`
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "#case")
	at := slices.IndexFunc(drawn.Nodes, func(n RenderNode) bool {
		return n.Name == "driver" && n.PlacedAs != nil && n.PlacedAs.Target == "InlineQA::Trip::driver"
	})
	if at < 0 {
		t.Fatalf("the drawing has no driver of Trip: %+v", drawn.Nodes)
	}
	out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(drawn.Nodes[at], "", 50))
	applied, _ := redraw(t, s, docURI, src, out, 2, "#case")
	if want := "metadata Layout about Trip::driver, Trip::driver { x = 50; y = 5; }"; !strings.Contains(applied, want) || strings.Count(applied, "Layout about") != 1 {
		t.Errorf("want the one statement rewritten as %q:\n%s", want, applied)
	}
}
