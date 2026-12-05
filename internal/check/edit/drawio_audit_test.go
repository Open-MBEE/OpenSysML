package edit

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

var (
	updateAudit = flag.Bool("update-layout-audit", false, "rewrite testdata/*_audit.digest")
	writeAudit  = flag.String("write-layout-audit", "", "directory to write every audit cell to, one file per matrix")
)

// auditDigests checks the matrices of one audit against a file holding, for each section of
// each matrix, its number of cells and the digest of their lines.
type auditDigests struct {
	file string
	mu   sync.Mutex
	got  map[string][]string
	keys []string
}

// newAuditDigests is the digests of file, rewritten from what the test's matrices give when updating.
func newAuditDigests(t *testing.T, file string) *auditDigests {
	d := &auditDigests{file: file, got: map[string][]string{}}
	t.Cleanup(func() {
		if !*updateAudit || t.Failed() {
			return
		}
		var out strings.Builder
		for _, key := range d.keys {
			out.WriteString(strings.Join(d.got[key], "\n") + "\n")
		}
		if err := os.WriteFile(d.file, []byte(out.String()), 0o644); err != nil {
			t.Error(err)
		}
	})
	return d
}

// expect names the matrices of the audit in the order the file lists them.
func (d *auditDigests) expect(keys ...string) { d.keys = append(d.keys, keys...) }

