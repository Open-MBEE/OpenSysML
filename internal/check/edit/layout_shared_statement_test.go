package edit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

const tankLayouts = "\tmetadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n"

// An inline drag of the one node a view draws leaves the statement another view places a usage's
// own node by: that view's other valve stays where it was.
func TestAnInlineDragOfAMergedNodeLeavesAStatementAnotherViewDrawsAUsageBy(t *testing.T) {
	body := undrawnTanks + tankLayouts + "\tview v : GeneralView { expose Plant::tank2::valve; }\n\tview u : GeneralView { expose Plant::**; }\n"
	_, got, err := drawioDrag(t, body, "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if v, u := valvesDrawn(t, got, "P::v"), valvesDrawn(t, got, "P::u"); fmt.Sprint(v, u) != "[140] [140 300]" {
		t.Errorf("v draws the valve at %v and u at %v, want 140 and 140, 300:\n%s", v, u, got)
	}
}

// A second statement naming the one node by two of its paths is rewritten once, in a view and inline.
func TestAMergedNodeIsSetBesideAStatementNamingItTwice(t *testing.T) {
	stated := "metadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n\tmetadata Layout about Plant::tank1::valve, Plant::tank2::valve { x = 300; y = 200; }\n"
	src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank2::valve;\n\t" + stated + "\t}\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "P::v", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); fmt.Sprint(valvesDrawn(t, got, "P::v")) != "[340]" || strings.Count(got, "x = 340") != 2 {
		t.Errorf("set in the view wrote:\n%s", got)
	}
	_, got, err := drawioDrag(t, undrawnTanks+"\t"+stated+"\tview v : GeneralView { expose Plant::tank2::valve; }\n", "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(valvesDrawn(t, got, "P::v")) != "[140]" || strings.Count(got, "x = 140") != 2 {
		t.Errorf("the inline drag wrote:\n%s", got)
	}
}

// A statement a view reads for the motor alone is not read for the valve it names too: the edit
// by a usage's path follows the views drawing the valve by it, and is refused where none does.
func TestAStatementReadForAnotherElementIsNotReadForTheUsage(t *testing.T) {
	head := usageChainHead + undrawnTanks + "\tpart motor;\n\tmetadata Layout about Plant::tank1::valve, Plant::tank2::valve, motor { x = 300; y = 200; }\n" +
		"\tview a : GeneralView { expose Plant::tank2::valve; expose motor;\n\t\tmetadata Layout about Plant::tank2::valve { x = 50; y = 50; }\n\t}\n"
	op := []Operation{SetLayout("P::Plant::tank2::valve", "", &semantics.Layout{X: 340, Y: 200})}
	src := head + "\tview u : GeneralView { expose Plant::**; }\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), op)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); fmt.Sprint(valvesDrawn(t, got, "P::a"), valvesDrawn(t, got, "P::u")) != "[50] [300 340]" {
		t.Errorf("a and u draw the valves at %v and %v, want 50 and 300, 340:\n%s", valvesDrawn(t, got, "P::a"), valvesDrawn(t, got, "P::u"), got)
	}
	if _, err := Apply(loadContent(t, "model.sysml", head+"}\n"), op); err == nil || !strings.Contains(err.Error(), "the one about Plant::tank2::valve draws it") {
		t.Errorf("with the motor's view alone the edit gives %v, want it refused naming the view's own Layout", err)
	}
}

// A declared-name clear naming no view removes what other documents state of the usages by path
// too, and is refused where one of them cannot be rewritten.
func TestClearingADeclaredLayoutRemovesTheUsagesStatementsInOtherDocuments(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tmetadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n}\n"
	others := map[string]string{"other.sysml": "package Q {\n\tprivate import P::*;\n\tprivate import DiagramLayout::*;\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n}\n"}
	op := []Operation{SetLayout("P::Tank::valve", "", nil)}
	res, err := Apply(loadEditableWorkspace(t, "model.sysml", src, others), op)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Others) != 1 || strings.Contains(string(res.Content)+string(res.Others[0].Content), "metadata Layout") {
		t.Errorf("the clear left a Layout:\n%s\n%+v", res.Content, res.Others)
	}
	if _, err := Apply(loadWorkspace(t, "model.sysml", src, others), op); err == nil || !strings.Contains(err.Error(), "cannot rewrite that document") {
		t.Errorf("with other.sysml not writable the clear gives %v, want it refused", err)
	}
}

