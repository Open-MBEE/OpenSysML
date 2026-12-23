package view

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// stated is a node pinned in a box of the given size, the geometry a Layout states.
func stated(node *Node, width, height float64) *Node {
	node.Geometry = &Geometry{X: 0, Y: 0, Width: width, Height: height, HasSize: true}
	return node
}

func TestModernDOTFittedTitleTakesPriorityOverAccent(t *testing.T) {
	const name = "Reconfiguration"
	node := stated(&Node{ID: "n", Kind: "action", Name: name}, 70, 21)
	node.Geometry.Hidden.Keyword = true
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			r := &Rendering{View: "V", Kind: KindAction, Roots: []*Node{node}}
			dot, err := r.DOTWith(Options{Style: style})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.ReplaceAll(dot, "<br/>", ""), "<b>"+name+"</b>") || strings.Contains(dot, `sides="L"`) {
				t.Errorf("full title should fit without the accent band:\n%s", dot)
			}
		})
	}
}

func TestModernDOTFittedContentTakesPriorityOverAccent(t *testing.T) {
	const expression = "count := count + 1"
	node := stated(&Node{ID: "n", Kind: "assign-action-node", Name: "increment", Detail: expression}, 150, 50)
	r := &Rendering{View: "V", Kind: KindAction, Roots: []*Node{node}}
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		dot, err := r.DOTWith(Options{Style: style, Palette: PaletteOkabeIto, Show: AllShown()})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(dot, expression) || strings.Contains(dot, `sides="L"`) {
			t.Errorf("%s: full assignment should fit without the accent band:\n%s", style, dot)
		}
	}
}

// A label composed for a stated box fits it: the head word-wraps at the box's
// width and, with its keyword line, keeps 14pt while the lines fit the height
// and shrinks a point at a time to 8pt when they do not; the keyword is dropped
// only when even 8pt holds no room for it, and the detail lines follow only
// while height remains; a head that overruns at 8pt is cut to the lines that
// fit and ellipsized. The box itself is never resized, and its margin is zeroed
// so the whole box is the label's, as the fit assumes.
func TestDOTFitsTheLabelToAStatedBox(t *testing.T) {
	cases := []struct {
		name string
		node *Node
		want string
	}{
		{"room for everything", stated(&Node{ID: "n", Kind: "action", Name: "call", Type: "doTracking"}, 200, 80),
			`label=<<font point-size="10"><i>«action»</i></font><br/><b>call : doTracking</b>>, margin=0, pos="100,-40!", pin=true, width=2.7777777777777777, height=1.1111111111111112, fixedsize=true];`},
		{"head wraps at the width", stated(&Node{ID: "n", Kind: "action", Name: "Execute Find and Identify Algorithm"}, 100, 100),
			`label=<<font point-size="10"><i>«action»</i></font><br/><b>Execute<br/>Find and<br/>Identify<br/>Algorithm</b>>`},
		{"keyword kept by shrinking the head with it", stated(&Node{ID: "n", Kind: "action", Name: "call", Type: "doTracking"}, 200, 24),
			`label=<<font point-size="8"><i>«action»</i></font><br/><font point-size="11"><b>call : doTracking</b></font>>`},
		{"keyword dropped only when the floor holds no room for it", stated(&Node{ID: "n", Kind: "action", Name: "call", Type: "doTracking"}, 200, 16),
			`label=<<font point-size="12"><b>call : doTracking</b></font>>`},
		{"detail only while height remains", stated(&Node{ID: "n", Kind: "state", Name: "idle", Detail: "entry, do"}, 200, 40),
			`label=<<font point-size="10"><i>«state»</i></font><br/><b>idle</b>>`},
		{"detail when it fits", stated(&Node{ID: "n", Kind: "state", Name: "idle", Detail: "entry, do"}, 200, 60),
			`label=<<font point-size="10"><i>«state»</i></font><br/><b>idle</b><br/>entry, do>`},
		{"a compartment row shrinks to one line", stated(&Node{ID: "n", Kind: "attribute", Name: "errorReq", Type: "Real"}, 449, 14),
			`label=<<font point-size="11"><b>errorReq : Real</b></font>>, margin=0, pos="224.5,-7!", pin=true, width=6.236111111111111, height=0.19444444444444445, fixedsize=true];`},
		{"a name too long for the floor is ellipsized", stated(&Node{ID: "n", Kind: "attribute", Name: "'a name that runs on well past the width of the row it is drawn in'"}, 120, 14),
			`label=<<font point-size="8"><b>&#39;a name that runs on we…</b></font>>, margin=0, pos="60,-7!", pin=true, width=1.6666666666666667, height=0.19444444444444445, fixedsize=true];`},
		{"a word wider than the box is broken across lines", stated(&Node{ID: "n", Kind: "action", Name: "Reconfiguration"}, 60, 60),
			`label=<<font point-size="9"><i>«action»</i></font><br/><font point-size="12"><b>Reconfig<br/>uration</b></font>>`},
		{"shrinking to keep a word whole comes before breaking it", stated(&Node{ID: "n", Kind: "part", Name: "EventStream"}, 77, 32),
			`label=<<font point-size="8"><i>«part»</i></font><br/><font point-size="10"><b>EventStream</b></font>>`},
		{"the head wraps and shrinks to keep the keyword", stated(&Node{ID: "n", Kind: "part", Name: "pump", Type: "Pump"}, 60, 40),
			`label=<<font point-size="9"><i>«part»</i></font><br/><font point-size="12"><b>pump<br/>: Pump</b></font>>`},
		// Twenty bold 14pt glyphs measure 196pt: the whole width is the label's, no margin off it.
		// The 18pt height holds one 14pt line, not the keyword line too even at the floor.
		{"a head filling the width keeps its size", stated(&Node{ID: "n", Kind: "action", Name: "doughboundhoundpound"}, 196, 18),
			`label=<<b>doughboundhoundpound</b>>, margin=0, pos="98,-9!"`},
		{"a head a point over the width shrinks", stated(&Node{ID: "n", Kind: "action", Name: "doughboundhoundpound"}, 195, 18),
			`label=<<font point-size="13"><b>doughboundhoundpound</b></font>>, margin=0, pos="97.5,-9!"`},
	}
	for _, tc := range cases {
		dot, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{tc.node}}).DOTWith(pilotNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.name, err)
		}
		checkDOTSyntax(t, dot)
		if !strings.Contains(dot, tc.want) {
			t.Errorf("%s: DOT lacks %q:\n%s", tc.name, tc.want, dot)
		}
		if !strings.Contains(dot, "fixedsize=true") {
			t.Errorf("%s: the stated box is not fixed:\n%s", tc.name, dot)
		}
		if !strings.Contains(dot, ", margin=0, ") {
			t.Errorf("%s: the stated box keeps Graphviz's margin, which the fit did not allow for:\n%s", tc.name, dot)
		}
	}
	// With keywords hidden the head alone is fitted, at the size it holds.
	hidden := stated(&Node{ID: "n", Kind: "action", Name: "call", Type: "doTracking"}, 200, 24)
	dot, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{hidden}, Shown: Shown{ElementTypings: true}}).DOTWith(Options{Style: StylePilot})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `label=<<b>call : doTracking</b>>, margin=0`; !strings.Contains(dot, want) {
		t.Errorf("keyword-less DOT lacks %q:\n%s", want, dot)
	}
	// A node with no stated size keeps the label-fitted box and the plain label.
	loose := &Node{ID: "n", Kind: "action", Name: "Execute Find and Identify Algorithm", Geometry: &Geometry{X: 0, Y: 0}}
	dot, err = (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{loose}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `label=<<font point-size="10"><i>«action»</i></font><br/><b>Execute Find and Identify Algorithm</b>>, pos="`; !strings.Contains(dot, want) || strings.Contains(dot, "fixedsize") {
		t.Errorf("unsized node's DOT lacks %q or fixes its size:\n%s", want, dot)
	}
}

