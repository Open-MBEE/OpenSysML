package lower

import "slices"

// PerformedPinBindings lowers the bindings an object writes through the feature it
// performs graph as (`bind run.measure.report = theReport;`, prefix [run]) to pin
// bindings of graph's nodes, as the same bindings written in the action's body lower.
// Scope stays the object's, so the other end resolves where it was written; exprs holds
// every other end, an end at a node's pin among them.
func PerformedPinBindings(graph *ActionGraph, prefix []string, bindings []Binding, exprs *ExprTable) ([]PinBinding, error) {
	nodes := nodesNamed(graph.decls())
	var out []PinBinding
	for _, binding := range bindings {
		for i, end := range binding.Ends {
			segments, ok := throughPrefix(endSegments(end.expr), prefix)
			if !ok || len(segments) < 2 {
				continue
			}
			node, path, pin, err := pinPathOf(graph, nodes, end.expr, segments)
			if err != nil {
				return nil, err
			}
			if node == nil {
				continue
			}
			other := binding.Ends[1-i].expr
			pinBinding := PinBinding{
				node: node, path: path, Pin: pin, other: other, Scope: binding.Scope, Origin: binding.Origin, Sym: binding.Sym, Name: binding.Name, DeclaredName: declaredName(binding.decl),
			}
			if otherSegments, ok := throughPrefix(endSegments(other), prefix); ok && len(otherSegments) >= 2 {
				pinBinding.otherNode, pinBinding.otherPath, pinBinding.OtherPin, err = pinPathOf(graph, nodes, other, otherSegments)
				if err != nil {
					return nil, err
				}
			}
			if pinBinding.otherNode == nil {
				if chain, feature, ok := assignTarget(other); ok {
					pinBinding.OtherChain, pinBinding.OtherFeature = chain, feature
				}
			}
			out = append(out, graph.withBindingIDs(withBindingExprs(pinBinding, exprs, exprs)))
		}
	}
	return out, nil
}

// throughPrefix returns the segments of an end past prefix, ok when the end
// walks through every name of prefix in order.
func throughPrefix(segments, prefix []string) ([]string, bool) {
	if len(prefix) == 0 || len(segments) <= len(prefix) || !slices.Equal(segments[:len(prefix)], prefix) {
		return nil, false
	}
	return segments[len(prefix):], true
}
