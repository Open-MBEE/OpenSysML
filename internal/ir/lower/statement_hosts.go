package lower

import "github.com/Open-MBEE/OpenSysML/internal/ir/program"

// statementList names a lowered statement list by its first statement and its length.
type statementList struct {
	first *Statement
	n     int
}

// HostedOrder is the order of stmts, a non-empty list a performance of the node behind id
// runs: its body or a block within it. The flow orders a list once, when first asked.
func (g *ActionGraph) HostedOrder(id program.NodeID, stmts []Statement) *StatementOrder {
	key := statementList{first: &stmts[0], n: len(stmts)}
	if held, ok := g.hosts.Load(key); ok {
		return held.(*StatementOrder)
	}
	order := g.StatementOrderOf(id)
	if order == nil {
		order = g.BodyOrderOf(id, stmts)
	}
	held, _ := g.hosts.LoadOrStore(key, order)
	return held.(*StatementOrder)
}

// HostedOrders is how many statement lists the flow has ordered.
func (g *ActionGraph) HostedOrders() int {
	held := 0
	g.hosts.Range(func(_, _ any) bool {
		held++
		return true
	})
	return held
}

// BehaviorOrder is the order of stmts, a non-empty list a performance of the machine's
// behavior runs: its body or a block within it. The machine orders a list once, when first asked.
func (g *StateGraph) BehaviorOrder(behavior StateBehavior, stmts []Statement) *StatementOrder {
	key := statementList{first: &stmts[0], n: len(stmts)}
	if held, ok := g.behaviorOrders.Load(key); ok {
		return held.(*StatementOrder)
	}
	held, _ := g.behaviorOrders.LoadOrStore(key, behavior.bodyOrder(stmts))
	return held.(*StatementOrder)
}

// BehaviorOrders is how many statement lists the machine has ordered.
func (g *StateGraph) BehaviorOrders() int {
	held := 0
	g.behaviorOrders.Range(func(_, _ any) bool {
		held++
		return true
	})
	return held
}
