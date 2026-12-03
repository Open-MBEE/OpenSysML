//go:build !sysml_lsp_core

package lsp

import (
	"regexp"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

const nestedUsages = `package NestedQA {
 private import StandardViewDefinitions::*;
 private import DiagramLayout::*;
 part def Pump { part rotor; part seal; }
 part def Station { part intake : Pump; part outlet : Pump; }
 view pumps : InterconnectionView {
  expose Station::**;
  metadata Layout about Station::intake::rotor, Station::outlet::rotor { x = 40; y = 90; }
  metadata Layout about Station::intake::seal, Station::outlet::seal { x = 40; y = 160; }
  metadata Style about Station::intake::seal, Station::outlet::seal { fill = "#B3D9FF"; line = "#236FA1"; }
 }
}
`

// membersDrawn are the nodes of the named member, by the name of the node each is drawn in.
func membersDrawn(r *RenderResult, member string) map[string]RenderNode {
	holders, out := map[string]string{}, map[string]RenderNode{}
	for _, n := range r.Nodes {
		holders[n.ID] = n.Name
	}
	for _, n := range r.Nodes {
		if n.Name == member {
			out[holders[n.Parent]] = n
		}
	}
	return out
}

// Every member drawn in a usage inheriting it is placed as that usage's: dragging one of two a
// Layout is about splits its name out, and dragging the other then rewrites what is left in place.
func TestApplyModelEditDragsEachUsagesMemberOfAStatementAboutTwo(t *testing.T) {
	s, docURI := renderServer(t, "nested.sysml", nestedUsages)
	drawn := render(t, s, docURI, "NestedQA::pumps")
	for _, member := range []string{"rotor", "seal"} {
		for _, usage := range []string{"intake", "outlet"} {
			n := membersDrawn(drawn, member)[usage]
			if want := "NestedQA::Station::" + usage + "::" + member; n.PlacedAs == nil || n.PlacedAs.Target != want {
				t.Errorf("%s's %s is placed as %+v, want %s", usage, member, n.PlacedAs, want)
			}
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(membersDrawn(drawn, "rotor")["intake"], "NestedQA::pumps", 120))
	applied, again := redraw(t, s, docURI, nestedUsages, out, 2, "NestedQA::pumps")
	split := regexp.MustCompile(`metadata Layout about Station::outlet::rotor \{ x = 40; y = 90; \}\n\s*metadata (DiagramLayout::)?Layout about Station::intake::rotor \{ x = 120; y = \d+; \}\n`)
	if !split.MatchString(applied) {
		t.Fatalf("want outlet's Layout kept and intake's stated on the next line:\n%s", applied)
	}
	rotors := membersDrawn(again, "rotor")
	if placedX(rotors["intake"]) != 120 || placedX(rotors["outlet"]) != 40 {
		t.Errorf("the rotors are at x = %v and %v, want intake's at 120 and outlet's kept at 40", placedX(rotors["intake"]), placedX(rotors["outlet"]))
	}
	for _, d := range publishedDiagnostics(t, "nested.sysml", applied) {
		t.Errorf("after the drag: %s", d)
	}
	out = applyModelEdit(t, s, docURI, again.Version, dragTo(rotors["outlet"], "NestedQA::pumps", 300))
	applied, again = redraw(t, s, docURI, applied, out, 3, "NestedQA::pumps")
	if strings.Count(applied, "Layout about") != 3 || !regexp.MustCompile(`metadata Layout about Station::outlet::rotor \{ x = 300; y = \d+; \}`).MatchString(applied) {
		t.Errorf("want outlet's own Layout rewritten in place:\n%s", applied)
	}
	if rotors = membersDrawn(again, "rotor"); placedX(rotors["intake"]) != 120 || placedX(rotors["outlet"]) != 300 {
		t.Errorf("the rotors are at x = %v and %v, want intake's kept at 120 and outlet's at 300", placedX(rotors["intake"]), placedX(rotors["outlet"]))
	}
}

// A draw.io import recoloring one usage's member of a Style about two splits its name out of the
// view's statement, beside the elements as in the view: the view states it, so its statement is what is drawn.
func TestImportDiagramRecolorsOneUsagesMemberOfAStatementAboutTwo(t *testing.T) {
	for _, inline := range []bool{false, true} {
		name := "in the view"
		if inline {
			name = "beside the elements"
		}
		t.Run(name, func(t *testing.T) {
			s, docURI := renderServer(t, "nested.sysml", nestedUsages)
			doc := protocol.TextDocumentIdentifier{URI: docURI}
			drawn := render(t, s, docURI, "NestedQA::pumps")
			exported, err := s.Render(&RenderParams{TextDocument: doc, View: "NestedQA::pumps", Form: "drawio"})
			if err != nil {
				t.Fatal(err)
			}
			seals := membersDrawn(drawn, "seal")
			cell := regexp.MustCompile(`(<object id="` + regexp.QuoteMeta(seals["intake"].ID) + `"[^>]*>\s*<mxCell style="[^"]*)fillColor=#B3D9FF;`)
			if !cell.MatchString(exported.Artifact) {
				t.Fatalf("no colored seal of intake in the export:\n%s", exported.Artifact)
			}
			out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Inline: inline,
				Content: cell.ReplaceAllString(exported.Artifact, "${1}fillColor=#00FF00;")})
			if err != nil {
				t.Fatal(err)
			}
			if out.Edit == nil || len(out.Refused) != 0 {
				t.Fatalf("import = %+v, want it written", out)
			}
			applied := applyWorkspaceEdit(t, nestedUsages, out.Edit, docURI)
			for _, want := range []string{
				`metadata Style about Station::outlet::seal { fill = "#B3D9FF"; line = "#236FA1"; }`,
				`Style about Station::intake::seal { fill = "#00FF00"; line = "#236FA1"; }`,
				"part def Pump { part rotor; part seal; }",
			} {
				if !strings.Contains(applied, want) {
					t.Errorf("want %q in:\n%s", want, applied)
				}
			}
			tellChanged(t, s, docURI, applied, 2)
			again := membersDrawn(render(t, s, docURI, "NestedQA::pumps"), "seal")
			if again["intake"].Fill != "#00FF00" || again["outlet"].Fill != "#B3D9FF" {
				t.Errorf("the seals are filled %q and %q, want only intake's green", again["intake"].Fill, again["outlet"].Fill)
			}
		})
	}
}

