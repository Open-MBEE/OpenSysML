package edit

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

const usageChainHead = "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n"

// drawioDrag exports P::v of the model, moves the nth cell drawn of leaf 40 right, and imports it.
// It returns where the cells of leaf were drawn, the edited source, and the import's refusal.
func drawioDrag(t *testing.T, body, leaf string, nth int, inline bool) ([]float64, string, error) {
	t.Helper()
	m, rendering, options := drawioModel(t, usageChainHead+body+"}\n", "P::v")
	document, exported := drawioExport(t, rendering, options)
	var cells []*view.DrawioCell
	var at []float64
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == leaf {
			cells, at = append(cells, cell), append(at, cell.Geometry.X)
		}
	}
	if nth >= len(cells) {
		t.Fatalf("the export draws %d cells of %s at x=%v", len(cells), leaf, at)
	}
	edited := drawioMutate(t, document, cells[nth].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, inline))
	if err != nil {
		return at, "", err
	}
	return at, string(res.Content), nil
}

const twoTanks = "\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n"

func perUsage(through string) string {
	return "\tmetadata Layout about Plant::tank1::" + through + " { x = 100; y = 100; }\n\tmetadata Layout about Plant::tank2::" + through + " { x = 300; y = 200; }\n"
}

// TestDrawioImportMovesAMemberUnderAnInheritedContainersOwnPart names by its whole chain a node drawn
// in a part an inherited container declares itself, so the usage dragged is the one rewritten.
func TestDrawioImportMovesAMemberUnderAnInheritedContainersOwnPart(t *testing.T) {
	for _, c := range []struct{ name, defs, through, leaf string }{
		{"inherited by the part", "\tpart def Seat { part ring; }\n\tpart def Tank { part valve { part seat : Seat; } }\n", "valve::seat::ring", "P::Seat::ring"},
		{"the part itself", "\tpart def Tank { part valve { part seat; } }\n", "valve::seat", "P::Tank::valve::seat"},
	} {
		for _, inline := range []bool{true, false} {
			t.Run(c.name, func(t *testing.T) {
				at, got, err := drawioDrag(t, c.defs+twoTanks+perUsage(c.through)+"\tview v : GeneralView { expose Plant::**; }\n", c.leaf, 1, inline)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(at, []float64{100, 300}) {
					t.Fatalf("the nodes are drawn at x=%v, want each where its usage's Layout places it", at)
				}
				moved := "about Plant::tank2::" + c.through + " { x = 340; y = 200; }"
				if !inline {
					moved = "about P::Plant::tank2::" + c.through + " { x = 340; y = 200; }"
				}
				if !strings.Contains(got, "about Plant::tank1::"+c.through+" { x = 100; y = 100; }") || !strings.Contains(got, moved) {
					t.Errorf("the Layout about tank2's was not the one written:\n%s", got)
				}
			})
		}
	}
}

// TestSetLayoutLeavesTheLayoutSeveralUsagesShare sets and clears the Layout of one usage's nested member
// that only a Layout about every usage's places: inline it is refused, and a view is given the usage's own.
func TestSetLayoutLeavesTheLayoutSeveralUsagesShare(t *testing.T) {
	shared := "\tmetadata Layout about Tank::valve::seat { x = 300; y = 200; }\n"
	src := usageChainHead + "\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n" + twoTanks + shared +
		"\tview v : GeneralView { expose Plant::**; }\n}\n"
	target := "P::Plant::tank2::valve::seat"
	for _, layout := range []*semantics.Layout{nil, {X: 340, Y: 200}} {
		var refusal *Error
		if _, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(target, "", layout)}); !errors.As(err, &refusal) || refusal.Failure != FailureReferencedElsewhere {
			t.Errorf("an inline operation with %v got %v, want it refused: the Layout is about tank1's seat too", layout, err)
		}
	}
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(target, "P::v", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatalf("set in the view: %v", err)
	}
	if got := string(res.Content); !strings.Contains(got, shared) || !strings.Contains(got, "about "+target+" { x = 340; y = 200; }") {
		t.Errorf("the shared Layout was not left beside one about tank2's seat in the view:\n%s", got)
	}
}