// The fitting measures with the font's metrics: dotFitText wraps a head at the
// runes a bold line of the size holds and picks the largest size whose wrapped
// lines stack within the height, with every word whole where a size down to
// the floor allows it.
func TestDOTFitHead(t *testing.T) {
	cases := []struct {
		head          string
		width, height float64
		size          float64
		lines         []string
		fits          bool
	}{
		{"call : doTracking", 200, 80, 14, []string{"call : doTracking"}, true},
		{"call : doTracking", 100, 80, 14, []string{"call", ": doTracking"}, true},
		{"call : doTracking", 100, 20, 10, []string{"call : doTracking"}, true},
		{"errorReq : Real", 449, 14, 11, []string{"errorReq : Real"}, true},
		{"EventStream", 77, 32, 10, []string{"EventStream"}, true},
		{"Reconfiguration", 60, 60, 14, []string{"Reconfi", "guratio", "n"}, true},
		{"abcdefghijklmnopqrstuvwxyz", 40, 14, 8, []string{"abcdef…"}, false},
		{"abcdefghijklmnopqrstuvwxyz", 40, 30, 8, []string{"abcdefg", "hijklmno", "pqrstu…"}, false},
		// A lone glyph wrapping cannot narrow is shrunk to the size it fits across at.
		{"日", 12, 25, 11, []string{"日"}, true},
		{"W", 9, 25, 8, []string{"…"}, false},
		{"W W", 9, 25, 8, []string{"…", "…"}, false},
	}
	for _, tc := range cases {
		size, lines, fits := dotFitText([]string{tc.head}, true, tc.width, tc.height, dotFontSize)
		if size != tc.size || fits != tc.fits || strings.Join(lines, "|") != strings.Join(tc.lines, "|") {
			t.Errorf("dotFitText(%q, %v, %v) = %v, %q, %v; want %v, %q, %v", tc.head, tc.width, tc.height, size, lines, fits, tc.size, tc.lines, tc.fits)
		}
	}
	// dotWrap fills lines to a width: here the width of a line it should fill exactly.
	width := func(text string) float64 { return dotTextWidth(text, 10, false) }
	for _, tc := range []struct {
		text  string
		width float64
		want  []string
	}{
		{"a b c", width("a b"), []string{"a b", "c"}},
		{"a b c", width("a"), []string{"a", "b", "c"}},
		{"abcdef gh", width("abcd"), []string{"abcd", "ef", "gh"}},
		{"  spaced   out  ", width("spaced out"), []string{"spaced out"}},
		{"", width("abcde"), []string{""}},
		{"call : Pump", width(": Pump"), []string{"call", ": Pump"}},
		{": Pump", width(": Pump"), []string{": Pump"}},
		{"a :", width("a"), []string{"a", ":"}},
		{"iw", width("i"), []string{"i", "w"}},
	} {
		if got := dotWrap(tc.text, tc.width, 10, false); strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("dotWrap(%q, %g) = %q, want %q", tc.text, tc.width, got, tc.want)
		}
	}
}