// check compares the sections of the matrix named key, each opening with a `## ` line, with the file's.
func (d *auditDigests) check(t *testing.T, key, matrix string) {
	t.Helper()
	if *writeAudit != "" {
		if err := os.WriteFile(filepath.Join(*writeAudit, key+".txt"), []byte(matrix), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, section := range strings.Split(matrix, "\n## ")[1:] {
		header, cells, _ := strings.Cut(section, "\n")
		sum := sha256.Sum256([]byte(cells))
		got = append(got, fmt.Sprintf("%s | %s | %d | %x", key, header, strings.Count(cells, "\n"), sum[:8]))
	}
	if *updateAudit {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.got[key] = got
		return
	}
	recorded, err := os.ReadFile(d.file)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, line := range strings.Split(string(recorded), "\n") {
		if strings.HasPrefix(line, key+" | ") {
			want = append(want, line)
		}
	}
	for i, line := range got {
		if i >= len(want) || line != want[i] {
			t.Fatalf("the audit moved in section %d of %s (write the cells with -write-layout-audit before and after, adjudicate, then -update-layout-audit):\n got %s\nwant %s",
				i+1, key, line, strings.Join(want[min(i, len(want)):min(i+1, len(want))], ""))
		}
	}
	if len(got) != len(want) {
		t.Fatalf("the audit lost sections of %s: %d, recorded %d", key, len(got), len(want))
	}
}

// auditShape is one way a model places and colours a node of the audit, drawn in P::v.
type auditShape struct {
	name string
	// model is the first document's body and a second document, "" for none, for a node reached
	// by through ("valve::seat") in the usages given.
	model func(through string, usages int) (body, other string)
	// own marks a node its drawn owner declares itself: the path of its usage is its declared name.
	own bool
	// beside is another element the shape's annotations are about, drawn after "|" with the node.
	beside string
	// undrawn marks a shape whose P::v draws the last usage alone and whose P::w, read after
	// "| w", draws the first: it takes two usages.
	undrawn bool
}

const auditBoth = " { x = 300; y = 200; }\n"

func auditStyle(name string) string {
	return "\tmetadata Style about " + name + " { fill = \"#00FF00\"; }\n"
}

func auditAbout(name string) string {
	return "\tmetadata Layout about " + name + auditBoth + auditStyle(name)
}

// auditDefs nests the members through names under root, the innermost with the body given.
func auditDefs(root, through, body string) string {
	names := strings.Split(through, "::")
	text := body
	for i := len(names) - 1; i >= 0; i-- {
		text = " part " + names[i] + " {" + text + "}"
	}
	return "\t" + root + " {" + text + " }\n"
}

func auditPlant(usages int, types ...string) string {
	text := "\tpart def Plant {"
	for i := range usages {
		text += fmt.Sprintf(" part tank%d : %s;", i+1, types[i%len(types)])
	}
	return text + " }\n"
}

const auditView = "\tview v : GeneralView { expose Plant::**; }\n"

func auditShapes() []auditShape {
	inBody := " @Layout { x = 300; y = 200; } @Style { fill = \"#00FF00\"; } "
	return []auditShape{
		{name: "own, none", own: true, model: func(through string, _ int) (string, string) {
			return auditDefs("part def Plant", through, "") + auditView, ""
		}},
		{name: "own, body", own: true, model: func(through string, _ int) (string, string) {
			return auditDefs("part def Plant", through, inBody) + auditView, ""
		}},
		{name: "inherited, none", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + auditView, ""
		}},
		{name: "inherited, body", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, inBody) + auditPlant(usages, "Tank") + auditView, ""
		}},
		{name: "package about", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + auditAbout("Tank::"+through) + auditView, ""
		}},
		{name: "re-export", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpackage B { public import Tank::*; }\n" + auditAbout("B::"+through) + auditView, ""
		}},
		{name: "other document", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + auditView,
				"package L {\n\tprivate import DiagramLayout::*;\n" + auditAbout("P::Tank::"+through) + "}\n"
		}},
		{name: "definition branch", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + "\tpart def A :> Tank;\n\tpart def B :> Tank;\n" + auditPlant(usages, "B", "A") + auditAbout("A::"+through) + auditView, ""
		}},
		{name: "per usage", model: func(through string, usages int) (string, string) {
			text := auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank")
			for i := range usages {
				text += fmt.Sprintf("\tmetadata Layout about Plant::tank%d::%s { x = %d; y = 200; }\n\tmetadata Style about Plant::tank%d::%s { fill = \"#00FF00\"; }\n", i+1, through, 100+200*i, i+1, through)
			}
			return text + auditView, ""
		}},
		{name: "shared with a part", beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpart pump;\n" +
				auditAbout("Tank::"+through+", pump") + "\tview v : GeneralView { expose Plant::**; expose pump; }\n", ""
		}},
		{name: "shared with a usage", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpackage B { public import Tank::*; }\n" +
				auditAbout(fmt.Sprintf("B::%s, Plant::tank%d::%s", through, usages, through)) + auditView, ""
		}},
		{name: "shared with a part, in the view", beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpart pump;\n" +
				"\tview v : GeneralView { expose Plant::**; expose pump;\n\t" + strings.ReplaceAll(auditAbout("Tank::"+through+", pump"), "\n\t", "\n\t\t") + "\t}\n", ""
		}},
		{name: "shared with a usage, by declared name", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") +
				auditAbout(fmt.Sprintf("Tank::%s, Plant::tank%d::%s", through, usages, through)) + auditView, ""
		}},
		{name: "shared with a usage, in the view", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tview v : GeneralView { expose Plant::**;\n\t" +
				strings.ReplaceAll(auditAbout(fmt.Sprintf("Tank::%s, Plant::tank%d::%s", through, usages, through)), "\n\t", "\n\t\t") + "\t}\n", ""
		}},
		{name: "package Style alone", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + auditStyle("Tank::"+through) + auditView, ""
		}},
		{name: "Style alone shared with a part", beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpart pump;\n" +
				auditStyle("Tank::"+through+", pump") + "\tview v : GeneralView { expose Plant::**; expose pump; }\n", ""
		}},
		{name: "a usage's Style over one stating no fill", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tmetadata Style about Tank::" + through + " { bold = true; }\n" +
				auditStyle(fmt.Sprintf("Plant::tank%d::%s", usages, through)) + auditView, ""
		}},
		{name: "exposed by its usage path, in the view", model: func(through string, usages int) (string, string) {
			usage := fmt.Sprintf("Plant::tank%d::%s", usages, through)
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") +
				"\tview v : GeneralView { expose " + usage + ";\n\t" + strings.ReplaceAll(auditAbout(usage), "\n\t", "\n\t\t") + "\t}\n", ""
		}},
		{name: "exposed by its usage path, shared with a part, in the view", beside: "P::pump", model: func(through string, usages int) (string, string) {
			usage := fmt.Sprintf("Plant::tank%d::%s", usages, through)
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpart pump;\n" +
				"\tview v : GeneralView { expose " + usage + "; expose pump;\n\t" + strings.ReplaceAll(auditAbout(usage+", pump"), "\n\t", "\n\t\t") + "\t}\n", ""
		}},
		{name: "one usage drawn, each usage's own", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, auditAbout("Plant::tank1::"+through)+auditAbout(fmt.Sprintf("Plant::tank%d::%s", usages, through)), "")
		}},
		{name: "one usage drawn, every usage's and its own", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, auditAbout("Tank::"+through)+auditAbout(fmt.Sprintf("Plant::tank%d::%s", usages, through)), "")
		}},
		{name: "one usage drawn, every usage's and its own in one statement", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, auditAbout(fmt.Sprintf("Tank::%s, Plant::tank%d::%s", through, usages, through)), "")
		}},
		{name: "one usage drawn, both usages in one statement", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, auditAbout(fmt.Sprintf("Plant::tank1::%s, Plant::tank%d::%s", through, usages, through)), "")
		}},
		{name: "one usage drawn, both usages in one statement, in the view", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, "", auditAbout(fmt.Sprintf("Plant::tank1::%s, Plant::tank%d::%s", through, usages, through)))
		}},
		{name: "one usage drawn, the other usage's, in the view", undrawn: true, model: func(through string, usages int) (string, string) {
			return auditUndrawn(through, usages, "", auditAbout("Plant::tank1::"+through))
		}},
		{name: "both usages drawn as one node, shared with a part, in the view", undrawn: true, beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditMerged(through, usages, fmt.Sprintf("Plant::tank1::%s, Plant::tank%d::%s, pump", through, usages, through))
		}},
		{name: "both usages drawn as one node, the edited one named first, in the view", undrawn: true, beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditMerged(through, usages, fmt.Sprintf("Plant::tank%d::%s, Plant::tank1::%s, pump", usages, through, through))
		}},
		{name: "both usages drawn as one node, each its own statement, in the view", undrawn: true, beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditMerged(through, usages, "Plant::tank1::"+through, fmt.Sprintf("Plant::tank%d::%s", usages, through), "pump")
		}},
		{name: "both usages drawn as one node, each its own statement, the edited one first, in the view", undrawn: true, beside: "P::pump", model: func(through string, usages int) (string, string) {
			return auditMerged(through, usages, fmt.Sprintf("Plant::tank%d::%s", usages, through), "Plant::tank1::"+through, "pump")
		}},
		{name: "in the view", model: func(through string, usages int) (string, string) {
			return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") +
				"\tview v : GeneralView { expose Plant::**;\n\t" + strings.ReplaceAll(auditAbout("Tank::"+through), "\n\t", "\n\t\t") + "\t}\n", ""
		}},
	}
}

