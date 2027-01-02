package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// IsTerminate reports whether ref names a terminate action of the graph.
func (g *StateGraph) IsTerminate(ref program.VertexRef) bool {
	return ref.Kind == program.VertexTerminate && g.terminateAt(int(ref.Index)-1) != nil
}

// TerminateName is the name of the terminate action ref names, empty for any other vertex.
func (g *StateGraph) TerminateName(ref program.VertexRef) string {
	if !g.IsTerminate(ref) {
		return ""
	}
	name, _ := ast.EffectiveName(g.terminateAt(int(ref.Index) - 1))
	return name
}
