package runtime

import "github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

// FiredNodes resolves a fired transition to the declarations the graph keeps for it:
// its own, the vertices it left and reached, and an entry transition's body (nil for the machine's).
func (e *StateExecutor) FiredNodes(f FiredTransition) (decl, source, target, owner ast.Node) {
	if f.Entry.IsZero() {
		if trans := e.transDecl(f.Transition); trans != nil {
			decl = trans.Declared()
		}
		return decl, e.vertexDecl(f.Source), e.vertexDecl(f.Target), nil
	}
	entries := e.graph.EntryTransitionsOf(f.Entry.Owner)
	switch {
	case f.Entry.Region != 0:
		owner = e.graph.RegionDecl(f.Entry.Region)
		entries = e.graph.RegionEntryTransitions(f.Entry.Region)
	case f.Entry.Owner != 0:
		owner = e.graph.StateOf(f.Entry.Owner)
	}
	if i := f.Entry.Index - 1; i >= 0 && i < len(entries) {
		decl = entries[i].Declared()
	}
	return decl, nil, e.vertexDecl(f.Target), owner
}