// auditUndrawn is a model whose P::v exposes the last usage of the node alone and whose P::w exposes
// the first, with the annotations stated in the package and in P::v.
func auditUndrawn(through string, usages int, inPackage, inView string) (string, string) {
	return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + inPackage +
		fmt.Sprintf("\tview v : GeneralView { expose Plant::tank%d::%s;\n\t", usages, through) + strings.ReplaceAll(inView, "\n\t", "\n\t\t") + "\t}\n" +
		"\tview w : GeneralView { expose Plant::tank1::" + through + "; }\n", ""
}

// auditMerged is a model whose P::v exposes both usages of the node by path, drawing them as one
// node beside a pump, and states a Layout and a Style about each of the about clauses given.
func auditMerged(through string, usages int, abouts ...string) (string, string) {
	stated := ""
	for _, about := range abouts {
		stated += "\t" + strings.ReplaceAll(auditAbout(about), "\n\t", "\n\t\t")
	}
	return auditDefs("part def Tank", through, "") + auditPlant(usages, "Tank") + "\tpart pump;\n" +
		fmt.Sprintf("\tview v : GeneralView { expose Plant::tank1::%s; expose Plant::tank%d::%s; expose pump;\n", through, usages, through) +
		stated + "\t}\n" +
		"\tview w : GeneralView { expose Plant::tank1::" + through + "; }\n", ""
}

// auditEdit is one edit of the audit: operations stated directly, or a change of the exported cells.
type auditEdit struct {
	name string
	// ops states the edit for the node's declared name and the path of its last usage.
	ops func(declared, usage string) []Operation
	// change edits each exported cell of the node that all admits, the last one only otherwise.
	change func(t *testing.T, document, id string) string
	inline bool
	all    bool
	// filled keeps the change to the cells the export fills.
	filled bool
}

func auditRecolour(cell string) string {
	if drawioFill.MatchString(cell) {
		return drawioFill.ReplaceAllString(cell, "fillColor=#FFCC00;")
	}
	return strings.Replace(cell, `style="`, `style="fillColor=#FFCC00;`, 1)
}