// A symbol kind in a stated box is drawn as its notation with no text inside:
// decision, merge and choice a diamond, fork and join a filled bar, initial a
// filled dot, final the double ring, a terminate action the crossed circle, a port its square.
// A name the rendering has is set beside the symbol; a synthesized one is not
// drawn. Without a stated box the kinds keep their labelled shapes.
func TestDOTSymbolsInStatedBoxes(t *testing.T) {
	cases := []struct {
		name string
		node *Node
		want string
	}{
		{"decision", stated(&Node{ID: "n", Kind: "decision", Name: "decide2", NameSynthesized: true}, 24, 12),
			`"n" [shape=diamond, label="", pos="12,-6!", pin=true, width=0.3333333333333333, height=0.16666666666666666, fixedsize=true];`},
		{"merge", stated(&Node{ID: "n", Kind: "merge"}, 24, 12), `"n" [shape=diamond, label="", pos=`},
		{"choice", stated(&Node{ID: "n", Kind: "choice", Name: "which"}, 24, 12), `"n" [shape=diamond, label="", xlabel="which", pos=`},
		{"fork", stated(&Node{ID: "n", Kind: "fork", Name: "fork", NameSynthesized: true}, 120, 6),
			`"n" [fillcolor=black, label="", pos="60,-3!", pin=true, width=1.6666666666666667, height=0.08333333333333333, fixedsize=true];`},
		{"join", stated(&Node{ID: "n", Kind: "join", Name: "sync"}, 120, 6), `"n" [fillcolor=black, label="", xlabel="sync", pos=`},
		{"initial", stated(&Node{ID: "n", Kind: "initial", Name: "start", NameSynthesized: true}, 20, 20),
			`"n" [shape=circle, fillcolor=black, label="", pos="10,-10!", pin=true, width=0.2777777777777778, height=0.2777777777777778, fixedsize=true];`},
		{"final", stated(&Node{ID: "n", Kind: "final", Name: "final", NameSynthesized: true}, 20, 20),
			`"n" [shape=doublecircle, fillcolor=black, label="", pos=`},
		{"terminate action", stated(&Node{ID: "n", Kind: terminateKind, Name: "final", NameSynthesized: true}, 20, 20),
			`"n" [shape=circle, fillcolor=white, label=<<b>✕</b>>, margin=0, pos=`},
		{"named final", stated(&Node{ID: "n", Kind: "final", Name: "done"}, 20, 20),
			`"n" [shape=doublecircle, fillcolor=black, label="", xlabel="done", pos=`},
		{"junction", stated(&Node{ID: "n", Kind: "junction", Name: "j"}, 16, 16),
			`"n" [shape=circle, fillcolor=black, label="", xlabel="j", pos=`},
		{"port", stated(&Node{ID: "n", Kind: "port", Name: "cmdIn", Type: "CmdPort"}, 12, 12),
			`"n" [label="", xlabel="cmdIn : CmdPort", pos="6,-6!", pin=true, width=0.16666666666666666, height=0.16666666666666666, fixedsize=true];`},
		{"ref port", stated(&Node{ID: "n", Kind: "ref port", Name: "p"}, 12, 12), `"n" [label="", xlabel="p", pos=`},
		{"typed anonymous port", stated(&Node{ID: "n", Kind: "port", Type: "DataPort"}, 12, 12), `"n" [label="", xlabel=": DataPort", pos=`},
		{"typed synthesized-name port", stated(&Node{ID: "n", Kind: "port", Name: "port2", NameSynthesized: true, Type: "DataPort"}, 12, 12),
			`"n" [label="", xlabel=": DataPort", pos=`},
		{"untyped anonymous port", stated(&Node{ID: "n", Kind: "port"}, 12, 12), `"n" [label="", pos=`},
	}
	for _, tc := range cases {
		dot, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{tc.node}}).DOTWith(pilotNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.name, err)
		}
		checkDOTSyntax(t, dot)
		if !strings.Contains(dot, tc.want) {
			t.Errorf("%s: DOT lacks %q:\n%s", tc.name, tc.want, dot)
		}
		if strings.Contains(dot, "«") {
			t.Errorf("%s: a symbol carries a keyword line:\n%s", tc.name, dot)
		}
	}
	// A port under a palette keeps its family fill, so the square is coloured.
	dot, err := (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{stated(&Node{ID: "n", Kind: "port", Name: "p"}, 12, 12)}}).DOTWith(Options{Style: StylePilot, Show: AllShown(), Palette: PaletteOkabeIto})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `"n" [fillcolor="#99D8C7", color="#009E73", penwidth=1, label="", xlabel="p", pos=`; !strings.Contains(dot, want) {
		t.Errorf("palette port DOT lacks %q:\n%s", want, dot)
	}
	// A port def is a definition, not a symbol; a symbol kind with no stated size
	// is labelled as before.
	for _, tc := range []struct {
		name string
		node *Node
		want string
	}{
		{"port def", stated(&Node{ID: "n", Kind: "port def", Name: "CmdPort"}, 120, 40),
			`label=<<font point-size="10"><i>«port def»</i></font><br/><b>CmdPort</b>>`},
		{"unsized decision", &Node{ID: "n", Kind: "decision", Name: "decide", Geometry: &Geometry{X: 5, Y: 5}},
			`"n" [label=<<font point-size="10"><i>«decision»</i></font><br/><b>decide</b>>, pos=`},
		{"unsized terminate action", &Node{ID: "n", Kind: terminateKind, Name: "final"},
			`"n" [shape=circle, fillcolor=white, label=<<b>✕</b>>, margin=0, width=0.2, fixedsize=true, xlabel="final"];`},
		{"unsized named initial", &Node{ID: "n", Kind: "initial", Name: "begin"},
			`"n" [shape=circle, label=<<font point-size="10"><i>«initial»</i></font><br/><b>begin</b>>];`},
		{"unsized initial with a synthesized name", &Node{ID: "n", Kind: "initial", Name: "start", NameSynthesized: true},
			`"n" [shape=circle, fillcolor=black, label="", width=0.2];`},
	} {
		dot, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{tc.node}}).DOTWith(pilotNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.name, err)
		}
		if !strings.Contains(dot, tc.want) {
			t.Errorf("%s: DOT lacks %q:\n%s", tc.name, tc.want, dot)
		}
	}
}

