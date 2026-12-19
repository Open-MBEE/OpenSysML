//go:build !sysml_lsp_core

package lsp

import "testing"

// A Layout binding only collapsed reaches the client as a collapsed node with
// no place, so the panel folds it and lays it out itself.
func TestRenderFoldOnlyLayoutCarriesCollapsedWithoutAPlace(t *testing.T) {
	t.Parallel()
	const src = `package Kit {
	part def Widget {
		part cog : Cog {
			part tooth;
		}
	}
	part def Cog;
}

package KitViews {
	private import Views::*;
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;

	view folded : InterconnectionView {
		expose Kit::Widget;
		metadata Layout about Kit::Widget::cog { collapsed = true; }
	}
}
`
	s, docURI := renderServer(t, "kit.sysml", src)
	out := render(t, s, docURI, "KitViews::folded")
	var cog *RenderNode
	for i := range out.Nodes {
		switch out.Nodes[i].Name {
		case "cog":
			cog = &out.Nodes[i]
		case "tooth":
			t.Errorf("tooth is drawn under the collapsed cog")
		}
	}
	if cog == nil {
		t.Fatalf("cog is not drawn; nodes: %+v", out.Nodes)
	}
	if !cog.Collapsed || cog.X != nil || cog.Y != nil || cog.Width != nil || cog.Height != nil {
		t.Errorf("cog = %+v, want collapsed with no x, y, width or height", *cog)
	}
}

// A usage with no Layout beside one a view places reaches the client without a place and with
// no notice: the panel lays it out itself, where the forms keeping stated places leave it undrawn.
func TestRenderUnplacedUsageBesideAPlacedOneIsDrawnWithoutAPlace(t *testing.T) {
	t.Parallel()
	const src = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Tank { part valve; }
	part def Plant { part tank1 : Tank; part tank2 : Tank; }
	view v : GeneralView { expose Plant::**;
		metadata Layout about Plant::tank1::valve { x = 100; y = 200; }
	}
}
`
	s, docURI := renderServer(t, "plant.sysml", src)
	out := render(t, s, docURI, "P::v")
	placed, unplaced := 0, 0
	for i := range out.Nodes {
		switch node := &out.Nodes[i]; {
		case node.Name != "valve":
		case node.X != nil:
			placed++
		default:
			unplaced++
		}
	}
	if placed != 1 || unplaced != 1 || len(out.Notices) != 0 {
		t.Errorf("valves placed %d, unplaced %d, notices %v; want one of each and no notice", placed, unplaced, out.Notices)
	}
}
