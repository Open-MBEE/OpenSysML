//go:build !sysml_lsp_core

package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestRenderCarriesTheDirectionAndTheRanks pins what a client lays a ranked
// view out by: the direction its Arrangement states and each ranked node's rank.
func TestRenderCarriesTheDirectionAndTheRanks(t *testing.T) {
	t.Parallel()
	src := `package Kit {
	private import ScalarValues::*;
	metadata def Tier { attribute position : Integer; }
	part sys {
		part late { @Tier { position = 2; } }
		part plain;
		part early { @Tier { position = 1; } }
	}
	view ranked {
		expose sys::**;
		render Views::asInterconnectionDiagram;
		@DiagramLayout::Arrangement { direction = DiagramLayout::Direction::TB; }
		@DiagramLayout::Rank about Tier::position;
	}
	view plain {
		expose sys::**;
		render Views::asInterconnectionDiagram;
	}
}
`
	s, docURI := renderServer(t, "kit.sysml", src)
	out := render(t, s, docURI, "Kit::ranked")
	if out.Direction != "TB" {
		t.Errorf("direction = %q, want TB", out.Direction)
	}
	want := map[string]int{"early": 1, "late": 2, "plain": 0}
	for _, node := range out.Nodes {
		if rank, ok := want[node.Name]; ok {
			if node.Rank != rank {
				t.Errorf("%s has rank %d, want %d", node.Name, node.Rank, rank)
			}
			delete(want, node.Name)
		}
	}
	for name := range want {
		t.Errorf("the rendering has no node named %s", name)
	}
	wire, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"direction":"TB"`, `"rank":1`, `"rank":2`} {
		if !strings.Contains(string(wire), field) {
			t.Errorf("the wire form lacks %s", field)
		}
	}

	unranked, err := json.Marshal(render(t, s, docURI, "Kit::plain"))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"direction"`, `"rank"`} {
		if strings.Contains(string(unranked), field) {
			t.Errorf("a view stating neither carries %s", field)
		}
	}
}