// TestDrawioImportMovesAMemberOfTheUsageNotCollapsed collapses one usage's seat by a Layout about it:
// the ring drawn in the other usage's seat is still one a view-body import places.
func TestDrawioImportMovesAMemberOfTheUsageNotCollapsed(t *testing.T) {
	at, got, err := drawioDrag(t, "\tpart def Seat { part ring; }\n\tpart def Valve { part seat : Seat; }\n\tpart def Tank { part valve : Valve; }\n"+twoTanks+
		"\tmetadata Layout about Plant { x = 0; y = 0; }\n\tmetadata Layout about Plant::tank1 { x = 20; y = 100; }\n\tmetadata Layout about Plant::tank2 { x = 300; y = 100; }\n"+
		"\tmetadata Layout about Plant::tank1::valve { x = 20; y = 200; }\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n"+
		"\tmetadata Layout about Plant::tank1::valve::seat { x = 20; y = 300; collapsed = true; }\n\tmetadata Layout about Plant::tank2::valve::seat { x = 300; y = 300; }\n"+
		"\tmetadata Layout about Plant::tank2::valve::seat::ring { x = 300; y = 400; }\n\tview v : GeneralView { expose Plant::**; }\n", "P::Seat::ring", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(at) != 1 || !strings.Contains(got, "about P::Plant::tank2::valve::seat::ring { x = 340; y = 400; }") {
		t.Errorf("drawn at x=%v, the view was not given a Layout about tank2's ring:\n%s", at, got)
	}
}

// TestLayoutNamingANestedMemberThroughAReExport places the seat of every usage's valve by a Layout
// naming the valve through a package re-exporting it, which is no usage the seat is drawn under.
func TestLayoutNamingANestedMemberThroughAReExport(t *testing.T) {
	at, _, err := drawioDrag(t, "\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n"+twoTanks+
		"\tpackage B { public import Tank::valve; }\n\tmetadata Layout about B::valve::seat { x = 300; y = 200; }\n"+
		"\tview v : GeneralView { expose Plant::**; }\n", "P::Valve::seat", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(at, []float64{300, 300}) {
		t.Errorf("the seats are drawn at x=%v, want both where the Layout places them", at)
	}
}

// TestDrawioInlineImportOfABodyLayoutInEachView moves, inline, the two nodes the Layout in a nested member's
// body places: alike rewrites it; one alone, or the two apart, is refused naming both usages.
func TestDrawioInlineImportOfABodyLayoutInEachView(t *testing.T) {
	const at = " { metadata Layout { x = 300; y = 200; } }"
	for _, kind := range []struct{ name, word, viewDef string }{{"state", "state", "StateTransitionView"}, {"interconnection", "part", "InterconnectionView"}} {
		for _, deep := range []struct{ name, defs, placed, through, leaf string }{
			{"two", kind.word + " def Inner { " + kind.word + " y" + at + " }", "", "x::y", "P::Inner::y"},
			{"three", kind.word + " def Leaf { " + kind.word + " z" + at + " }\n\t" + kind.word + " def Inner { " + kind.word + " y : Leaf; }",
				"\tmetadata Layout about M::a::x::y { x = 20; y = 40; }\n\tmetadata Layout about M::b::x::y { x = 20; y = 40; }\n", "x::y::z", "P::Leaf::z"},
		} {
			for _, moved := range []struct {
				name          string
				first, second float64
			}{{"together", 40, 40}, {"single", 0, 40}, {"apart", 40, 80}} {
				t.Run(kind.name+"/"+deep.name+"/"+moved.name, func(t *testing.T) {
					w := kind.word
					m, rendering, options := drawioModel(t, usageChainHead+"\t"+deep.defs+"\n\t"+w+" def S { "+w+" x : Inner; }\n\t"+w+" def M { "+w+" a : S; "+w+" b : S; }\n"+
						"\tmetadata Layout about M { x = 0; y = 0; }\n\tmetadata Layout about M::a { x = 20; y = 40; }\n\tmetadata Layout about M::b { x = 20; y = 400; }\n"+
						"\tmetadata Layout about M::a::x { x = 20; y = 40; }\n\tmetadata Layout about M::b::x { x = 20; y = 40; }\n"+deep.placed+
						"\tview v : "+kind.viewDef+" { expose M; }\n}\n", "P::v")
					document, exported := drawioExport(t, rendering, options)
					var cells []*view.DrawioCell
					for i := range exported.Cells {
						if cell := &exported.Cells[i]; cell.FQN == deep.leaf {
							cells = append(cells, cell)
						}
					}
					if len(cells) != 2 {
						t.Fatalf("the export draws %d cells of %s, want one per usage", len(cells), deep.leaf)
					}
					edited := document
					for i, by := range []float64{moved.first, moved.second} {
						if by != 0 {
							edited = drawioMutate(t, edited, cells[i].ID, func(cell string) string { return drawioShift(cell, "x", by) })
						}
					}
					_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
					res, err := Apply(m, DrawioOperations(imp, true))
					if moved.name == "together" {
						if err != nil {
							t.Fatal(err)
						}
						if !strings.Contains(string(res.Content), "metadata Layout { x = 340; y = 200; }") {
							t.Errorf("the Layout in the member's body was not the one rewritten:\n%s", res.Content)
						}
						return
					}
					var refusal *Error
					if both := "P::M::a::" + deep.through + " and P::M::b::" + deep.through; !errors.As(err, &refusal) || refusal.Failure != FailureOverlappingEdits || !strings.Contains(refusal.Message, both) {
						t.Fatalf("got %v, want a refusal naming %s", err, both)
					}
				})
			}
		}
	}
}

// TestDrawioInlineImportOfAFramedInheritedMemberNoLayoutPlaces moves, inline, a member drawn in the
// frame of a usage inheriting it, which no Layout places: one usage's is stated in that usage's body,
// its own, and of two usages both are named, the body of each being the other node's too.
func TestDrawioInlineImportOfAFramedInheritedMemberNoLayoutPlaces(t *testing.T) {
	for _, c := range [][2]string{{"state", "StateTransitionView"}, {"part", "InterconnectionView"}} {
		w := c[0]
		model := func(usages string) string {
			return "\t" + w + " def S { " + w + " x; }\n\t" + w + " def M { " + w + " " + usages + " }\n\tview v : " + c[1] + " { expose M; }\n"
		}
		t.Run(c[1]+"/one usage", func(t *testing.T) {
			at, got, err := drawioDrag(t, model("a : S;"), "P::S::x", 0, true)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(got, "Layout about x {") != 1 || !regexp.MustCompile(`(?s)`+w+` a : S \{.*Layout about x \{[^}]*\}\s*\}`).MatchString(got) {
				t.Fatalf("want one Layout about x in the body of a:\n%s", got)
			}
			_, rendering, options := drawioModel(t, got, "P::v")
			_, exported := drawioExport(t, rendering, options)
			cell := drawioFirst(exported, func(c *view.DrawioCell) bool { return c.FQN == "P::S::x" })
			if cell == nil || cell.Geometry.X != at[0]+40 {
				t.Fatalf("the member is redrawn at %+v, want x = %v:\n%s", cell, at[0]+40, got)
			}
		})
		t.Run(c[1]+"/two usages", func(t *testing.T) {
			_, got, err := drawioDrag(t, model("a : S; "+w+" b : S;"), "P::S::x", 0, true)
			var refusal *Error
			if want := "P::M::a::x and P::M::b::x are a member"; !errors.As(err, &refusal) || refusal.Failure != FailureReferencedElsewhere || !strings.Contains(refusal.Message, want) {
				t.Fatalf("got %v, want a refusal saying %q:\n%s", err, want, got)
			}
		})
	}
}

// TestDrawioInlineImportMovesOneActionUsage moves, inline, one of two usages of an action definition, each
// placed by its own Layout: only that one moves, also where the unplaced action drawing them is pinned.
func TestDrawioInlineImportMovesOneActionUsage(t *testing.T) {
	defs := "\taction def A { action b; }\n\taction def Top { action p1 : A; action p2 : A; }\n"
	layouts := "\tmetadata Layout about Top::p1 { x = 100; y = 100; }\n\tmetadata Layout about Top::p2 { x = 300; y = 200; }\n"
	flow := "\tview v : ActionFlowView { expose Top; }\n"
	at, got, err := drawioDrag(t, defs+"\tmetadata Layout about Top { x = 0; y = 0; }\n"+layouts+flow, "P::Top::p2", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "about Top::p1 { x = 100; y = 100; }") || !strings.Contains(got, "about Top::p2 { x = 340; y = 200; }") {
		t.Errorf("p2 drawn at x=%v: its Layout was not the only one rewritten:\n%s", at, got)
	}
	drawn := func(body string) map[string]float64 {
		_, rendering, options := drawioModel(t, body, "P::v")
		_, exported := drawioExport(t, rendering, options)
		out := map[string]float64{}
		for _, cell := range exported.Cells {
			out[cell.FQN] = cell.Geometry.X
		}
		return out
	}
	before := drawn(usageChainHead + defs + layouts + flow + "}\n")
	if _, got, err = drawioDrag(t, defs+layouts+flow, "P::Top::p2", 0, true); err != nil {
		t.Fatal(err)
	}
	after := drawn(got)
	if after["P::Top"] != before["P::Top"] || after["P::Top::p1"] != before["P::Top::p1"] || after["P::Top::p2"] != before["P::Top::p2"]+40 {
		t.Errorf("drawn at %v before and %v after, want only p2 moved:\n%s", before, after, got)
	}
}

// TestLayoutAboutOneUsagesMemberLeavesTheOthersUnplaced states one Layout about the seat of one
// tank's valve: the other tank's seat has no position, which a positioned drawing leaves undrawn.
func TestLayoutAboutOneUsagesMemberLeavesTheOthersUnplaced(t *testing.T) {
	_, rendering, _ := drawioModel(t, usageChainHead+"\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n"+twoTanks+
		"\tmetadata Layout about Plant::tank2::valve::seat { x = 300; y = 200; }\n\tview v : GeneralView { expose Plant::**; }\n}\n", "P::v")
	var placed []bool
	var walk func(nodes []*view.Node)
	walk = func(nodes []*view.Node) {
		for _, node := range nodes {
			if node.Name == "seat" {
				placed = append(placed, node.Geometry != nil)
			}
			walk(node.Children)
		}
	}
	walk(rendering.Roots)
	if !slices.Equal(placed, []bool{false, true}) {
		t.Errorf("the seats are placed as %v, want tank2's alone", placed)
	}
}

// TestDrawioInlineImportRefusalNamesTheNodesDragged moves, inline, one of two nodes of a nested member
// no Layout places: the refusal names the two dragged member's usages, not the nodes pinned with them.
func TestDrawioInlineImportRefusalNamesTheNodesDragged(t *testing.T) {
	for _, c := range []struct{ name, defs, leaf, through string }{
		{"one", "\tpart def Tank { part valve; }\n", "P::Tank::valve", "valve"},
		{"two", "\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n", "P::Valve::seat", "valve::seat"},
		{"three", "\tpart def Seat { part ring; }\n\tpart def Valve { part seat : Seat; }\n\tpart def Tank { part valve : Valve; }\n", "P::Seat::ring", "valve::seat::ring"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, got, err := drawioDrag(t, c.defs+twoTanks+"\tview v : GeneralView { expose Plant::**; }\n", c.leaf, 1, true)
			var refusal *Error
			want := "P::Plant::tank1::" + c.through + " and P::Plant::tank2::" + c.through + " are a member"
			if !errors.As(err, &refusal) || refusal.Failure != FailureReferencedElsewhere || !strings.Contains(refusal.Message, want) || strings.Contains(refusal.Message, "in its body") {
				t.Fatalf("got %v, want a refusal saying %q:\n%s", err, want, got)
			}
		})
	}
}

// TestDrawioInlineImportRewritesTheLayoutAboutTheDeclaration moves, inline, the one node drawn of an
// inherited valve that a Layout outside every view places through its declaring owner.
func TestDrawioInlineImportRewritesTheLayoutAboutTheDeclaration(t *testing.T) {
	_, got, err := drawioDrag(t, "\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; }\n"+
		"\tmetadata Layout about Tank::valve { x = 300; y = 200; }\n\tview v : GeneralView { expose Plant::**; }\n", "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "about Tank::valve { x = 340; y = 200; }") {
		t.Errorf("the Layout about the valve as declared was not the one rewritten:\n%s", got)
	}
}

// TestDrawioImportRenamesAPartOfAnInheritedContainer renames, on both nodes drawn of it, a part declared
// by a valve two tanks inherit: the rename reaches its one declaration.
func TestDrawioImportRenamesAPartOfAnInheritedContainer(t *testing.T) {
	m, rendering, options := drawioModel(t, usageChainHead+"\tpart def Tank { part valve { part seat; } }\n"+twoTanks+
		"\tview v : GeneralView { expose Plant::**; }\n}\n", "P::v")
	document, exported := drawioExport(t, rendering, options)
	var seats []*view.DrawioCell
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == "P::Tank::valve::seat" {
			seats = append(seats, cell)
		}
	}
	if len(seats) != 2 {
		t.Fatalf("the export draws %d seats, want one per tank", len(seats))
	}
	edited := document
	for _, seat := range seats {
		edited = drawioRelabel(t, edited, seat.ID, func(label string) string { return strings.Replace(label, "seat", "gasket", 1) })
	}
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply %+v, notices %q: %v", imp.Edits, imp.Notices, err)
	}
	if !strings.Contains(string(res.Content), "part valve { part gasket; }") {
		t.Errorf("the seat was not renamed where it is declared:\n%s", res.Content)
	}
}

