package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

type memberCycleNode struct {
	index, low   int
	open, cyclic bool
}

type memberCycles struct {
	nodes map[*symbols.Symbol]*memberCycleNode
	stack []*symbols.Symbol
}

func (c *memberCycles) cyclic(sem *semantics.Model, sym *symbols.Symbol) bool {
	if node := c.nodes[sym]; node != nil {
		return node.cyclic
	}
	if c.nodes == nil {
		c.nodes = map[*symbols.Symbol]*memberCycleNode{}
	}
	return c.visit(sem, sym).cyclic
}

// visit finds the strongly connected component of each member-source declaration.
func (c *memberCycles) visit(sem *semantics.Model, sym *symbols.Symbol) *memberCycleNode {
	index := len(c.nodes)
	node := &memberCycleNode{index: index, low: index, open: true}
	c.nodes[sym] = node
	bottom := len(c.stack)
	c.stack = append(c.stack, sym)
	edge := func(target *symbols.Symbol) {
		if target == nil {
			return
		}
		if target == sym {
			node.cyclic = true
		}
		if next := c.nodes[target]; next == nil {
			node.low = min(node.low, c.visit(sem, target).low)
		} else if next.open {
			node.low = min(node.low, next.index)
		}
	}
	for _, general := range sem.DirectSupertypes(sym) {
		edge(general)
	}
	edge(sem.ReferencedFeature(sym))
	if node.low == node.index {
		cyclic := len(c.stack)-bottom > 1 || node.cyclic
		for _, member := range c.stack[bottom:] {
			c.nodes[member].open, c.nodes[member].cyclic = false, cyclic
		}
		c.stack = c.stack[:bottom]
	}
	return node
}