func auditEdits() []auditEdit {
	var edits []auditEdit
	cell := func(change func(string) string) func(*testing.T, string, string) string {
		return func(t *testing.T, document, id string) string { return drawioMutate(t, document, id, change) }
	}
	changes := []struct {
		name   string
		change func(*testing.T, string, string) string
	}{
		{"move", cell(func(c string) string { return drawioShift(c, "x", 40) })},
		{"recolour", cell(auditRecolour)},
		{"uncolour", cell(func(c string) string { return drawioFill.ReplaceAllString(c, "") })},
	}
	for _, c := range changes {
		for _, inline := range []bool{true, false} {
			for _, all := range []bool{false, true} {
				name := "drawio " + c.name + map[bool]string{true: " inline", false: " view-body"}[inline] + map[bool]string{true: ", all", false: ", one"}[all]
				edits = append(edits, auditEdit{name: name, change: c.change, inline: inline, all: all, filled: c.name == "uncolour"})
			}
		}
	}
	edits = append(edits, auditEdit{name: "drawio rename, one", change: func(t *testing.T, document, id string) string {
		return drawioRelabel(t, document, id, func(label string) string { return label + "2" })
	}})
	layout, style := &semantics.Layout{X: 340, Y: 200}, &semantics.Style{Fill: "#FFCC00"}
	for _, target := range []string{"declared", "usage"} {
		for _, in := range []string{"", "P::v"} {
			where := map[string]string{"": " inline", "P::v": " in view"}[in]
			pick := func(declared, usage string) string {
				if target == "usage" {
					return usage
				}
				return declared
			}
			edits = append(edits,
				auditEdit{name: "setLayout " + target + where, ops: func(d, u string) []Operation { return []Operation{SetLayout(pick(d, u), in, layout)} }},
				auditEdit{name: "clearLayout " + target + where, ops: func(d, u string) []Operation { return []Operation{SetLayout(pick(d, u), in, nil)} }},
				auditEdit{name: "setStyle " + target + where, ops: func(d, u string) []Operation { return []Operation{SetStyle(pick(d, u), in, style)} }},
				auditEdit{name: "clearStyle " + target + where, ops: func(d, u string) []Operation { return []Operation{SetStyle(pick(d, u), in, nil)} }},
			)
		}
	}
	return edits
}

// auditDrawn reads where the model draws the node's cells and how each is filled.
func auditDrawn(t *testing.T, m Model, leaf, beside string) (string, []string, []string, *view.Rendering, view.Options) {
	t.Helper()
	return auditDrawnIn(t, m, "P::v", leaf, beside)
}

// auditDrawnIn is auditDrawn for the view named.
func auditDrawnIn(t *testing.T, m Model, viewName, leaf, beside string) (string, []string, []string, *view.Rendering, view.Options) {
	t.Helper()
	_, rendering, options := drawioModelOf(t, m, viewName)
	document, exported := drawioExport(t, rendering, options)
	var ids, at, with []string
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; beside != "" && cell.FQN == beside && cell.Vertex {
			with = append(with, "|", fmt.Sprintf("%g%s", cell.Geometry.X, cell.Style["fillColor"]))
		} else if cell.FQN == leaf && cell.Vertex {
			ids = append(ids, cell.ID)
			at = append(at, fmt.Sprintf("%g%s", cell.Geometry.X, cell.Style["fillColor"]))
		}
	}
	return document, ids, append(at, with...), rendering, options
}

// auditLines names the lines one text has and the other lacks, trimmed, but for the view's own
// opening and closing ones, which only a member added to its body moves.
func auditLines(before, after string) string {
	was := strings.Split(before, "\n")
	var out []string
	note := func(sign, line string) {
		if line = strings.TrimSpace(line); line != "}" && !strings.HasPrefix(line, "view v : GeneralView { expose ") {
			out = append(out, sign+line)
		}
	}
	for _, line := range strings.Split(after, "\n") {
		if i := slices.Index(was, line); i >= 0 {
			was = slices.Delete(was, i, i+1)
		} else {
			note("+", line)
		}
	}
	for _, line := range was {
		note("-", line)
	}
	return strings.Join(out, " ")
}

// auditStart is one shape before any edit: the model, the export of P::v and where the node is
// drawn. Every edit of the shape starts from it, an edit returning its result and changing none of it.
type auditStart struct {
	shape           auditShape
	src, other      string
	declared, usage string
	m               Model
	document        string
	ids, before     []string
	rendering       *view.Rendering
	options         view.Options
}

func (s *auditStart) load(t *testing.T, src, other string) Model {
	t.Helper()
	if other == "" {
		return loadContent(t, "model.sysml", src)
	}
	return loadEditableWorkspace(t, "model.sysml", src, map[string]string{"l.sysml": other})
}