// A usage is cleared by its path from a statement naming the member through another definition
// inheriting it too, which does not place the usage's node; one through its own type refuses.
func TestClearingAUsageBesideAnotherDefinitionsMemberIsTaken(t *testing.T) {
	for about, refused := range map[string]bool{"Plant::tank2::valve, BigTank::valve": false, "Plant::tank2::valve, Tank::valve": true} {
		src := usageChainHead + undrawnTanks + "\tpart def BigTank :> Tank;\n\tmetadata Layout about " + about + " { x = 300; y = 200; }\n" +
			"\tview u : GeneralView { expose Plant::**; }\n}\n"
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", nil)})
		if refused {
			if err == nil || !strings.Contains(err.Error(), "as declared too") {
				t.Errorf("about %s: the clear gives %v, want it refused", about, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("about %s: %v", about, err)
		}
		if got := string(res.Content); !strings.Contains(got, "metadata Layout about BigTank::valve { x = 300; y = 200; }") || strings.Contains(fmt.Sprint(valvesDrawn(t, got, "P::u")), "300") {
			t.Errorf("about %s: the clear wrote, u drawing the valves at %v:\n%s", about, valvesDrawn(t, got, "P::u"), got)
		}
	}
}

// A second Style of the one node that is about a motor too keeps the motor's, and what it alone
// states of the node goes with the node's names into a statement of their own.
func TestAMergedNodesStyleBesideAMotorKeepsWhatItAloneStates(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tpart motor;\n\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve; expose motor;\n" +
		"\t\tmetadata Style about Plant::tank1::valve { fill = \"#ff0000\"; }\n\t\tmetadata Style about Plant::tank2::valve, motor { fill = \"#00ff00\"; bold = true; }\n\t}\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetStyle("P::Plant::tank2::valve", "P::v", &semantics.Style{Fill: "#123456"})})
	if err != nil {
		t.Fatal(err)
	}
	got := string(res.Content)
	for _, want := range []string{"about Plant::tank1::valve { fill = \"#123456\"; }", "about motor { fill = \"#00ff00\"; bold = true; }", "about Plant::tank2::valve { fill = \"#123456\"; bold = true; }"} {
		if !strings.Contains(got, want) {
			t.Errorf("the edit wrote no %q:\n%s", want, got)
		}
	}
}

// A clear is refused where it would remove an annotation declared with a name another document
// refers to, in the edited document or, for a declared-name clear, in another.
func TestClearingANamedLayoutAnotherDocumentRefersToIsRefused(t *testing.T) {
	user := "package R {\n\tprivate import P::spot;\n\tprivate import Q::placed;\n}\n"
	q := "package Q {\n\tprivate import P::*;\n\tprivate import DiagramLayout::*;\n\tmetadata placed : Layout about %s { x = 300; y = 200; }\n}\n"
	for target, c := range map[string]struct{ src, q, named string }{
		"P::motor":       {usageChainHead + "\tpart motor;\n\tmetadata spot : Layout about motor { x = 100; y = 200; }\n}\n", fmt.Sprintf(q, "Plant"), "P::spot"},
		"P::Tank::valve": {usageChainHead + undrawnTanks + "\tmetadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n}\n", fmt.Sprintf(q, "Plant::tank2::valve"), "Q::placed"},
	} {
		src := strings.Replace(c.src, "\tpart motor;", "\tpart motor;\n\tpart def Plant;", 1)
		_, err := Apply(loadEditableWorkspace(t, "model.sysml", src, map[string]string{"q.sysml": c.q, "user.sysml": user}), []Operation{SetLayout(target, "", nil)})
		if err == nil || !strings.Contains(err.Error(), "is declared as "+c.named+", which") || !strings.Contains(err.Error(), "user.sysml") {
			t.Errorf("clearing %s gives %v, want it refused for %s, referred to in user.sysml", target, err, c.named)
		}
	}
}

// Moving the one node two Layouts place keeps the compartment switches both state: a move
// writes the place, and what it never writes is not its to remove.
func TestMovingAMergedNodeKeepsTheCompartmentSwitchesItsLayoutsState(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve;\n" +
		"\t\tmetadata Layout about Plant::tank1::valve { x = 300; y = 200; showParts = false; }\n" +
		"\t\tmetadata Layout about Plant::tank2::valve { x = 500; y = 200; showParts = false; }\n\t}\n}\n"
	for _, drawn := range []bool{false, true} {
		op := SetLayout("P::Plant::tank2::valve", "P::v", &semantics.Layout{X: 340, Y: 200})
		op.Drawn = drawn
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{op})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(res.Content); strings.Count(got, "x = 340; y = 200; showParts = false;") != 2 {
			t.Errorf("drawn %v: the move wrote:\n%s", drawn, got)
		}
	}
}

// A drag keeps the `collapsed = false` both Layouts of the one node state, as it keeps a switch.
func TestDraggingAMergedNodeKeepsTheCollapsedFalseItsLayoutsState(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve;\n" +
		"\t\tmetadata Layout about Plant::tank1::valve { x = 300; y = 200; collapsed = false; }\n" +
		"\t\tmetadata Layout about Plant::tank2::valve { x = 500; y = 200; collapsed = false; }\n\t}\n}\n"
	for _, drawn := range []bool{false, true} {
		op := SetLayout("P::Plant::tank2::valve", "P::v", &semantics.Layout{X: 340, Y: 200})
		op.Drawn = drawn
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{op})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(res.Content); strings.Count(got, "x = 340; y = 200; collapsed = false;") != 2 {
			t.Errorf("drawn %v: the drag wrote:\n%s", drawn, got)
		}
	}
}