// A synthesized name is drawn nowhere: a plain node with one is drawn as its
// source drew it, unnamed, so a typed one reads ": Type" and an untyped one its kind.
func TestDOTSynthesizedNameOnAPlainNode(t *testing.T) {
	for _, tc := range []struct {
		name string
		node *Node
		want string
	}{
		{"typed", &Node{ID: "n", Kind: "action", Name: "call", Type: "doTracking", NameSynthesized: true},
			`label=<<font point-size="10"><i>«action»</i></font><br/><b>: doTracking</b>>`},
		{"untyped", &Node{ID: "n", Kind: "action", Name: "send2", NameSynthesized: true}, `label=<<b>action</b>>`},
	} {
		dot, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{stated(tc.node, 140, 40)}}).DOTWith(pilotNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.name, err)
		}
		if !strings.Contains(dot, tc.want) {
			t.Errorf("%s: DOT lacks %q:\n%s", tc.name, tc.want, dot)
		}
	}
}

// A stated box is written before the stated boxes it encloses, whatever order
// the rendering lists them in, so Graphviz paints the enclosed ones on top;
// boxes that do not nest, and boxes not stated (here the strip's), keep the
// rendering's order.
func TestDOTWritesAnEnclosingBoxFirst(t *testing.T) {
	inner := &Node{ID: "inner", Kind: "part", Name: "sensor", Geometry: &Geometry{X: 20, Y: 20, Width: 60, Height: 30, HasSize: true}}
	outer := &Node{ID: "outer", Kind: "part", Name: "bench", Geometry: &Geometry{X: 0, Y: 0, Width: 300, Height: 200, HasSize: true}}
	beside := &Node{ID: "beside", Kind: "part", Name: "rack", Geometry: &Geometry{X: 400, Y: 0, Width: 60, Height: 30, HasSize: true}}
	loose := &Node{ID: "loose", Kind: "part", Name: "spare"}
	dot, err := (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{inner, beside, loose, outer}}).DOTWith(Options{Unplaced: UnplacedStrip})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	last := -1
	for _, id := range []string{"outer", "inner", "beside", "loose"} {
		at := strings.Index(dot, "\n  "+dotQuote(id)+" [")
		if at < 0 {
			t.Fatalf("DOT lacks node %q:\n%s", id, dot)
		}
		if at < last {
			t.Errorf("node %q written out of draw order:\n%s", id, dot)
		}
		last = at
	}
}

