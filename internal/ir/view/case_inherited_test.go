package view

import (
	"reflect"
	"strings"
	"testing"
)

// A Layout naming a role as one case's places that case's node and those of the cases
// specializing it, the nearest general's winning: never a general's or a sibling's.
func TestCaseInheritedRolePlacementPerCase(t *testing.T) {
	unplaced := map[string]float64{}
	tests := []struct {
		name, role string
		layouts    []string
		want       map[string]float64
	}{
		{"none", "driver", nil, unplaced},
		{"the declaring case's places every case's", "driver", []string{"Base::driver 1"},
			map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 1}},
		{"an inheriting case's places its own and its specializations'", "driver", []string{"Trip::driver 10"},
			map[string]float64{"Trip": 10, "Leaf": 10}},
		{"an inheriting case's stated first leaves the declaring case's", "driver", []string{"Trip::driver 10", "Base::driver 1"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}},
		{"the declaring case's stated first", "driver", []string{"Base::driver 1", "Trip::driver 10"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}},
		{"the nearest general's wins", "driver", []string{"Base::driver 1", "Leaf::driver 30", "Trip::driver 10"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 30}},
		{"a leaf's places it alone", "driver", []string{"Leaf::driver 30"}, map[string]float64{"Leaf": 30}},
		{"a sibling's places it alone", "driver", []string{"Commute::driver 20", "Trip::driver 10"},
			map[string]float64{"Trip": 10, "Commute": 20, "Leaf": 10}},
		{"a quoted name, the declaring case's", "'test driver'", []string{"Base::'test driver' 1"},
			map[string]float64{"Base": 1, "Trip": 1, "Commute": 1, "Leaf": 1}},
		{"a quoted name, an inheriting case's", "'test driver'", []string{"Trip::'test driver' 10"},
			map[string]float64{"Trip": 10, "Leaf": 10}},
		{"a quoted name, an inheriting case's stated first", "'test driver'", []string{"Trip::'test driver' 10", "Base::'test driver' 1"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}},
		{"a subject, as an actor", "s", []string{"Trip::s 10", "Base::s 1"},
			map[string]float64{"Base": 1, "Trip": 10, "Commute": 1, "Leaf": 10}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var layouts strings.Builder
			for _, layout := range tt.layouts {
				cut := strings.LastIndex(layout, " ")
				about, x := layout[:cut], layout[cut+1:]
				layouts.WriteString("metadata Layout about " + about + " { x = " + x + "; y = " + x + "; }\n")
			}
			src := `package Trips {
    private import DiagramLayout::*;
    private import OpenSysMLRenderings::*;
    use case def Base {
        subject s;
        actor driver;
        actor 'test driver';
    }
    use case def Trip :> Base;
    use case def Commute :> Base;
    use case def Leaf :> Trip;
    view trips : CaseView {
        expose Base; expose Trip; expose Commute; expose Leaf;
        ` + layouts.String() + `
    }
}
`
			rendering, _, _ := renderModel(t, []string{"trips.sysml"}, []string{src}, "Trips::trips", "Trips::Base")
			if len(rendering.Notices) != 0 {
				t.Errorf("notices = %v, want none", rendering.Notices)
			}
			if got := caseRolePlacements(rendering, tt.role); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("x of %s per case = %v, want %v", tt.role, got, tt.want)
			}
		})
	}
}

// caseRolePlacements is the x of each placed node named role, by the case its edge joins it to.
func caseRolePlacements(rendering *Rendering, role string) map[string]float64 {
	cases, placed := map[string]string{}, map[string]float64{}
	for _, node := range rendering.Roots {
		if name, ok := strings.CutPrefix(node.Name, "Trips::"); ok {
			cases[node.ID] = name
		}
	}
	for _, node := range rendering.Roots {
		if node.Name != role || node.Geometry == nil {
			continue
		}
		for _, edge := range rendering.Edges {
			if owner, ok := cases[edge.To]; ok && edge.From == node.ID {
				placed[owner] = node.Geometry.X
			} else if owner, ok := cases[edge.From]; ok && edge.To == node.ID {
				placed[owner] = node.Geometry.X
			}
		}
	}
	return placed
}

// A Style naming a role as one case's colors that case's edge to the role as it does its
// node, and those of the cases specializing it: never the declaring case's or a sibling's.
func TestCaseInheritedRoleEdgeStylePerCase(t *testing.T) {
	src := `package Trips {
    private import DiagramLayout::*;
    private import OpenSysMLRenderings::*;
    use case def Base {
        actor driver;
    }
    use case def Trip :> Base;
    use case def Commute :> Base;
    use case def Leaf :> Trip;
    view trips : CaseView {
        expose Base; expose Trip; expose Commute; expose Leaf;
        metadata Style about Trip::driver { line = "#FF0000"; }
    }
}
`
	rendering, _, _ := renderModel(t, []string{"trips.sysml"}, []string{src}, "Trips::trips", "Trips::Base")
	cases, nodes, edges := map[string]string{}, map[string]string{}, map[string]string{}
	for _, node := range rendering.Roots {
		if name, ok := strings.CutPrefix(node.Name, "Trips::"); ok {
			cases[node.ID] = name
		}
	}
	line := func(style *Style) string {
		if style == nil {
			return ""
		}
		return style.Line
	}
	for _, edge := range rendering.Edges {
		role, owner := edge.From, cases[edge.To]
		if owner == "" {
			role, owner = edge.To, cases[edge.From]
		}
		edges[owner] = line(edge.Style)
		for _, node := range rendering.Roots {
			if node.ID == role {
				nodes[owner] = line(node.Style)
			}
		}
	}
	want := map[string]string{"Base": "", "Trip": "#FF0000", "Commute": "", "Leaf": "#FF0000"}
	if !reflect.DeepEqual(nodes, want) {
		t.Errorf("line of driver's node per case = %v, want %v", nodes, want)
	}
	if !reflect.DeepEqual(edges, want) {
		t.Errorf("line of driver's edge per case = %v, want %v", edges, want)
	}
}
