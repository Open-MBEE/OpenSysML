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
		order = keptBodyStatementOrder(g, g.Provenance.Node(id), stmts)
	}
	held, _ := g.hosts.LoadOrStore(key, order)
	return held.(*StatementOrder)
}

// InPlaceOrder is the order of stmts, a non-empty list of the node behind id that a node of
// host runs in place (flowNodeStatementOrder). The flow orders a list once, when first asked.
func (g *ActionGraph) InPlaceOrder(id program.NodeID, host *ActionGraph, stmts []Statement) *StatementOrder {
	key := statementList{first: &stmts[0], n: len(stmts)}
	if held, ok := g.inPlace.Load(key); ok {
		return held.(*StatementOrder)
	}
	held, _ := g.inPlace.LoadOrStore(key, flowNodeStatementOrder(g, id, host, stmts))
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

// InPlaceOrders is how many statement lists run in place the flow has ordered.
func (g *ActionGraph) InPlaceOrders() int {
	held := 0
	g.inPlace.Range(func(_, _ any) bool {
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
	held, _ := g.behaviorOrders.LoadOrStore(key, behavior.bodyOrder(g, stmts))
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
