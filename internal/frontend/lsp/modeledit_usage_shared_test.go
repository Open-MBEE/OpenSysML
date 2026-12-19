//go:build !sysml_lsp_core

package lsp

import (
	"strings"
	"testing"
)

// A Layout a view states about one member through two usages places a node under each: a drag
// of one in the panel names the member through that usage and splits its own out, so the other
// usage's node keeps the Layout it had.
func TestApplyModelEditSetLayoutThroughOneUsageOfAStatementAboutTwo(t *testing.T) {
	const src = `package UsageQA {
 private import StandardViewDefinitions::*;
 private import DiagramLayout::*;
 part def Tank { part valve; }
 part def Plant { part tank1 : Tank; part tank2 : Tank; }
 view usages : InterconnectionView {
  expose Plant::**;
  metadata Layout about Plant::tank1::valve, Plant::tank2::valve { x = 185; y = 112; }
 }
}
`
	valves := func(r *RenderResult) map[string]RenderNode {
		tanks, out := map[string]string{}, map[string]RenderNode{}
		for _, n := range r.Nodes {
			tanks[n.ID] = n.Name
		}
		for _, n := range r.Nodes {
			if n.Name == "valve" {
				out[tanks[n.Parent]] = n
			}
		}
		return out
	}
	s, docURI := renderServer(t, "usage.sysml", src)
	drawn := render(t, s, docURI, "UsageQA::usages")
	valve := valves(drawn)["tank1"]
	if valve.PlacedAs == nil || valve.PlacedAs.Target != "UsageQA::Plant::tank1::valve" {
		t.Fatalf("tank1's valve is placed as %+v, want through UsageQA::Plant::tank1", valve.PlacedAs)
	}
	out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(valve, "UsageQA::usages", 50))
	applied, again := redraw(t, s, docURI, src, out, 2, "UsageQA::usages")
	if kept := "metadata Layout about Plant::tank2::valve { x = 185; y = 112; }"; !strings.Contains(applied, kept) {
		t.Errorf("want %q kept in:\n%s", kept, applied)
	}
	if got := valves(again); placedX(got["tank1"]) != 50 || placedX(got["tank2"]) != 185 {
		t.Errorf("the valves are at x = %v and %v, want tank1's at 50 and tank2's kept at 185", placedX(got["tank1"]), placedX(got["tank2"]))
	}
}