// drawn is where m draws leaf in P::v, and in P::w too for a shape whose P::v leaves a usage undrawn.
func (s *auditStart) drawn(t *testing.T, m Model, leaf string, in []string) []string {
	t.Helper()
	if !s.shape.undrawn {
		return in
	}
	_, _, w, _, _ := auditDrawnIn(t, m, "P::w", leaf, "")
	return append(append(in, "| w"), w...)
}

func newAuditStart(t *testing.T, shape auditShape, through string, usages int) *auditStart {
	t.Helper()
	body, other := shape.model(through, usages)
	s := &auditStart{shape: shape, src: usageChainHead + body + "}\n", other: other}
	s.declared, s.usage = "P::Tank::"+through, fmt.Sprintf("P::Plant::tank%d::%s", usages, through)
	if shape.own {
		s.declared, s.usage = "P::Plant::"+through, "P::Plant::"+through
	}
	s.m = s.load(t, s.src, other)
	s.document, s.ids, s.before, s.rendering, s.options = auditDrawn(t, s.m, s.declared, shape.beside)
	s.before = s.drawn(t, s.m, s.declared, s.before)
	return s
}

// auditRun applies one edit to the shape: where the node is drawn after and what the documents
// gained and lost ("" when no cell took the change).
func auditRun(t *testing.T, s *auditStart, e auditEdit) (after []string, wrote string, err error) {
	t.Helper()
	var ops []Operation
	if e.ops != nil {
		ops = e.ops(s.declared, s.usage)
	} else {
		document, changed := s.document, false
		for i, id := range s.ids {
			if (e.all || i == len(s.ids)-1) && (!e.filled || strings.Contains(s.before[i], "#")) {
				document, changed = e.change(t, document, id), true
			}
		}
		if !changed {
			return nil, "", nil
		}
		_, imp := drawioImport(t, drawioImporter(t, s.rendering, s.options), s.rendering.View, document)
		ops = DrawioOperations(imp, e.inline)
	}
	res, err := Apply(s.m, ops)
	if err != nil {
		return nil, "", err
	}
	otherAfter := s.other
	wrote = auditLines(s.src, string(res.Content))
	for _, o := range res.Others {
		otherAfter, wrote = string(o.Content), wrote+" [l.sysml] "+auditLines(s.other, string(o.Content))
	}
	leaf := s.declared
	if strings.HasPrefix(e.name, "drawio rename") {
		leaf += "2"
	}
	edited := s.load(t, string(res.Content), otherAfter)
	_, _, after, _, _ = auditDrawn(t, edited, leaf, s.shape.beside)
	return s.drawn(t, edited, leaf, after), strings.TrimSpace(wrote), nil
}

// TestLayoutAndStyleEditAudit pins, for every edit of a node's Layout, Style and name crossed with every
// way a model places the node, what is written, what is refused, and where the node is drawn after.
func TestLayoutAndStyleEditAudit(t *testing.T) {
	t.Parallel()
	digests := newAuditDigests(t, "testdata/layout_audit.digest")
	for level, through := range []string{"valve", "valve::seat", "valve::seat::ring"} {
		for usages := 1; usages <= 2; usages++ {
			key := fmt.Sprintf("%d level(s), %d usage(s)", level+1, usages)
			digests.expect(key)
			t.Run(key, func(t *testing.T) {
				t.Parallel()
				var got strings.Builder
				for _, shape := range auditShapes() {
					if shape.own && usages == 2 || shape.undrawn && usages == 1 {
						continue
					}
					start := newAuditStart(t, shape, through, usages)
					fmt.Fprintf(&got, "\n## %s; %d usage(s); drawn %s\n", shape.name, usages, strings.Join(start.before, " "))
					for _, e := range auditEdits() {
						if shape.own && strings.Contains(e.name, " usage ") {
							continue
						}
						after, wrote, err := auditRun(t, start, e)
						switch {
						case err != nil:
							fmt.Fprintf(&got, "%-34s REFUSED %s\n", e.name, strings.ReplaceAll(err.Error(), "\n", " "))
						case wrote == "":
							fmt.Fprintf(&got, "%-34s no cell to change\n", e.name)
						default:
							fmt.Fprintf(&got, "%-34s drawn %s; %s\n", e.name, strings.Join(after, " "), wrote)
						}
					}
				}
				digests.check(t, key, got.String())
			})
		}
	}
}