// A part declared in a part a usage inherits is drawn once under each such usage, and so is what
// it inherits in turn: each is placed through the usage it is drawn under, and a drag of one
// splits its name out of the Layout about both.
func TestApplyModelEditDragsAMemberDeclaredInAnInheritedPart(t *testing.T) {
	const src = `package ChainQA {
 private import StandardViewDefinitions::*;
 private import DiagramLayout::*;
 part def Pump { part rotor; }
 part def Station { part intake { part drive : Pump; } }
 part def Plant { part s1 : Station; part s2 : Station; }
 view plant : InterconnectionView {
  expose Plant::**;
  metadata Layout about Plant::s1::intake::drive, Plant::s2::intake::drive { x = 40; y = 90; }
  metadata Layout about Plant::s1::intake::drive::rotor, Plant::s2::intake::drive::rotor { x = 30; y = 60; }
 }
}
`
	under := func(r *RenderResult, member string) map[string]RenderNode {
		byID, out := map[string]RenderNode{}, map[string]RenderNode{}
		for _, n := range r.Nodes {
			byID[n.ID] = n
		}
		for _, n := range r.Nodes {
			if n.Name != member {
				continue
			}
			top := n
			for byID[top.Parent].Name != "" && top.Name != "s1" && top.Name != "s2" {
				top = byID[top.Parent]
			}
			out[top.Name] = n
		}
		return out
	}
	s, docURI := renderServer(t, "chain.sysml", src)
	drawn := render(t, s, docURI, "ChainQA::plant")
	for member, path := range map[string]string{"drive": "::intake::drive", "rotor": "::intake::drive::rotor"} {
		for station, n := range under(drawn, member) {
			if want := "ChainQA::Plant::" + station + path; n.PlacedAs == nil || n.PlacedAs.Target != want {
				t.Fatalf("%s's %s is placed as %+v, want as %s", station, member, n.PlacedAs, want)
			}
		}
	}
	version, content := 2, src
	for _, moved := range [][2]string{
		{"drive", "metadata Layout about Plant::s2::intake::drive { x = 40; y = 90; }"},
		{"rotor", "metadata Layout about Plant::s2::intake::drive::rotor { x = 30; y = 60; }"},
	} {
		member, kept := moved[0], moved[1]
		before := placedX(under(drawn, member)["s2"])
		out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(under(drawn, member)["s1"], "ChainQA::plant", 120))
		content, drawn = redraw(t, s, docURI, content, out, version, "ChainQA::plant")
		version++
		if !strings.Contains(content, kept) {
			t.Errorf("want %q kept in:\n%s", kept, content)
		}
		if got := under(drawn, member); placedX(got["s1"]) != 120 || placedX(got["s2"]) != before {
			t.Errorf("the %ss are at x = %v and %v, want s1's at 120 and s2's kept at %v", member, placedX(got["s1"]), placedX(got["s2"]), before)
		}
	}
}
