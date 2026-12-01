package view

import (
	"fmt"
	"slices"
	"testing"
)

// TestRepeatedExpansionFoldKeepsTheUsageALayoutNames folds three usages of one definition's member: a Layout
// about a member nested in one of them keeps that usage's expanded, not the others'.
func TestRepeatedExpansionFoldKeepsTheUsageALayoutNames(t *testing.T) {
	for _, c := range []struct {
		name, defs, about, leaf string
		want                    []bool
	}{
		{"two levels, one usage", "part def Valve { part seat; }", "site::plant2::tank::valve::seat", "seat", []bool{true, true, false}},
		{"two levels, the declaring owner", "part def Valve { part seat; }", "Tank::valve::seat", "seat", []bool{true, true, true}},
		{"three levels, one usage", "part def Seat { part ring; } part def Valve { part seat : Seat; }", "site::plant2::tank::valve::seat::ring", "ring", []bool{true, true, false}},
		{"three levels, a usage of the definition", "part def Seat { part ring; } part def Valve { part seat : Seat; }", "Site::plant3::tank::valve::seat::ring", "ring", []bool{true, false, true}},
	} {
		for _, form := range []string{"asTreeDiagram", "asInterconnectionDiagram"} {
			t.Run(c.name+", "+form, func(t *testing.T) {
				src := fmt.Sprintf(`package P {
				private import Views::*;
				private import DiagramLayout::*;
				%s
				part def Tank { part valve : Valve; }
				part def Plant { part tank : Tank; }
				part def Site { part plant1 : Plant; part plant2 : Plant; part plant3 : Plant; }
				part site : Site;
				view v {
					expose site;
					render %s;
					metadata Layout about %s { x = 10; y = 20; width = 40; height = 30; }
				}
			}`, c.defs, form, c.about)
				r, idx := loadSources(t, []string{"usage.sysml"}, [][]byte{[]byte(src)})
				r.expansionFoldThreshold = 1
				got, err := r.Render(lookup(t, idx, "P::v"))
				if err != nil {
					t.Fatal(err)
				}
				var drawn []bool
				for _, tank := range everyNode(got.Roots) {
					if tank.Type != "Tank" {
						continue
					}
					leaf := slices.IndexFunc(everyNode(tank.Children), func(n *Node) bool { return n.Name == c.leaf })
					drawn = append(drawn, leaf >= 0)
					if leaf >= 0 && c.want[len(drawn)-1] && len(drawn) > 1 && everyNode(tank.Children)[leaf].Geometry == nil {
						t.Errorf("the %s of plant%d lost its Layout", c.leaf, len(drawn))
					}
				}
				if !slices.Equal(drawn, c.want) {
					t.Errorf("the %s is drawn under the plants as %v, want %v", c.leaf, drawn, c.want)
				}
			})
		}
	}
}
