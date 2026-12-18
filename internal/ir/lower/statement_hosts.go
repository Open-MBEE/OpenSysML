package lower

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// statementList names a lowered statement list by its first statement and its length.
type statementList struct {
	first *Statement
	n     int
}

// hostedOrders are the orders of the statement lists one node's performance runs: its
// body's and those of the blocks, branches and loops within it.
type hostedOrders struct {
	once  sync.Once
	mu    sync.Mutex
	lists map[statementList]*StatementOrder
	// unforeseen reports a list asked for that the walk of the body did not reach.
	unforeseen bool
}

// hostTable holds a flow's hostedOrders by the node performing.
type hostTable struct {
	mu     sync.Mutex
	byNode map[ast.Node]*hostedOrders
}

// HostedOrder is the order of stmts, a non-empty list a performance of node in the flow
// runs: its body or a block within it. A node's lists are ordered once, on the first asked.
func (g *ActionGraph) HostedOrder(node ast.Node, stmts []Statement) *StatementOrder {
	host := g.hostedBy(node)
	host.once.Do(func() {
		host.lists = make(map[statementList]*StatementOrder)
		id, _ := g.NodeIDOf(node)
		g.eachHostedList(g.BodyOf(id), func(list []Statement) {
			key := statementList{first: &list[0], n: len(list)}
			if _, ordered := host.lists[key]; !ordered {
				host.lists[key] = g.orderUnder(node, list)
			}
		})
	})
	key := statementList{first: &stmts[0], n: len(stmts)}
	host.mu.Lock()
	defer host.mu.Unlock()
	order, ordered := host.lists[key]
	if !ordered {
		order, host.unforeseen = g.orderUnder(node, stmts), true
		host.lists[key] = order
	}
	return order
}

// OrdersForeseen reports whether every list HostedOrder was asked for was one the
// walk of its node's body had reached.
func (g *ActionGraph) OrdersForeseen() bool {
	g.hosts.mu.Lock()
	defer g.hosts.mu.Unlock()
	for _, host := range g.hosts.byNode {
		host.mu.Lock()
		unforeseen := host.unforeseen
		host.mu.Unlock()
		if unforeseen {
			return false
		}
	}
	return true
}

func (g *ActionGraph) hostedBy(node ast.Node) *hostedOrders {
	g.hosts.mu.Lock()
	defer g.hosts.mu.Unlock()
	host := g.hosts.byNode[node]
	if host == nil {
		if g.hosts.byNode == nil {
			g.hosts.byNode = make(map[ast.Node]*hostedOrders)
		}
		host = &hostedOrders{}
		g.hosts.byNode[node] = host
	}
	return host
}

// orderUnder is the order of stmts run by a performance of node: the one a
// calculation or constraint flow states for the node, else the one its statements' footprints give.
func (g *ActionGraph) orderUnder(node ast.Node, stmts []Statement) *StatementOrder {
	if id, ok := g.NodeIDOf(node); ok {
		if order := g.StatementOrderOf(id); order != nil {
			return order
		}
	}
	return BodyStatementOrder(g, node, stmts)
}

// eachHostedList visits stmts and every non-empty list under it that the performance
// running stmts runs itself: a block's, a branch's, a loop body's, and the statement
// runs of a block whose flow states no succession.
func (g *ActionGraph) eachHostedList(stmts []Statement, visit func([]Statement)) {
	if len(stmts) == 0 {
		return
	}
	visit(stmts)
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case Block:
			g.eachHostedBlock(s, visit)
		case If:
			g.eachHostedBlock(s.Then, visit)
			if s.Else != nil {
				g.eachHostedBlock(*s.Else, visit)
			}
		case Loop:
			g.eachHostedBlock(s.Body, visit)
		}
	}
}

func (g *ActionGraph) eachHostedBlock(block Block, visit func([]Statement)) {
	if block.Graph == nil {
		g.eachHostedList(block.Statements, visit)
		return
	}
	if block.Stated {
		return
	}
	for _, id := range block.Graph.NodeIDs() {
		if _, performed := block.Graph.DeclOf(id).(*ast.Usage); !performed || block.Graph.StatementRun(id) {
			g.eachHostedList(block.Graph.BodyOf(id), visit)
		}
	}
}
