package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Ports is how much of a part's ports an interconnection or mixed rendering
// draws. The empty Ports is PortsMinimal.
type Ports string

const (
	// PortsMinimal draws the ports a connector of the view ends at and no
	// other, each a small square on its part's border named beside it, so a
	// crowded diagram shows what it connects and nothing more. The default.
	PortsMinimal Ports = "minimal"
	// PortsFull draws every port a part has, labelled `name : Type`.
	PortsFull Ports = "full"
)

// PortsChoices are the port displays a rendering can be asked for, the
// default first.
func PortsChoices() []Ports { return []Ports{PortsMinimal, PortsFull} }

// ParsePorts reports the display name names, and whether it names one. The
// empty name is the default, PortsMinimal.
func ParsePorts(name string) (Ports, bool) {
	if name == "" {
		return PortsMinimal, true
	}
	for _, ports := range PortsChoices() {
		if string(ports) == name {
			return ports, true
		}
	}
	return "", false
}

// PortsNames spells the port displays as a list, for help and error text.
func PortsNames() string {
	names := make([]string, 0, len(PortsChoices()))
	for _, ports := range PortsChoices() {
		names = append(names, string(ports))
	}
	return strings.Join(names, ", ")
}

// ErrUnknownPorts is a port display name that names none. UnknownPortsError
// wraps it.
var ErrUnknownPorts = errors.New("unknown port display")

// UnknownPortsError is a port display asked for by a name none has; it names
// the displays there are.
type UnknownPortsError struct {
	Name string
}

func (e *UnknownPortsError) Error() string {
	return fmt.Sprintf("unknown port display %q; the displays are %s", e.Name, PortsNames())
}

func (e *UnknownPortsError) Unwrap() error { return ErrUnknownPorts }

// check is the UnknownPortsError of a display no registry entry has; the
// empty display and every registered one pass.
func (p Ports) check() error {
	if _, ok := ParsePorts(string(p)); !ok {
		return &UnknownPortsError{Name: string(p)}
	}
	return nil
}

// SupportsPorts reports whether a rendering of the kind draws a part's ports,
// which the Ports display chooses among: interconnection and mixed renderings.
func (k Kind) SupportsPorts() bool { return k == KindInterconnection || k == KindMixed }

// portView is the ports a form draws of each node under a Ports display, and
// how it names them: every port, labelled `name : Type`, under PortsFull and
// for a kind the display does not apply to — the zero portView — and under
// PortsMinimal those an edge ends at or the view exposes, named alone.
type portView struct {
	// interconnection reports whether the rendering draws interconnection
	// ports, which text and Mermaid write; action reports an action rendering,
	// whose pins text writes under their nodes.
	interconnection bool
	action          bool
	// tree reports a tree rendering, whose pins are the parameters of its
	// calculations, actions and constraints, written direction first.
	tree bool
	// sequence reports a sequence rendering, whose ports are the ones on a
	// lifeline's border that a message ends at.
	sequence bool
	mixed    bool
	minimal  bool
	// typings reports a rendering that shows typings.
	typings   bool
	connected map[string]bool
}

// portView is the ports the rendering draws under display, the minimal
// display following the rendering's edges.
func (r *Rendering) portView(display Ports) portView { return r.portViewOver(display, r.Edges) }

// portViewOver is the ports the rendering draws under display when a form
// draws edges alone of the rendering's: the minimal display follows those, so
// no pin stands for a connector the form leaves out.
func (r *Rendering) portViewOver(display Ports, edges []Edge) portView {
	v := portView{interconnection: r.Kind == KindInterconnection || r.Kind == KindMixed, action: r.Kind == KindAction,
		tree: r.Kind == KindTree, sequence: r.Kind == KindSequence, mixed: r.Kind == KindMixed, minimal: display != PortsFull && r.Kind.SupportsPorts(),
		typings: r.Shown.Has(ElementTypings)}
	if !v.minimal {
		return v
	}
	v.connected = map[string]bool{}
	for _, edge := range edges {
		if edge.FromPort != "" {
			v.connected[edge.FromPort] = true
		}
		if edge.ToPort != "" {
			v.connected[edge.ToPort] = true
		}
	}
	return v
}

// of is the ports of node the form draws, in the node's order.
func (v portView) of(node *Node) []Port {
	if !v.minimal {
		return node.Ports
	}
	var drawn []Port
	for _, port := range node.Ports {
		// Action pins are parameters, not connector ends: minimal mixed views keep them.
		if port.Exposed || port.Kind != "" || v.connected[port.ID] || v.mixed && port.Direction != PortUndirected {
			drawn = append(drawn, port)
		}
	}
	return drawn
}

func (v portView) interconnectionPort(port Port) bool {
	return v.interconnection && (!v.mixed || port.Direction == PortUndirected)
}

// pinLabel is the text a drawn pin is named by: `name : Type` under full, and under
// minimal for a port its node declares where the rendering shows typings, as the port
// drawn as a node of its own is named; the name alone otherwise.
func (v portView) pinLabel(port Port) string {
	if !v.minimal || port.NameSynthesized || v.typings && port.Kind != "" {
		return port.label()
	}
	return port.displayName()
}

// undrawnPins names the pins of an action rendering a form leaves undrawn, as
// `node.pin` in node then pin order, drawn saying which it draws.
func (r *Rendering) undrawnPins(drawn func(node *Node, port Port) bool) []string {
	var names []string
	var walk func(*Node)
	walk = func(node *Node) {
		for _, port := range node.Ports {
			if !drawn(node, port) {
				names = append(names, nodeLabel(node, node.Name)+"."+port.Name)
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range r.Roots {
		walk(root)
	}
	return names
}

// listedPin lists, in an action or mixed rendering, the parameter pins a form
// does not draw in their node's `parameters` compartment; drawn says which it draws.
func (r *Rendering) listedPin(drawn func(node *Node, port Port) bool) func(node *Node, port Port) bool {
	if r.Kind != KindAction && r.Kind != KindMixed {
		return nil
	}
	return func(node *Node, port Port) bool { return port.Parameter && !drawn(node, port) }
}

// drawsPort reports whether port is among the ports a form draws on a node.
func drawsPort(ports []Port, port Port) bool {
	return slices.ContainsFunc(ports, func(drawn Port) bool { return drawn.ID == port.ID })
}

// pinArrow is the direction glyph the notation sets inside a parameter pin
// (§8.2.3.17 pdh, pdv): an arrow into the node for an input, out of it for an
// output, both ways for an inout, pointing along the side the pin sits on. A
// port with no direction of its own carries none.
func pinArrow(direction PortDirection, side boundarySide) string {
	switch direction {
	case PortInOut:
		if side.across() {
			return "↕"
		}
		return "↔"
	case PortIn:
		return map[boundarySide]string{leftSide: "→", rightSide: "←", topSide: "↓", bottomSide: "↑"}[side]
	case PortOut:
		return map[boundarySide]string{leftSide: "←", rightSide: "→", topSide: "↑", bottomSide: "↓"}[side]
	}
	return ""
}
