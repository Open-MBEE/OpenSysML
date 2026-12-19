package symbols

import "github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

// ChainingFeature is the feature a relationship's chain target (`:>> a.b`)
// denotes as a whole: the implicit chaining feature of KerML 8.3.3.3.9, which
// the relationship object targets and owns. The symbol that carries it is
// synthesized by the reflective layer and is never registered in a scope or
// index.
type ChainingFeature struct {
	Relationship *Symbol               // the relationship object whose target it is
	Node         *ast.FeatureChainExpr // the chain written; nil when the owner is recorded
	// Flow and End stand in for Relationship where the chain is the prefix of a flow's
	// end (`flow a.b.x to c.d.y`), whose FlowEnd and its ReferenceSubsetting have no symbol.
	Flow *Symbol
	End  int
	// Connector stands in for Relationship where the chain is the End-th end's of a recorded
	// connector, whose end has no symbol of its own (`connect a.b to c`, `then b.c;`).
	Connector *Symbol
}