// A stated box that holds other stated boxes keeps its title in the strip above
// the topmost of them, as the notation's header compartment does: the label is
// fitted to that strip's height and set at the top, so no member covers it. A
// box holding none, or with a name too long for the strip, is fitted as before,
// to the whole box, or cut to the strip and ellipsized; a strip too thin for one
// line at the floor sets the head outside the box instead. A stated box drawn as
// a cluster round its children is fitted the same way.
func TestDOTHeadsAnEnclosingBoxAboveItsMembers(t *testing.T) {
	// Cameo's IBD: a 300×200 part with two members from 40px down, a third box beside it.
	member := func(id string, x, y float64) *Node {
		return &Node{ID: id, Kind: "part", Name: id, Geometry: &Geometry{X: x, Y: y, Width: 80, Height: 30, HasSize: true}}
	}
	outer := &Node{ID: "outer", Kind: "part", Name: "'summit Installation'", Type: "'Summit Installation'",
		Geometry: &Geometry{X: 0, Y: 0, Width: 300, Height: 200, HasSize: true}}
	beside := &Node{ID: "beside", Kind: "part", Name: "rack", Geometry: &Geometry{X: 400, Y: 0, Width: 300, Height: 200, HasSize: true}}
	dot, err := (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{outer, member("computer", 20, 60), member("sensor", 120, 40), beside}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	for _, want := range []string{
		// The 40px strip holds the keyword line over the head on one 12pt line (34.5px); the label sits at the top.
		`"outer" [style="rounded,filled", label=<<font point-size="9"><i>«part»</i></font><br/><font point-size="12"><b>&#39;summit Installation&#39; : &#39;Summit Installation&#39;</b></font>>, margin=0, labelloc=t, pos="150,-100!", pin=true, width=4.166666666666667, height=2.7777777777777777, fixedsize=true];`,
		// A box holding nothing is fitted to the whole of it and centred; the members keep their stated boxes.
		`"beside" [style="rounded,filled", label=<<font point-size="10"><i>«part»</i></font><br/><b>rack</b>>, margin=0, pos="550,-100!"`,
		`"computer" [style="rounded,filled", label=<<font point-size="10"><i>«part»</i></font><br/><b>computer</b>>, margin=0, pos="60,-75!", pin=true, width=1.1111111111111112, height=0.4166666666666667, fixedsize=true];`,
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("DOT lacks %q:\n%s", want, dot)
		}
	}
	// A node the Layout only places, its box sized to its label, is no member: the title is fitted to the whole box.
	placed := &Node{ID: "loose", Kind: "action", Name: "spare", Geometry: &Geometry{X: 20, Y: 20}}
	dot, err = (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{outer, placed}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `"outer" [style="rounded,filled", label=<<font point-size="10"><i>«part»</i></font><br/><b>&#39;summit Installation&#39; : &#39;Summit<br/>Installation&#39;</b>>, margin=0, pos="150,-100!"`; !strings.Contains(dot, want) {
		t.Errorf("DOT lacks %q:\n%s", want, dot)
	}
	// A member 10px below the top leaves the title one 8pt line, cut to the width and ellipsized.
	narrow := &Node{ID: "outer", Kind: "part", Name: outer.Name, Type: outer.Type, Geometry: &Geometry{X: 0, Y: 0, Width: 150, Height: 200, HasSize: true}}
	dot, err = (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{narrow, member("computer", 20, 10)}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `"outer" [style="rounded,filled", label=<<font point-size="8"><b>&#39;summit Installation&#39; : &#39;Summit…</b></font>>, margin=0, labelloc=t, pos="75,-100!"`; !strings.Contains(dot, want) {
		t.Errorf("DOT lacks %q:\n%s", want, dot)
	}
	// A member 9px below the top leaves no room for a line even at the floor: the head is set outside.
	dot, err = (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{narrow, member("computer", 20, 9)}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `"outer" [style="rounded,filled", label="", xlabel="'summit Installation' : 'Summit Installation'", pos="75,-100!"`; !strings.Contains(dot, want) {
		t.Errorf("DOT lacks %q:\n%s", want, dot)
	}
	// A cluster's label is fitted to its stated box the same way: the title wrapped
	// to the 40px strip above its child, the keyword line left out.
	framed := &Node{ID: "outer", Kind: "part", Name: outer.Name, Type: outer.Type, Geometry: outer.Geometry, Children: []*Node{member("computer", 20, 40)}}
	dot, err = (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{framed}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	if want := "subgraph \"cluster_outer\" {\n    label=<<font point-size=\"9\"><i>«part»</i></font><br/><font point-size=\"12\"><b>&#39;summit Installation&#39; : &#39;Summit Installation&#39;</b></font>>;\n"; !strings.Contains(dot, want) {
		t.Errorf("DOT lacks %q:\n%s", want, dot)
	}
	// A cluster's label has no outside to go to: a strip thinner than a line still gets one line at the floor.
	framed.Children[0].Geometry.Y = 4
	dot, err = (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{framed}}).DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := "subgraph \"cluster_outer\" {\n    label=<<font point-size=\"8\"><b>&#39;summit Installation&#39; : &#39;Summit Installation&#39;</b></font>>;\n"; !strings.Contains(dot, want) {
		t.Errorf("DOT lacks %q:\n%s", want, dot)
	}
}

// A stated box too short for one line at the floor, or too narrow for one glyph,
// holds no text: its head — a name, a type or the text of what it does — is set
// outside as `xlabel`, as a symbol's is, and a box with nothing but its kind to
// show is left bare.
func TestDOTSetsATinyBoxsHeadOutside(t *testing.T) {
	for _, tc := range []struct {
		name string
		node *Node
		want string
	}{
		{"short", &Node{ID: "n", Kind: "action", Name: "tick", Geometry: &Geometry{X: 0, Y: 0, Width: 20, Height: 6, HasSize: true}},
			`"n" [style="rounded,filled", label="", xlabel="tick", pos="10,-3!", pin=true, width=0.2777777777777778, height=0.08333333333333333, fixedsize=true];`},
		{"narrow", &Node{ID: "n", Kind: "part", Type: "Pump", Geometry: &Geometry{X: 0, Y: 0, Width: 4, Height: 40, HasSize: true}},
			`"n" [style="rounded,filled", label="", xlabel=": Pump", pos="2,-20!"`},
		{"bare", &Node{ID: "n", Kind: "action", Geometry: &Geometry{X: 0, Y: 0, Width: 20, Height: 6, HasSize: true}},
			`"n" [style="rounded,filled", label="", pos="10,-3!"`},
		{"headed by its text", &Node{ID: "n", Kind: "action", Name: "value3", NameSynthesized: true, Text: "true", Geometry: &Geometry{X: 0, Y: 0, Width: 20, Height: 6, HasSize: true}},
			`"n" [style="rounded,filled", label="", xlabel="true", pos="10,-3!"`},
		{"one line", &Node{ID: "n", Kind: "action", Name: "tick", Geometry: &Geometry{X: 0, Y: 0, Width: 30, Height: 10, HasSize: true}},
			`"n" [style="rounded,filled", label=<<font point-size="8"><b>tick</b></font>>, margin=0, pos="15,-5!"`},
	} {
		dot, err := (&Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{tc.node}}).DOTWith(pilotNotation)
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.name, err)
		}
		checkDOTSyntax(t, dot)
		if !strings.Contains(dot, tc.want) {
			t.Errorf("%s: DOT lacks %q:\n%s", tc.name, tc.want, dot)
		}
	}
}

