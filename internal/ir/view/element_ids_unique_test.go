package view_test

import (
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// TestRenderedElementIDsNameOneDeclaration renders every view under testdata, and every fixture's
// top-level elements in every supported kind, and holds each element id to one declaration.
func TestRenderedElementIDsNameOneDeclaration(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("testdata", "*.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	exists := make(map[string]bool, len(paths))
	for _, path := range paths {
		exists[filepath.Base(path)] = true
	}
	var checked int
	for _, files := range fixtureSets(t, paths, exists) {
		renderer, idx := fixtureRenderer(t, files)
		declared := map[string]*symbols.Symbol{}
		check := func(name, what string, origin view.Origin, id string) {
			t.Helper()
			if id == "" {
				return
			}
			checked++
			var sym *symbols.Symbol
			if scope := idx.DocumentRoot(origin.Doc); scope != nil {
				sym = scope.DeclaredAt(origin.Span)
			}
			if sym == nil {
				t.Errorf("%s: element id %q of %s is of no declaration at %s:%v", name, id, what, origin.Doc, origin.Span)
				return
			}
			other, ok := declared[id]
			if !ok {
				declared[id] = sym
				return
			}
			if other != sym {
				t.Errorf("%s: element id %q of %s at %s:%v also names %s",
					name, id, what, origin.Doc, origin.Span, idx.GetFQN(other))
			}
		}
		checkAll := func(name string, rendering *view.Rendering) {
			t.Helper()
			seen := map[*view.Node]bool{}
			var visit func(nodes []*view.Node)
			visit = func(nodes []*view.Node) {
				for _, node := range nodes {
					if node == nil || seen[node] {
						continue
					}
					seen[node] = true
					check(name, "node "+node.Name, node.Origin, node.ElementID)
					for _, port := range node.Ports {
						check(name, "port "+port.Name, port.Origin, port.ElementID)
					}
					for _, compartment := range node.Compartments {
						visit(compartment.Rows)
					}
					visit(node.Children)
				}
			}
			visit(rendering.Roots)
			for _, edge := range rendering.Edges {
				check(name, "edge", edge.Origin, edge.ElementID)
			}
		}
		for _, file := range files {
			tops := append([]*symbols.Symbol(nil), idx.DocumentRoot(file).AllMembers()...)
			for _, v := range fixtureViews(idx.DocumentRoot(file)) {
				if rendering, err := renderer.Render(v); err == nil {
					checkAll(file+" "+v.Name, rendering)
				}
			}
			for _, kind := range view.Kinds() {
				if !kind.Supported() {
					continue
				}
				if rendering, err := renderer.RenderExposed(tops, kind, "test"); err == nil {
					checkAll(file+" as "+string(kind), rendering)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no rendering under testdata carries an element id")
	}
}
