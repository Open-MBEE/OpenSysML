//go:build !sysml_lsp_core

package lsp

import (
	"maps"
	"strings"
	"testing"
)

// A drag of a state or step a behavior inherits moves the node dragged, whichever Layout places
// it: the one naming it as that behavior's is written, never the declaring behavior's beside it.
func TestApplyModelEditSetLayoutOfAnInheritedStatePerMachine(t *testing.T) {
	tests := []struct {
		name       string
		layouts    []string
		drag       string
		written    string
		layoutsNow int
		want       map[string]float64
	}{
		{"unplaced, the declaring machine's", nil, "Base", "about Machines::Base::idle { x = 50; y = 5; }", 1, map[string]float64{"Base": 50, "Sub": 50}},
		{"unplaced, an inheriting machine's", nil, "Sub", "about Machines::Sub::idle { x = 50; y = 5; }", 1, map[string]float64{"Sub": 50}},
		{"an inheriting machine's under its own Layout", []string{"Sub::idle 10", "Base::idle 1"}, "Sub",
			"about Sub::idle { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Sub": 50}},
		{"an inheriting machine's under its own Layout, stated last", []string{"Base::idle 1", "Sub::idle 10"}, "Sub",
			"about Sub::idle { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Sub": 50}},
		{"an inheriting machine's under the declaring machine's Layout", []string{"Base::idle 1"}, "Sub",
			"about Machines::Sub::idle { x = 50; y = 5; }", 2, map[string]float64{"Base": 1, "Sub": 50}},
		{"the declaring machine's beside an inheriting machine's Layout", []string{"Sub::idle 10", "Base::idle 1"}, "Base",
			"about Base::idle { x = 50; y = 5; }", 2, map[string]float64{"Base": 50, "Sub": 10}},
	}
	kinds := []struct{ kind, body, view string }{
		{"state", "state def Base {\n\t\tstate idle;\n\t\tstate busy;\n\t\ttransition idle then busy;\n\t}\n\tstate def Sub :> Base;\n", "StateTransitionView"},
		{"action", "action def Base {\n\t\taction idle;\n\t\taction busy;\n\t\tfirst idle then busy;\n\t}\n\taction def Sub :> Base;\n", "ActionFlowView"},
	}
	for _, kind := range kinds {
		for _, tt := range tests {
			t.Run(kind.kind+", "+tt.name, func(t *testing.T) {
				var stated strings.Builder
				for _, layout := range tt.layouts {
					cut := strings.LastIndex(layout, " ")
					stated.WriteString("\t\tmetadata DiagramLayout::Layout about " + layout[:cut] + " { x = " + layout[cut+1:] + "; y = 5; }\n")
				}
				src := "package Machines {\n\tprivate import StandardViewDefinitions::*;\n\t" + kind.body +
					"\tview machines : " + kind.view + " {\n\t\texpose Base; expose Sub;\n" + stated.String() + "\t}\n}\n"
				s, docURI := renderServer(t, "machines.sysml", src)
				drawn := render(t, s, docURI, "Machines::machines")
				if drawn.Kind != kind.kind {
					t.Fatalf("rendering kind = %q, want %s", drawn.Kind, kind.kind)
				}
				node, ok := machineStates(drawn, "idle")[tt.drag]
				if !ok {
					t.Fatalf("no idle drawn for %s in %+v", tt.drag, drawn.Nodes)
				}
				out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(node, drawn.View, 50))
				applied, redrawn := redraw(t, s, docURI, src, out, 2, drawn.View)
				if !strings.Contains(applied, tt.written) || strings.Count(applied, "Layout about") != tt.layoutsNow {
					t.Errorf("want %d Layouts, one %q, in:\n%s", tt.layoutsNow, tt.written, applied)
				}
				got := map[string]float64{}
				for owner, n := range machineStates(redrawn, "idle") {
					if n.X != nil {
						got[owner] = *n.X
					}
				}
				if !maps.Equal(got, tt.want) {
					t.Errorf("x of idle per machine after the drag = %v, want %v", got, tt.want)
				}
			})
		}
	}
}

// In no view a drag of an inherited state or step is stated in the inheriting behavior's own
// body, so the declaring behavior's node stays, and the declaring behavior's drag stays inline.
func TestApplyModelEditInNoViewOfAnInheritedStatePerMachine(t *testing.T) {
	kinds := map[string]string{
		"state":  "state def Base {\n\t\tstate idle;\n\t\tstate busy;\n\t\ttransition idle then busy;\n\t}\n\tstate def Sub :> Base;\n",
		"action": "action def Base {\n\t\taction idle;\n\t\taction busy;\n\t\tfirst idle then busy;\n\t}\n\taction def Sub :> Base;\n",
	}
	tests := []struct {
		drag, written string
		want          map[string]bool
	}{
		{"Base", " idle {\n\t\t\t@DiagramLayout::Layout { x = 50; y = 5; }", map[string]bool{"Base": true, "Sub": true}},
		{"Sub", " def Sub :> Base {\n\t\tmetadata DiagramLayout::Layout about idle { x = 50; y = 5; }", map[string]bool{"Base": false, "Sub": true}},
	}
	for kind, body := range kinds {
		for _, tt := range tests {
			t.Run(kind+" through "+tt.drag, func(t *testing.T) {
				src := "package Machines {\n\t" + body + "}\n"
				s, docURI := renderServer(t, "machines.sysml", src)
				pseudo := func(machine string) string { return "#" + kind + ":Machines::" + machine }
				drawn := render(t, s, docURI, pseudo(tt.drag))
				var node RenderNode
				for _, n := range drawn.Nodes {
					if n.Name == "idle" {
						node = n
					}
				}
				out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(node, "", 50))
				applied, _ := redraw(t, s, docURI, src, out, 2, pseudo(tt.drag))
				if !strings.Contains(applied, kind+tt.written) {
					t.Errorf("want %q in:\n%s", kind+tt.written, applied)
				}
				if diags := publishedDiagnostics(t, "machines.sysml", applied); len(diags) != 0 {
					t.Errorf("diagnostics after the edit = %v, want none", diags)
				}
				for machine, moved := range tt.want {
					for _, n := range render(t, s, docURI, pseudo(machine)).Nodes {
						if n.Name == "idle" && (n.X != nil && *n.X == 50) != moved {
							t.Errorf("idle of %s follows the drag = %v, want %v", machine, !moved, moved)
						}
					}
				}
			})
		}
	}
}

// machineStates are the nodes named state of a state rendering, by the machine holding each.
func machineStates(r *RenderResult, state string) map[string]RenderNode {
	machines, states := map[string]string{}, map[string]RenderNode{}
	for _, n := range r.Nodes {
		if n.Parent == "" {
			machines[n.ID] = strings.TrimPrefix(n.Name, "Machines::")
		}
	}
	for _, n := range r.Nodes {
		if n.Name == state {
			states[machines[n.Parent]] = n
		}
	}
	return states
}