// A drawing states the whole Style of the node it draws: an outline it no longer has is removed
// from the Style drawing the node, where a set naming one property keeps what only it states.
func TestADrawingRemovingAnOutlineOfAMergedNodeRemovesIt(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve;\n" +
		"\t\tmetadata Style about Plant::tank1::valve { fill = \"#00FF00\"; line = \"#0000FF\"; }\n" +
		"\t\tmetadata Style about Plant::tank2::valve { fill = \"#00FF00\"; }\n\t}\n}\n"
	for drawn, lines := range map[bool]int{true: 0, false: 1} {
		op := SetStyle("P::Plant::tank2::valve", "P::v", &semantics.Style{Fill: "#FFCC00"})
		op.Drawn = drawn
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{op})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(res.Content); strings.Count(got, "line = ") != lines || strings.Count(got, "fill = \"#FFCC00\";") != 2 {
			t.Errorf("drawn %v: the edit wrote, want %d outline(s):\n%s", drawn, lines, got)
		}
	}
}

// A `bold = false` or `collapsed = false` only one of a merged node's statements states is kept
// where it is written, whichever states it, by a set and by a drawing recoloured and dragged.
func TestAMergedNodesWrittenFalseIsKeptWhereOnlyOneStatementStatesIt(t *testing.T) {
	for _, first := range []bool{true, false} {
		in := [2]string{"bold = false; ", "collapsed = false; "}
		var out [2]string
		if !first {
			in, out = out, in
		}
		src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve;\n" +
			"\t\tmetadata Style about Plant::tank1::valve { fill = \"#00FF00\"; " + in[0] + "}\n" +
			"\t\tmetadata Style about Plant::tank2::valve { fill = \"#00FF00\"; " + out[0] + "}\n" +
			"\t\tmetadata Layout about Plant::tank1::valve { x = 300; y = 200; " + in[1] + "}\n" +
			"\t\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; " + out[1] + "}\n\t}\n}\n"
		for _, drawn := range []bool{false, true} {
			style := SetStyle("P::Plant::tank2::valve", "P::v", &semantics.Style{Fill: "#FFCC00"})
			layout := SetLayout("P::Plant::tank2::valve", "P::v", &semantics.Layout{X: 340, Y: 200})
			style.Drawn, layout.Drawn = drawn, drawn
			res, err := Apply(loadContent(t, "model.sysml", src), []Operation{style, layout})
			if err != nil {
				t.Fatal(err)
			}
			if got := string(res.Content); strings.Count(got, "bold = false;") != 1 || strings.Count(got, "collapsed = false;") != 1 ||
				strings.Count(got, "fill = \"#FFCC00\";") != 2 || strings.Count(got, "x = 340; y = 200;") != 2 {
				t.Errorf("stated first %v, drawn %v: the edits wrote:\n%s", first, drawn, got)
			}
		}
	}
}

// A drawing recoloured leaves the `bold = false` of the statement drawing its node, and removes
// the `bold = true` another states, which the drawing does not show, in either order of the two.
func TestADrawingOfAMergedNodeRemovesTheBoldItDoesNotShow(t *testing.T) {
	for _, stated := range [][3]string{{"bold = false; ", "bold = true; ", ""}, {"bold = false; ", "", "bold = true; "}} {
		src := usageChainHead + undrawnTanks + "\tpart def Yard { part tank3 : Tank; }\n" +
			"\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve; expose Yard::tank3::valve;\n" +
			"\t\tmetadata Style about Plant::tank1::valve { fill = \"#00FF00\"; " + stated[0] + "}\n" +
			"\t\tmetadata Style about Plant::tank2::valve { fill = \"#00FF00\"; " + stated[1] + "}\n" +
			"\t\tmetadata Style about Yard::tank3::valve { fill = \"#00FF00\"; " + stated[2] + "}\n\t}\n}\n"
		op := SetStyle("P::Plant::tank2::valve", "P::v", &semantics.Style{Fill: "#FFCC00"})
		op.Drawn = true
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{op})
		if err != nil {
			t.Fatal(err)
		}
		if got := string(res.Content); strings.Count(got, "bold = false;") != 1 || strings.Contains(got, "bold = true;") || strings.Count(got, "fill = \"#FFCC00\";") != 3 {
			t.Errorf("stated %q: the drawing wrote:\n%s", stated, got)
		}
	}
}