// dotFitText fits each entry wrapped separately, so a line boundary is kept:
// two one-rune lines stay two lines where one wrap would join them, and a word
// one entry must break fails the whole-word pass for all.
func TestDOTFitTextWrapsEachLine(t *testing.T) {
	size, lines, fits := dotFitText([]string{"a", "b"}, false, 100, 100, dotFontSize)
	if size != dotFontSize || !fits || strings.Join(lines, "|") != "a|b" {
		t.Errorf("dotFitText(a, b) = %v, %q, %v; want 14, a|b, true", size, lines, fits)
	}
	// "wordier" is wider than 30pt even at the floor, so the broken pass applies
	// to both entries at 14pt: "lines", which shrinking a point would keep whole,
	// is broken with it.
	size, lines, fits = dotFitText([]string{"wordier", "lines"}, false, 30, 100, dotFontSize)
	if size != 14 || !fits || strings.Join(lines, "|") != "wor|dier|line|s" {
		t.Errorf("dotFitText(wordier, lines) = %v, %q, %v; want 14, wor|dier|line|s, true", size, lines, fits)
	}
}

// A Cameo label with detail lines is set in the compartment table, whose cell
// padding takes room of its own: a stated box that holds the text lines alone
// keeps only the detail lines the table leaves room for, a box with room for
// no detail line gives its whole self to the title, and Graphviz, when
// present, agrees no box is too small.
func TestDOTCameoCompartmentFitsItsChrome(t *testing.T) {
	// Four 11pt lines stack in 55pt; the table about them needs 8pt more.
	node := stated(&Node{ID: "n", Kind: "state", Name: "OFF", Detail: "entry / configMode, do / update"}, 104, 60)
	source, err := (&Rendering{View: "V", Kind: KindState, Roots: []*Node{node}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, source)
	want := `label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td><b>OFF</b></td></tr><hr/><tr><td align="left">entry /<br/>configMode</td></tr></table>>, margin=0`
	if !strings.Contains(source, want) {
		t.Errorf("DOT lacks %q:\n%s", want, source)
	}
	roomy := stated(&Node{ID: "n", Kind: "state", Name: "OFF", Detail: "entry / configMode, do / update"}, 104, 70)
	source, err = (&Rendering{View: "V", Kind: KindState, Roots: []*Node{roomy}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `<tr><td><b>OFF</b></td></tr><hr/><tr><td align="left">entry /<br/>configMode<br/>do / update</td></tr>`; !strings.Contains(source, want) {
		t.Errorf("roomier box's DOT lacks %q:\n%s", want, source)
	}
	// At 8pt the title is 58pt wide: one line in the 60pt box, two in the 56pt the table leaves.
	short := stated(&Node{ID: "n", Kind: "state", Name: "Standing By", Detail: "entry / start"}, 60, 20)
	source, err = (&Rendering{View: "V", Kind: KindState, Roots: []*Node{short}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `label=<<font point-size="8"><b>Standing By</b></font>>, margin=0`; !strings.Contains(source, want) {
		t.Errorf("short box's DOT lacks %q:\n%s", want, source)
	}
	// Two 11pt lines stack in 27.5pt: within the box, but not with the table about them.
	snug := stated(&Node{ID: "n", Kind: "state", Name: "OFF", Detail: "entry / start"}, 200, 30)
	source, err = (&Rendering{View: "V", Kind: KindState, Roots: []*Node{snug}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `label=<<b>OFF</b>>, margin=0`; !strings.Contains(source, want) {
		t.Errorf("snug box's DOT lacks %q:\n%s", want, source)
	}
	dot := hostDot
	if dot == "" {
		t.Skip("OPENSYSML_DOT not set")
	}
	for _, n := range []*Node{node, roomy, short, snug} {
		source, err := (&Rendering{View: "V", Kind: KindState, Roots: []*Node{n}}).DOTWith(Options{Style: StyleCameo})
		if err != nil {
			t.Fatalf("DOT: %v", err)
		}
		cmd := exec.Command(dot, "-Kneato", "-n2", "-Tplain")
		cmd.Stdin = strings.NewReader(source)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if _, err := cmd.Output(); err != nil {
			t.Fatalf("dot: %v\n%s", err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("box %gx%g: dot warned: %s\n%s", n.Geometry.Width, n.Geometry.Height, stderr.String(), source)
		}
	}
}

// A line is fitted at the height the font sets it, over Graphviz's 1.2em estimate:
// four 11pt lines in a table take 62pt of a 61pt box (60.8pt by the estimate),
// so the last detail line is left off rather than written for Graphviz to find
// the box too small.
func TestDOTFitsLinesAtTheFontsHeight(t *testing.T) {
	node := stated(&Node{ID: "n", Kind: "state", Name: "INITIALIZING", Detail: "entry / initializeM1RTC, do / configDefaultParams"}, 136, 61)
	source, err := (&Rendering{View: "V", Kind: KindState, Roots: []*Node{node}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, source)
	want := `label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="2"><tr><td><b>INITIALIZING</b></td></tr><hr/><tr><td align="left">entry / initializeM1RTC</td></tr></table>>, margin=0`
	if !strings.Contains(source, want) {
		t.Errorf("DOT lacks %q:\n%s", want, source)
	}
	// A 36x22 Cameo note holds no «comment» head across it: the text alone, shrunk to fit.
	note := Note{Text: "<html>", X: 10, Y: 10, Width: 36, Height: 22, HasSize: true}
	noted, err := (&Rendering{View: "V", Kind: KindState, Roots: []*Node{node}, Notes: []Note{note}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if want := `margin=0, label=<<font point-size="8">&lt;html&gt;</font>>`; !strings.Contains(noted, want) {
		t.Errorf("noted DOT lacks %q:\n%s", want, noted)
	}
	dot := hostDot
	if dot == "" {
		t.Skip("OPENSYSML_DOT not set")
	}
	for _, source := range []string{source, noted} {
		cmd := exec.Command(dot, "-Kneato", "-n2", "-Tplain")
		cmd.Stdin = strings.NewReader(source)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if _, err := cmd.Output(); err != nil {
			t.Fatalf("dot: %v\n%s", err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("dot warned: %s\n%s", stderr.String(), source)
		}
	}
}

// A node whose Style sets a font size is drawn at it, so its label is measured
// and fitted from that size, and a shrunk size is written relative to it.
func TestDOTFittedLabelStartsFromTheStyledSize(t *testing.T) {
	// Twenty bold glyphs take 186pt at 14pt and 148pt at 11pt.
	node := stated(&Node{ID: "n", Kind: "action", Name: "SendAck_TakeSnapshot", Style: &Style{FontSize: 14}}, 148, 40)
	source, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{node}}).DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, source)
	for _, want := range []string{`label=<<font point-size="11"><b>SendAck_TakeSnapshot</b></font>>, margin=0`, "fontsize=14"} {
		if !strings.Contains(source, want) {
			t.Errorf("DOT lacks %q:\n%s", want, source)
		}
	}
	// Unstated, the box is sized to the label at the styled size.
	loose := &Node{ID: "n", Kind: "action", Name: "SendAck_TakeSnapshot", Style: &Style{FontSize: 14}}
	if w, _ := (labeller{skin: skinOf(StyleCameo)}).dotLabelExtent(loose); w != 20*14*dotBoldGlyphEm {
		t.Errorf("styled extent width = %g, want %g", w, 20*14*dotBoldGlyphEm)
	}
	dot := hostDot
	if dot == "" {
		t.Skip("OPENSYSML_DOT not set")
	}
	cmd := exec.Command(dot, "-Kneato", "-n2", "-Tplain")
	cmd.Stdin = strings.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if _, err := cmd.Output(); err != nil {
		t.Fatalf("dot: %v\n%s", err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("dot warned: %s\n%s", stderr.String(), source)
	}
}

// A glyph the metric tables lack is measured by its width class: an East Asian
// wide or fullwidth glyph an em, a combining mark nothing, so a stated box of
// such text is fitted at the width Graphviz sets it, not the Latin average. The
// Graphviz check needs a font holding the glyphs: without one Pango draws hex
// boxes of a size that is no glyph's, so it is skipped where fontconfig has none.
func TestDOTMeasuresWideGlyphsAnEm(t *testing.T) {
	if got, want := dotTextWidth("日本語", 14, false), dotTextWidth("mmm", 14, false); got < want {
		t.Errorf("three wide glyphs measure %gpt, narrower than three m's %gpt", got, want)
	}
	if got, want := dotTextWidth("ＡＢＣ", 14, true), 3*14.0; got < want {
		t.Errorf("three fullwidth glyphs measure %gpt, want at least %gpt", got, want)
	}
	if got, want := dotTextWidth("e\u0301", 14, false), dotTextWidth("e", 14, false); got != want {
		t.Errorf("a combining mark widens e from %gpt to %gpt", want, got)
	}
	render := func(node *Node) string {
		source, err := (&Rendering{View: "V", Kind: KindAction, Roots: []*Node{node}}).DOTWith(Options{Style: StyleCameo})
		if err != nil {
			t.Fatalf("DOT: %v", err)
		}
		checkDOTSyntax(t, source)
		return source
	}
	// Seven wide glyphs take 78pt at the skin's 11pt: a 70pt box holds them only shrunk or wrapped.
	seven := render(stated(&Node{ID: "n", Kind: "action", Name: "日本語テキスト"}, 70, 60))
	if strings.Contains(seven, `label=<<b>日本語テキスト</b>>`) {
		t.Errorf("seven wide glyphs are written on one 11pt line of a 70pt box:\n%s", seven)
	}
	// One wide glyph takes 12pt at the skin's 11pt: a 12pt box holds it whole.
	one := render(stated(&Node{ID: "n", Kind: "action", Name: "日"}, 12, 25))
	if want := `label=<<b>日</b>>, margin=0`; !strings.Contains(one, want) {
		t.Errorf("one wide glyph's DOT lacks %q:\n%s", want, one)
	}
	// A bold W is 10pt across even at the floor: a 9pt box gets the ellipsis.
	narrow := render(stated(&Node{ID: "n", Kind: "action", Name: "W"}, 9, 25))
	if want := `label=<<font point-size="8"><b>…</b></font>>, margin=0`; !strings.Contains(narrow, want) {
		t.Errorf("narrow box's DOT lacks %q:\n%s", want, narrow)
	}
	dot := hostDot
	if dot == "" {
		t.Skip("OPENSYSML_DOT not set")
	}
	sources := []string{narrow}
	if fonts, err := exec.Command("fc-list", ":charset=65e5", "family").Output(); err == nil && len(bytes.TrimSpace(fonts)) != 0 {
		sources = append(sources, seven, one)
	}
	for _, source := range sources {
		cmd := exec.Command(dot, "-Kneato", "-n2", "-Tplain")
		cmd.Stdin = strings.NewReader(source)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if _, err := cmd.Output(); err != nil {
			t.Fatalf("dot: %v\n%s", err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("dot warned: %s\n%s", stderr.String(), source)
		}
	}
}

// A note's label is its text; in a stated box it is composed to fit as a node's
// is, in plain glyphs at the label size or shrunk — `margin=0` so the whole box
// is the label's — and a box holding no line even at the floor sets the text
// outside as `xlabel`. The Cameo «comment» head rides above the fitted text.
func TestDOTNoteLabelFitsAStatedBox(t *testing.T) {
	box := func(width, height float64) *nodeBox {
		return &nodeBox{high: Point{X: width, Y: height}, stated: true}
	}
	pilot := &dotWriter{labels: labeller{}, skin: skinOf(StylePilot)}
	for _, tc := range []struct {
		name string
		note Note
		box  *nodeBox
		want string
	}{
		{"unstated", Note{Text: "call"}, nil, `label="call"`},
		{"unstated box", Note{Text: "call"}, &nodeBox{high: Point{X: 200, Y: 40}}, `label="call"`},
		{"stated holds 14pt", Note{Text: "call"}, box(200, 40), `margin=0, label=<call>`},
		{"stated shrinks", Note{Text: "ok"}, box(66, 14), `margin=0, label=<<font point-size="11">ok</font>>`},
		{"stated holds no line", Note{Text: "call"}, box(200, 4), `label="", xlabel="call"`},
	} {
		got := strings.Join(pilot.dotNoteLabel(tc.note, tc.box), ", ")
		if got != tc.want {
			t.Errorf("%s: dotNoteLabel = %q, want %q", tc.name, got, tc.want)
		}
	}
	cameo := &dotWriter{labels: labeller{skin: skinOf(StyleCameo)}, skin: skinOf(StyleCameo)}
	for _, tc := range []struct {
		name string
		note Note
		box  *nodeBox
		want string
	}{
		{"unstated", Note{Text: "ok"}, nil, `label=<<font point-size="9">«comment»</font><br/>ok>`},
		{"header and a body line fit", Note{Text: "ok"}, box(100, 40), `margin=0, label=<<font point-size="9">«comment»</font><br/>ok>`},
		{"header dropped when only one line fits", Note{Text: "doAcquisition"}, box(66, 14), `margin=0, label=<<font point-size="9">doAcquisition</font>>`},
		{"header dropped when it does not fit across", Note{Text: "ok"}, box(40, 40), `margin=0, label=<ok>`},
	} {
		if got := strings.Join(cameo.dotNoteLabel(tc.note, tc.box), ", "); got != tc.want {
			t.Errorf("cameo %s: dotNoteLabel = %q, want %q", tc.name, got, tc.want)
		}
	}
}
