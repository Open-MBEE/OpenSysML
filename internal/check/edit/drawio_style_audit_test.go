package edit

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// styleProp is one property a Style states: how the usage's own Style and the one about every
// usage state it, the draw.io key that carries it, and that key removed from or changed in a cell.
type styleProp struct {
	name, own, same, key string
	remove, change       func(value string) string
}

func styleProps() []styleProp {
	gone := func(string) string { return "" }
	to := func(v string) func(string) string { return func(string) string { return v } }
	bit := func(b int) func(string) string {
		return func(v string) string {
			var bits int
			fmt.Sscan(v, &bits)
			if bits &^= b; bits == 0 {
				return ""
			}
			return fmt.Sprint(bits)
		}
	}
	return []styleProp{
		{"fill", `fill = "#00FF00"`, `fill = "#0000FF"`, "fillColor", gone, to("#FFCC00")},
		{"line", `line = "#00FF00"`, `line = "#0000FF"`, "strokeColor", gone, to("#FFCC00")},
		{"text", `text = "#00FF00"`, `text = "#0000FF"`, "fontColor", gone, to("#FFCC00")},
		{"font", `font = "Courier"`, `font = "Times"`, "fontFamily", gone, to("Verdana")},
		{"fontSize", `fontSize = 18`, `fontSize = 20`, "fontSize", gone, to("24")},
		{"bold", `bold = true`, `bold = true`, "fontStyle", bit(1), nil},
		{"italic", `italic = true`, `italic = true`, "fontStyle", bit(2), nil},
	}
}

// stylePlace is one way a model states a Style about every usage of the node, when other is not "",
// beside the Style about its last usage alone: the first document's body and a second document.
type stylePlace struct {
	name  string
	model func(defs func(body string) string, plant, every, usage, other, own string) (body, second string)
	// sole marks a placement that differs from "package" only in the Style about every usage.
	sole bool
}

func stylePlaces() []stylePlace {
	about := func(names, props string) string {
		if props == "" {
			return ""
		}
		return "\tmetadata Style about " + names + " { " + props + "; }\n"
	}
	return []stylePlace{
		{name: "package", model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + about("Tank::"+every, other) + about(usage, own) + auditView, ""
		}},
		{name: "through a re-export", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + "\tpackage B { public import Tank::*; }\n" + about("B::"+every, other) + about(usage, own) + auditView, ""
		}},
		{name: "in the body", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			body := ""
			if other != "" {
				body = " @Style { " + other + "; } "
			}
			return defs(body) + plant + about(usage, own) + auditView, ""
		}},
		{name: "shared with a part", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + "\tpart pump;\n" + about("Tank::"+every+", pump", other) + about(usage, own) +
				"\tview v : GeneralView { expose Plant::**; expose pump; }\n", ""
		}},
		{name: "shared with a usage", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + about("Tank::"+every+", Plant::tank1::"+every, other) + about(usage, own) + auditView, ""
		}},
		{name: "one statement", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + about("Tank::"+every+", "+usage, own) + auditView, ""
		}},
		{name: "one statement through a re-export", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + "\tpackage B { public import Tank::*; }\n" + about("B::"+every+", "+usage, own) + auditView, ""
		}},
		{name: "one statement in the view", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + "\tview v : GeneralView { expose Plant::**;\n\t" + about("Tank::"+every+", "+usage, own) + "\t}\n", ""
		}},
		{name: "in the view", model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + "\tview v : GeneralView { expose Plant::**;\n\t" + about("Tank::"+every, other) + "\t" + about(usage, own) + "\t}\n", ""
		}},
		{name: "in the view over the package's", sole: true, model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + about("Tank::"+every, other) + "\tview v : GeneralView { expose Plant::**;\n\t" + about(usage, own) + "\t}\n", ""
		}},
		{name: "other document", model: func(defs func(string) string, plant, every, usage, other, own string) (string, string) {
			return defs("") + plant + auditView,
				"package L {\n\tprivate import DiagramLayout::*;\n" + about("P::Tank::"+every, other) + about("P::"+usage, own) + "}\n"
		}},
	}
}

var styleKeys = []string{"fillColor", "strokeColor", "fontColor", "fontFamily", "fontSize", "fontStyle"}

// styleDrawn exports P::v and reads, for each cell of the node, the keys a Style states that tell it
// from an unstyled cell's.
func styleDrawn(t *testing.T, m Model, leaf string, plain map[string]string) (document string, ids, drawn []string, styles []map[string]string) {
	t.Helper()
	_, rendering, options := drawioModelOf(t, m, "P::v")
	document, exported := drawioExport(t, rendering, options)
	for i := range exported.Cells {
		cell := &exported.Cells[i]
		if cell.FQN != leaf || !cell.Vertex {
			continue
		}
		var keys []string
		for _, key := range styleKeys {
			if v := cell.Style[key]; v != plain[key] {
				keys = append(keys, key+"="+v)
			}
		}
		ids, styles = append(ids, cell.ID), append(styles, cell.Style)
		drawn = append(drawn, "["+strings.Join(keys, ",")+"]")
	}
	return document, ids, drawn, styles
}

// styleRekey gives a cell's style key the value given, "" removing it.
func styleRekey(cell, key, value string) string {
	cell = regexp.MustCompile(key+`=[^;"]*;?`).ReplaceAllString(cell, "")
	if value == "" {
		return cell
	}
	return strings.Replace(cell, `style="`, `style="`+key+"="+value+";", 1)
}