// TestDrawioImportMovesAMemberOfTheDefinitionNotCollapsed collapses, by a Layout naming it through one
// of two definitions, the seat of the valve both inherit: the ring in the other's seat is still placed.
func TestDrawioImportMovesAMemberOfTheDefinitionNotCollapsed(t *testing.T) {
	at, got, err := drawioDrag(t, "\tpart def Seat { part ring; }\n\tpart def Valve { part seat : Seat; }\n\tpart def Base { part valve : Valve; }\n"+
		"\tpart def A :> Base;\n\tpart def B :> Base;\n\tpart def Plant { part a : A; part b : B; }\n"+
		"\tmetadata Layout about Plant { x = 0; y = 0; }\n\tmetadata Layout about Plant::a { x = 20; y = 100; }\n\tmetadata Layout about Plant::b { x = 300; y = 100; }\n"+
		"\tmetadata Layout about Plant::a::valve { x = 20; y = 200; }\n\tmetadata Layout about Plant::b::valve { x = 300; y = 200; }\n"+
		"\tmetadata Layout about A::valve::seat { x = 20; y = 300; collapsed = true; }\n\tmetadata Layout about B::valve::seat { x = 300; y = 300; }\n"+
		"\tmetadata Layout about B::valve::seat::ring { x = 300; y = 400; }\n\tview v : GeneralView { expose Plant::**; }\n", "P::Seat::ring", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(at) != 1 || !strings.Contains(got, "about P::Plant::b::valve::seat::ring { x = 340; y = 400; }") {
		t.Errorf("drawn at x=%v, the view was not given a Layout about the ring under b:\n%s", at, got)
	}
}