// TestStylePropertyEditAudit pins, for each property a Style states, what removing or changing it on a
// usage's node writes where another Style about every usage states the same property, another, or none.
func TestStylePropertyEditAudit(t *testing.T) {
	for _, prop := range styleProps() {
		t.Run(prop.name, func(t *testing.T) {
			t.Parallel()
			var got strings.Builder
			for _, through := range []string{"valve", "valve::seat", "valve::seat::ring"} {
				for _, place := range stylePlaces() {
					for _, state := range []string{"same", "different", "none"} {
						if state == "none" && place.sole || state == "different" && strings.HasPrefix(place.name, "one statement") {
							continue
						}
						other := map[string]string{"same": prop.same, "different": `fill = "#0000FF"`, "none": ""}[state]
						if state == "different" && prop.name == "fill" {
							other = `line = "#0000FF"`
						}
						first := 1
						if place.name == "shared with a usage" || strings.HasPrefix(place.name, "one statement") {
							// With one usage the two Styles would be about the same node.
							first = 2
						}
						for usages := first; usages <= 2; usages++ {
							fmt.Fprintf(&got, "\n## %s; %s; other states %s; %d usage(s)\n", through, place.name, state, usages)
							stylePropertyCells(t, &got, prop, place, through, other, usages)
						}
					}
				}
			}
			golden := "testdata/style_audit_" + prop.name + ".golden"
			if *updateAudit {
				if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			wantLines := strings.Split(string(want), "\n")
			for i, line := range strings.Split(got.String(), "\n") {
				if i >= len(wantLines) || line != wantLines[i] {
					t.Fatalf("the audit moved at line %d of %s (re-record with -update-layout-audit after adjudicating):\n got %s\nwant %s", i+1, golden, line, wantLines[min(i, len(wantLines)-1)])
				}
			}
			if got.String() != string(want) {
				t.Fatalf("the audit lost lines of %s; re-record with -update-layout-audit after adjudicating", golden)
			}
		})
	}
}

// stylePropertyCells writes one line for each edit of prop on the node placed by place.
func stylePropertyCells(t *testing.T, got *strings.Builder, prop styleProp, place stylePlace, through, other string, usages int) {
	t.Helper()
	defs := func(body string) string { return auditDefs("part def Tank", through, body) }
	usage := fmt.Sprintf("Plant::tank%d::%s", usages, through)
	load := func(src, second string) Model {
		if second == "" {
			return loadContent(t, "model.sysml", src)
		}
		return loadEditableWorkspace(t, "model.sysml", src, map[string]string{"l.sysml": second})
	}
	plainBody, _ := place.model(defs, auditPlant(usages, "Tank"), through, usage, "", "")
	_, _, _, plains := styleDrawn(t, load(usageChainHead+plainBody+"}\n", ""), "P::Tank::"+through, nil)
	body, second := place.model(defs, auditPlant(usages, "Tank"), through, usage, other, prop.own)
	src := usageChainHead + body + "}\n"
	type edit struct {
		name   string
		value  func(string) string
		inline bool
		all    bool
		clear  string
	}
	edits := []edit{
		{name: "remove inline, one", value: prop.remove, inline: true},
		{name: "remove inline, all", value: prop.remove, inline: true, all: true},
		{name: "remove view-body, one", value: prop.remove},
		{name: "remove view-body, all", value: prop.remove, all: true},
		{name: "change inline, one", value: prop.change, inline: true},
		{name: "change inline, all", value: prop.change, inline: true, all: true},
		{name: "change view-body, one", value: prop.change},
		{name: "clearStyle usage inline", clear: ""},
		{name: "clearStyle usage in view", clear: "P::v"},
	}
	for _, e := range edits {
		if e.value == nil && !strings.HasPrefix(e.name, "clearStyle") {
			continue
		}
		m := load(src, second)
		document, ids, before, styles := styleDrawn(t, m, "P::Tank::"+through, plains[0])
		if e.name == edits[0].name {
			fmt.Fprintf(got, "%-26s %s\n", "drawn", strings.Join(before, " "))
		}
		var ops []Operation
		if e.value == nil {
			ops = []Operation{SetStyle("P::"+usage, e.clear, (*semantics.Style)(nil))}
		} else {
			_, rendering, options := drawioModelOf(t, m, "P::v")
			for i, id := range ids {
				was, has := styles[i][prop.key]
				if now := e.value(was); (e.all || i == len(ids)-1) && has && now != was {
					document = drawioMutate(t, document, id, func(c string) string { return styleRekey(c, prop.key, now) })
				}
			}
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, document)
			ops = DrawioOperations(imp, e.inline)
		}
		res, err := Apply(m, ops)
		if err != nil {
			fmt.Fprintf(got, "%-26s REFUSED %s\n", e.name, strings.ReplaceAll(err.Error(), "\n", " "))
			continue
		}
		secondAfter, wrote := second, auditLines(src, string(res.Content))
		for _, o := range res.Others {
			secondAfter, wrote = string(o.Content), wrote+" [l.sysml] "+auditLines(second, string(o.Content))
		}
		if strings.TrimSpace(wrote) == "" {
			fmt.Fprintf(got, "%-26s nothing written\n", e.name)
			continue
		}
		_, _, after, _ := styleDrawn(t, load(string(res.Content), secondAfter), "P::Tank::"+through, plains[0])
		fmt.Fprintf(got, "%-26s %s; %s\n", e.name, strings.Join(after, " "), strings.TrimSpace(wrote))
	}
}
