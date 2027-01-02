package runtime

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ErrAmbiguousSubject is returned when more than one object carries the checked
// element, so which one the verdict would be about is a question, not an answer.
var ErrAmbiguousSubject = errors.New("ambiguous subject")

// ErrNotCarried is returned when a case a type owns is run on an object that is
// not of that type and holds none.
var ErrNotCarried = errors.New("object does not carry the case")

// Condition is one boolean check a constraint or requirement states, with the
// scope its expression resolves names in. A condition states either an
// expression or a group, which holds when all of its conditions hold.
type Condition struct {
	// Expr is the condition's expression, nil for a group.
	Expr ast.Node

	// ExprID is Expr in the model's table, lowered in Scope; 0 for a group.
	ExprID program.ExprID

	// Scope is where Expr's names resolve, or the type a Conflict is found on;
	// nil for a group.
	Scope *symbols.Scope

	// Group is the conditions a body states, all of which must hold; nil for a
	// condition stating an expression.
	Group []Condition

	// Steps are the statements the body performs before its Group's conditions
	// are evaluated, as one Boolean function performance; nil for a condition
	// or a group stating none.
	Steps *BodySteps

	// Conflict is a second result expression, stated or inherited (KerML
	// 8.3.4.8); no verdict is reached. Nil otherwise.
	Conflict *semantics.ResultExpressionConflict

	// Negated is the negation the declaration wrote, applied to Expr or to the
	// whole conjunction Group stands for.
	Negated bool

	// Body marks Group as a constraint body judged whole, each condition in its own role, as
	// the check reading it judges a body: under a requirement's its assumptions imply what it
	// requires, under a constraint's they bind no result. `assert not constraint { … }` is
	// such a body negated, so it negates the verdict of the plain form wherever it is read.
	Body bool

	// Required distinguishes a required condition from an assumption: a
	// requirement holds when its assumptions imply its required conditions.
	Required bool

	// Constraints are the named constraint usages stating the condition through
	// their types, outermost first: each one's parameter values mask the
	// enclosing ones', which mask the checked element's. empty reads the latter alone.
	Constraints []*symbols.Symbol

	// Circular is the requirement a `require r` names while r's own conditions
	// are being collected: a reference back into the check, stating nothing evaluable.
	Circular *symbols.Symbol

	// Subrequirement is the requirement usage whose check Group states, its assumptions
	// implying its required conditions (RequirementCheck::result); nil for a body's conjunction.
	Subrequirement *symbols.Symbol

	// Bound is the Subrequirement's feature where a value is bound to it: the container's check ranges
	// over the values the binding yields, Group judged on each (`constraints` holds values). Nil otherwise.
	Bound *EffectiveFeature
}

// BodySteps is the statements one constraint body performs before its
// conditions are evaluated, with the body scope for spans and name resolution.
type BodySteps struct {
	Stmts     []lower.Statement
	Scope     *symbols.Scope
	Node      ast.Node // first statement, for spans
	Order     *lower.StatementOrder
	Footprint lower.Footprint
}

type constraintBodyKey struct {
	node  ast.Node
	scope *symbols.Scope
}

func (ctx *Context) constraintBodySteps(stmts []lower.Statement, members []ast.Node, scope *symbols.Scope, node ast.Node) *BodySteps {
	body := &BodySteps{Scope: scope, Node: node}
	body.Stmts, body.Order = lower.ConstraintBodyWithOrder(scope, members, stmts)
	body.Footprint = lower.ConstraintBodyFootprint(scope, body.Stmts)
	if node == nil {
		return body
	}
	key := constraintBodyKey{node: node, scope: scope}
	if cached, ok := ctx.model.constraintBodies.Load(key); ok {
		return cached.(*BodySteps)
	}
	cached, _ := ctx.model.constraintBodies.LoadOrStore(key, body)
	return cached.(*BodySteps)
}

// Label renders the condition as written, negation and grouping included.
func (c Condition) Label() string { return conditionLabel(c) }

// Owner is the nearest named element declaring the condition (the supertype an
// inherited one came from), or nil; a body-local or anonymous scope is skipped.
func (c Condition) Owner() *symbols.Symbol {
	for s := c.Scope; s != nil; s = s.Parent() {
		if owner := s.Owner(); owner != nil && owner.Named() {
			return owner
		}
	}
	return nil
}

// ConditionsOf returns the conditions sym states, its inherited ones first: the
// same collection, in the same order, that evaluating sym checks. scope stands
// in for sym's own scope when sym declares none.
func (ctx *Context) ConditionsOf(sym *symbols.Symbol, scope *symbols.Scope) []Condition {
	if sym == nil {
		return nil
	}
	if scope == nil {
		scope = sym.OwnerScope
	}
	return ctx.conditionsOf(sym, ctx.chainMembers(sym, scope))
}

// scopedExpr is an expression with the scope its names resolve in.
type scopedExpr struct {
	expr  ast.Node
	scope *symbols.Scope
	decl  *symbols.Symbol // feature the expression was written on
	held  *symbols.Symbol // effective declaration holding the value, decl or one redefining it

	// env is the environment the expression's names resolve in when it is a
	// named constraint's parameter value; nil for a feature read in place.
	env *conditionEnv

	// owner is the element whose feature this is; valued says it states a value, fallback one
	// written with `default`.
	owner            *symbols.Symbol
	valued, fallback bool
	// around is the environment the owner's features are read in, when a nested check masks them.
	around *conditionEnv
}

// conditionEnv is what a condition's names resolve to: the features in scope
// and the values the checked element binds by name (subject, actors).
type conditionEnv struct {
	features map[string]scopedExpr
	bindings frame

	// frames are the behavior run's frames the check reads beneath bindings; empty outside a run.
	frames []frame

	// enclosing marks the environment around a constraint usage, which its
	// arguments read: `in v = v` names the outer v, not the parameter it binds.
	enclosing bool
}

// conditionsOf returns the conditions sym's members state, inherited ones first.
// A member states its condition either directly (`require x < y;`, `assert x < y;`)
// or through the body of an anonymous nested constraint (`require constraint { x < y }`).
func (ctx *Context) conditionsOf(sym *symbols.Symbol, members []scopedMember) []Condition {
	return ctx.appendMemberConditions(nil, sym, members, true, map[*symbols.Symbol]bool{sym: true})
}

// appendMemberConditions appends the conditions sym's members state, leaving out
// an inherited named constraint a closer one shadows or redefines (KerML 7.3.4.5);
// an anonymous one, which no name can redefine, is always inherited.
func (ctx *Context) appendMemberConditions(out []Condition, sym *symbols.Symbol, members []scopedMember,
	required bool, seen map[*symbols.Symbol]bool) []Condition {
	out = ctx.appendResultConflict(out, sym, required)
	var effective map[*symbols.Symbol]bool
	start := len(out)
	hasStatements := false
	for _, member := range members {
		if _, ok := statementKeyword(unwrapBodyMember(member.node)); ok {
			hasStatements = true
			break
		}
	}
	var steps []lower.Statement
	var stepMembers []ast.Node
	var stepScope *symbols.Scope
	var stepNode ast.Node
	for _, member := range members {
		if owner := ctx.conditionOwnerOf(member); owner != nil && owner != sym && owner.Named() {
			if effective == nil {
				effective = ctx.effectiveMembers(sym)
			}
			if !effective[owner] {
				continue
			}
		}
		if hasStatements {
			if stmt, ok := ctx.constraintBodyStep(member.node, member.scope); ok {
				if stepNode == nil {
					stepNode, stepScope = member.node, member.scope
				}
				steps = append(steps, stmt)
				stepMembers = append(stepMembers, member.node)
				continue
			}
		}
		out = ctx.appendConditions(out, member.node, member.scope, required, false, seen)
	}
	if len(steps) > 0 {
		group := append([]Condition(nil), out[start:]...)
		out = append(out[:start], Condition{Group: group, Required: required,
			Steps: ctx.constraintBodySteps(steps, stepMembers, stepScope, stepNode)})
	}
	return out
}

// appendResultConflict appends the marker for a second owned or inherited result
// expression of sym, which no body of the runtime's choosing may stand in for.
func (ctx *Context) appendResultConflict(out []Condition, sym *symbols.Symbol, required bool) []Condition {
	conflict := ctx.model.semantics.ResultExpressionConflict(sym)
	if conflict == nil {
		return out
	}
	scope := sym.Scope
	if scope == nil {
		scope = sym.OwnerScope
	}
	return append(out, Condition{Conflict: conflict, Scope: scope, Required: required})
}

// namedConstraintOf returns the constraint usage a require/assume constraint
// member declares, named or anonymous; nil for any other member.
func (ctx *Context) namedConstraintOf(member scopedMember) *symbols.Symbol {
	if _, ok := ast.OwnedConstraintOf(member.node); !ok {
		return nil
	}
	body := symbols.ConstraintBodyScope(member.scope, member.node)
	if body == nil || body.Owner() == nil || body.Owner().Decl != member.node {
		return nil
	}
	return body.Owner()
}

// conditionOwnerOf returns the usage a member states its conditions through: the
// constraint usage of a require/assume member, an asserted constraint usage, or a
// subrequirement; nil otherwise.
func (ctx *Context) conditionOwnerOf(member scopedMember) *symbols.Symbol {
	if owner := ctx.namedConstraintOf(member); owner != nil {
		return owner
	}
	if usage, ok := unwrapBodyMember(member.node).(*ast.Usage); ok {
		if asserted := assertedConstraintOf(usage, member.scope); asserted != nil {
			return asserted
		}
	}
	return ctx.subrequirementOf(member.node, member.scope)
}

// subrequirementOf returns the subrequirement a requirement body member declares (SysML v2
// §7.21.2), nil for any other member; an abstract one, like the library's `subrequirements`, is none.
func (ctx *Context) subrequirementOf(node ast.Node, scope *symbols.Scope) *symbols.Symbol {
	usage, ok := node.(*ast.Usage)
	if !ok || usage.IsAbstract {
		return nil
	}
	sym := memberSymbol(scope, node)
	if sym == nil || !ctx.model.semantics.IsSubrequirement(sym) {
		return nil
	}
	// An optional one the model states no value of, bound or in its body, is no constraint: `constraints` holds its values.
	feat := ctx.effectiveFeature(sym.Name, sym, ctx.findOwnerType(sym))
	if lower := feat.Multiplicity.Lower; lower.Known && !lower.Infinite && lower.Value == 0 && feat.DefaultValue == nil && !ctx.bodyBindsAFeature(&feat) {
		return nil
	}
	return sym
}

// effectiveMembers is the set of members sym has: MembersOf as a set.
func (ctx *Context) effectiveMembers(sym *symbols.Symbol) map[*symbols.Symbol]bool {
	members := ctx.model.semantics.MembersOf(sym)
	set := make(map[*symbols.Symbol]bool, len(members))
	for _, member := range members {
		set[member] = true
	}
	return set
}

// appendConditions appends the conditions node states. required says whether the
// enclosing member requires them to hold or only assumes them; negated is the
// negation the enclosing member wrote, which a nested body inherits.
// seen holds the requirements a reference-subsetting member has been expanded
// through, so a cycle between two of them ends.
func (ctx *Context) appendConditions(out []Condition, node ast.Node, scope *symbols.Scope, required, negated bool,
	seen map[*symbols.Symbol]bool) []Condition {
	switch m := node.(type) {
	case *ast.ConstraintMember:
		negated = negated != m.IsNegated
		required = required && m.IsAssert
		if m.Expression != nil {
			out = append(out, Condition{Expr: m.Expression, ExprID: ctx.model.exprs.Intern(m.Expression, scope), Scope: scope, Negated: negated, Required: required})
		}
		out = ctx.appendConstraintBody(out, m, scope, required, negated, seen)
	case *ast.RequireMember:
		out = ctx.appendRequirementConditions(out, m, m.Expression, m.Body, scope, true, seen)
	case *ast.AssumeMember:
		out = ctx.appendRequirementConditions(out, m, m.Expression, m.Body, scope, false, seen)
	case *ast.Membership:
		out = ctx.appendConditions(out, m.Member, scope, required, negated, seen)
	case *ast.Usage:
		if sub := ctx.subrequirementOf(m, scope); sub != nil {
			out = ctx.appendSubrequirementConditions(out, sub, scope, required, seen)
		} else if asserted := assertedConstraintOf(m, scope); asserted != nil {
			out = ctx.appendAssertedConditions(out, asserted, scope, required, negated != m.IsNegated, seen)
		}
	default:
		// A member stating neither a condition nor a step — an expression, a
		// declaration — states nothing here; the body's steps were collected by
		// the caller that knew the body.
	}
	return out
}

// appendConstraintBody appends what a constraint's body states: its conditions, grouped with the
// steps they read when the body has statements, or its denial when the constraint is negated.
func (ctx *Context) appendConstraintBody(out []Condition, m *ast.ConstraintMember, scope *symbols.Scope, required, negated bool,
	seen map[*symbols.Symbol]bool) []Condition {
	if len(m.Body) == 0 {
		return out
	}
	var body []Condition
	var steps []lower.Statement
	var stepMembers []ast.Node
	var stepNode ast.Node
	hasStatements := bodyHasStatements(m.Body)
	bodyScope := symbols.ConstraintBodyScope(scope, m)
	for _, nested := range m.Body {
		if hasStatements {
			if stmt, ok := ctx.constraintBodyStep(nested, bodyScope); ok {
				if stepNode == nil {
					stepNode = nested
				}
				steps = append(steps, stmt)
				stepMembers = append(stepMembers, nested)
				continue
			}
		}
		body = ctx.appendConditions(body, nested, bodyScope, true, false, seen)
	}
	// A body of annotations alone states no condition, so negating it denies nothing.
	if len(body) == 0 && len(steps) == 0 {
		return out
	}
	if len(steps) > 0 {
		withSteps := Condition{Group: body, Required: required,
			Steps: ctx.constraintBodySteps(steps, stepMembers, bodyScope, stepNode)}
		if !negated {
			return append(out, inRole(withSteps, required))
		}
		// Its conditions keep their roles: the negation is of the body's verdict (Body).
		withSteps.Negated, withSteps.Body = true, true
		return append(out, withSteps)
	}
	if !negated {
		for _, c := range body {
			out = append(out, inRole(c, required))
		}
		return out
	}
	return appendDenial(out, body, required)
}

// inRole returns c as a body that is required, or only assumed, states it: assumed, c is an
// assumption, and so is each condition the steps of an undenied body leave, judged on its own.
func inRole(c Condition, required bool) Condition {
	if required {
		return c
	}
	c.Required = false
	if c.Steps != nil && !c.Negated {
		group := make([]Condition, len(c.Group))
		for i, sub := range c.Group {
			group[i] = inRole(sub, false)
		}
		c.Group = group
	}
	return c
}

// appendDenial appends the negation of body as one condition of the role required gives it.
// A body means the verdict the check reading it reaches on its conditions, so its negation
// negates that verdict rather than each condition (De Morgan), and an assumption weighs in the
// negation as it does in the plain form (Body). One required condition alone is that condition.
func appendDenial(out, body []Condition, required bool) []Condition {
	if only := body[0]; len(body) == 1 && only.Required && only.Group == nil {
		only.Negated = !only.Negated
		only.Required = required
		return append(out, only)
	}
	return append(out, Condition{Group: body, Negated: true, Body: true, Required: required})
}

// assertedConstraintOf returns the constraint usage a body asserts by declaring it
// (`assert constraint c { … }`, SysML v2 §7.20.5), nil for any other usage.
func assertedConstraintOf(usage *ast.Usage, scope *symbols.Scope) *symbols.Symbol {
	if usage.Kind != ast.UsageConstraint || usage.Keyword != "assert" && usage.PrefixKeyword != "assert" {
		return nil
	}
	return memberSymbol(scope, usage)
}

// appendAssertedConditions appends what an asserted constraint usage states over its
// chain, as one conjunction that its `not` negates whole.
func (ctx *Context) appendAssertedConditions(out []Condition, asserted *symbols.Symbol, scope *symbols.Scope,
	required, negated bool, seen map[*symbols.Symbol]bool) []Condition {
	if seen[asserted] {
		return append(out, Condition{Scope: scope, Required: required, Circular: asserted})
	}
	if seen == nil {
		seen = map[*symbols.Symbol]bool{}
	}
	seen[asserted] = true
	defer delete(seen, asserted)
	group := ctx.appendMemberConditions(nil, asserted, ctx.chainMembers(asserted, scope), true, seen)
	if len(group) == 0 {
		return out
	}
	setConstraint(group, asserted)
	// Unnegated, each condition keeps its role, so one the body only assumes fails nothing.
	if !negated {
		for _, c := range group {
			out = append(out, inRole(c, required))
		}
		return out
	}
	// A body with steps is one group already, denied in the frame its steps leave.
	if only := group[0]; len(group) == 1 && only.Steps != nil && !only.Negated {
		only.Negated, only.Body, only.Required = true, true, required
		return append(out, only)
	}
	return appendDenial(out, group, required)
}

// appendSubrequirementConditions appends sub as one constraint of its container (Requirements.sysml
// `subrequirements :> requirementChecks, constraints`): a group valued by sub's own check over its chain.
func (ctx *Context) appendSubrequirementConditions(out []Condition, sub *symbols.Symbol, scope *symbols.Scope,
	required bool, seen map[*symbols.Symbol]bool) []Condition {
	if seen[sub] {
		return append(out, Condition{Scope: scope, Required: required, Circular: sub})
	}
	if seen == nil {
		seen = map[*symbols.Symbol]bool{}
	}
	seen[sub] = true
	defer delete(seen, sub)
	start := len(out)
	out = ctx.appendMemberConditions(out, sub, ctx.chainMembers(sub, scope), true, seen)
	group := append([]Condition(nil), out[start:]...)
	cond := Condition{Group: group, Required: required, Subrequirement: sub, Constraints: []*symbols.Symbol{sub}}
	if feat := ctx.effectiveFeature(sub.Name, sub, ctx.findOwnerType(sub)); ctx.valueBinds(&feat) {
		cond.Bound = &feat
	}
	return append(out[:start], cond)
}

// appendRequirementConditions appends what a require/assume member states: the
// conditions of the constraint it references (`require q;`, `require P::q;`),
// or else its own condition expression, then those its body owns.
func (ctx *Context) appendRequirementConditions(out []Condition, member, expr ast.Node, body []ast.Node,
	scope *symbols.Scope, required bool, seen map[*symbols.Symbol]bool) []Condition {
	if ref := ast.ConstraintReferenceOf(member); ref != nil {
		return ctx.appendReferencedConditions(out, member, ref, body, scope, required, seen)
	}
	if expr != nil {
		out = append(out, Condition{Expr: expr, ExprID: ctx.model.exprs.Intern(expr, scope), Scope: scope, Required: required})
	}
	return ctx.appendOwnedConditions(out, member, body, scope, required, seen)
}

// appendOwnedConditions appends what a require/assume member's constraint states:
// a named one its whole chain, an anonymous body its own conditions.
func (ctx *Context) appendOwnedConditions(out []Condition, member ast.Node, body []ast.Node, scope *symbols.Scope,
	required bool, seen map[*symbols.Symbol]bool) []Condition {
	if owner := ctx.namedConstraintOf(scopedMember{node: member, scope: scope}); owner != nil {
		start := len(out)
		out = ctx.appendMemberConditions(out, owner, ctx.chainMembers(owner, scope), required, seen)
		setConstraint(out[start:], owner)
		return out
	}
	bodyScope := symbols.ConstraintBodyScope(scope, member)
	start := len(out)
	hasStatements := bodyHasStatements(body)
	var steps []lower.Statement
	var stepMembers []ast.Node
	var stepNode ast.Node
	for _, nested := range body {
		if hasStatements {
			if stmt, ok := ctx.constraintBodyStep(nested, bodyScope); ok {
				if stepNode == nil {
					stepNode = nested
				}
				steps = append(steps, stmt)
				stepMembers = append(stepMembers, nested)
				continue
			}
		}
		out = ctx.appendConditions(out, nested, bodyScope, required, false, seen)
	}
	if len(steps) > 0 {
		group := append([]Condition(nil), out[start:]...)
		out = append(out[:start], Condition{Group: group, Required: required,
			Steps: ctx.constraintBodySteps(steps, stepMembers, bodyScope, stepNode)})
	}
	return out
}

// setConstraint marks conds as stated by owner, enclosing any nested named constraint already
// marked (the innermost usage's parameter values win); a subrequirement's group is marked as a whole.
func setConstraint(conds []Condition, owner *symbols.Symbol) {
	for i := range conds {
		conds[i].Constraints = append([]*symbols.Symbol{owner}, conds[i].Constraints...)
		if conds[i].Subrequirement == nil {
			setConstraint(conds[i].Group, owner)
		}
	}
}

// conflictingResultExpression returns the first result-expression conflict conds
// record, groups included, or nil when they record none.
func conflictingResultExpression(conds []Condition) *semantics.ResultExpressionConflict {
	for _, cond := range conds {
		if cond.Conflict != nil {
			return cond.Conflict
		}
		if nested := conflictingResultExpression(cond.Group); nested != nil {
			return nested
		}
	}
	return nil
}

// conflictText says what a result-expression conflict is: a second result stated
// in one body, a condition stated over an inherited one, or a declaration inheriting two.
func conflictText(conflict *semantics.ResultExpressionConflict) string {
	switch {
	case conflict.Stated > 1:
		return "`" + conditionText(conflict.Node) + "` is a second result expression of one body"
	case conflict.Stated == 1:
		return "`" + conditionText(conflict.Node) + "` is stated over an inherited result expression"
	default:
		return "it inherits a result expression from more than one supertype"
	}
}

// bodyHasStatements reports whether a constraint body's members include a
// statement — only then are the body's attribute and kind-less declarations
// steps interleaved with them; a body of declarations alone declares features
// of the check, read as they always were.
func bodyHasStatements(members []ast.Node) bool {
	for _, member := range members {
		if _, ok := statementKeyword(unwrapBodyMember(member)); ok {
			return true
		}
	}
	return false
}

// unwrapBodyMember is the element a membership carries, else the node itself.
func unwrapBodyMember(node ast.Node) ast.Node {
	if m, ok := node.(*ast.Membership); ok && m.Member != nil {
		return m.Member
	}
	return node
}

// constraintBodyStep lowers a member of a constraint body to the step it
// performs, once per member node over the run's model; false for the members
// stating conditions instead (see lower.ConstraintStep).
func (ctx *Context) constraintBodyStep(node ast.Node, scope *symbols.Scope) (lower.Statement, bool) {
	if ctx.model.constraintSteps == nil {
		ctx.model.constraintSteps = make(map[ast.Node]lower.Statement)
	}
	if stmt, ok := ctx.model.constraintSteps[node]; ok {
		return stmt, true
	}
	stmt, ok := lower.ConstraintStep(node, scope, ctx.model.Resolver(), ctx.model.exprTable())
	if !ok {
		return nil, false
	}
	ctx.model.constraintSteps[node] = stmt
	return stmt, true
}

// statementKeyword names the keyword a body item the evaluator does not run
// was written with: an action statement, an action node, or a succession.
func statementKeyword(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.AssignmentActionNode:
		return "assign", true
	case *ast.IfActionNode:
		return "if", true
	case *ast.WhileLoopActionNode:
		return "loop", true
	case *ast.SendStatement:
		return "send", true
	case *ast.TerminateStatement:
		return "terminate", true
	case *ast.PerformActionNode:
		return "perform", true
	case *ast.ActionExecutionNode, *ast.AcceptActionUsage:
		return "action", true
	case *ast.InitialNode:
		return "first", true
	case *ast.SuccessionEdge, *ast.ControlFlowEdge:
		return "then", true
	case *ast.ForkNode:
		return "fork", true
	case *ast.JoinNode:
		return "join", true
	case *ast.MergeNode:
		return "merge", true
	case *ast.DecisionNode:
		return "decide", true
	case *ast.FinalNode:
		return "done", true
	case *ast.Usage:
		switch {
		case n.IsPerformedAction():
			return "perform", true
		case n.Kind == ast.UsageAction:
			return "action", true
		case n.IsSuccessionFlow():
			return "succession flow", true
		case n.Kind == ast.UsageSuccession:
			return "succession", true
		}
	}
	return "", false
}

// appendReferencedConditions appends what a require/assume member that
// reference-subsets a requirement states: that requirement's conditions, which
// requiring it requires and assuming it assumes, read through the referencing
// usage so the arguments its body binds (`require r { in w = unit; }`) are seen.
// A reference naming anything else, or one that does not resolve, states the
// condition its name evaluates to, followed by what its body owns.
func (ctx *Context) appendReferencedConditions(out []Condition, decl, ref ast.Node, body []ast.Node,
	scope *symbols.Scope, required bool, seen map[*symbols.Symbol]bool) []Condition {
	sym := ctx.referencedRequirement(scope, decl, ref)
	if sym == nil {
		out = append(out, Condition{Expr: ref, ExprID: ctx.model.exprs.Intern(ref, scope), Scope: scope, Required: required})
		return ctx.appendOwnedConditions(out, decl, body, scope, required, seen)
	}
	if seen[sym] {
		return append(out, Condition{Scope: scope, Required: required, Circular: sym})
	}
	if seen == nil {
		seen = map[*symbols.Symbol]bool{}
	}
	seen[sym] = true
	defer delete(seen, sym)
	start := len(out)
	if usage := ctx.referencingConstraintOf(decl, scope); usage != nil {
		out = ctx.appendMemberConditions(out, usage, ctx.chainMembers(usage, scope), true, seen)
		setAssumed(out[start:], !required)
		setConstraint(out[start:], usage)
		return out
	}
	out = ctx.appendMemberConditions(out, sym, ctx.chainMembers(sym, nil), true, seen)
	setAssumed(out[start:], !required)
	return ctx.appendOwnedConditions(out, decl, body, scope, required, seen)
}

// referencingConstraintOf returns the constraint usage a `require r;` or
// `assume r;` member declares, which reference-subsets r and owns the member's
// body; nil when the symbol table declares none.
func (ctx *Context) referencingConstraintOf(member ast.Node, scope *symbols.Scope) *symbols.Symbol {
	body := symbols.ConstraintBodyScope(scope, member)
	if body == nil || body.Owner() == nil || body.Owner().Decl != member {
		return nil
	}
	return body.Owner()
}

// setAssumed turns conds, groups included, into assumptions when assumed is set; the assumptions
// among them stay assumptions either way, and what a subrequirement's group states stays its own check.
func setAssumed(conds []Condition, assumed bool) {
	for i := range conds {
		conds[i].Required = conds[i].Required && !assumed
		if conds[i].Subrequirement == nil {
			setAssumed(conds[i].Group, assumed)
		}
	}
}

// referencedRequirementOf is referencedRequirement of the member a symbol declares, read
// where it is declared.
func (ctx *Context) referencedRequirementOf(member *symbols.Symbol) *symbols.Symbol {
	return ctx.referencedRequirement(member.OwnerScope, member.Decl, ast.ConditionReference(member.Decl))
}

// referencedRequirement resolves the requirement or constraint the require/assume
// member decl reference-subsets, and returns nil when the reference names
// anything else or does not resolve.
func (ctx *Context) referencedRequirement(scope *symbols.Scope, decl, ref ast.Node) *symbols.Symbol {
	if ctx.model.resolver == nil {
		return nil
	}
	sym, ok := ctx.resolveReferenceTarget(scope, decl, ref)
	if !ok || sym == nil {
		return nil
	}
	if canonical, ok := ctx.resolveAliasTarget(sym); ok {
		sym = canonical
	}
	if RequireRequirement(sym) != nil && RequireConstraint(sym) != nil {
		return nil
	}
	return sym
}

// conditionCheck is one evaluation of the conditions an element states: the
// element itself, how it is named in messages, and what its conditions are
// evaluated against.
type conditionCheck struct {
	sym  *symbols.Symbol
	kind string // "constraint", "requirement", "satisfaction"
	what string // "assertion", "require condition"

	// element names the checked element in messages. empty takes sym's name,
	// which an anonymous declaration such as a satisfaction assertion lacks.
	element string

	// self is the object a feature name resolves against, nil when unbound.
	self *Instance

	// bindings are the values the element binds by name (subject, actor), and, for a
	// check within a case run, the run's, owned by the case; the zero frame binds nothing.
	bindings frame

	// occurrence is the performance a check within a behavior run is made of, whose
	// features (`loops`, `subactions`) its conditions read; nil outside a run.
	occurrence *Instance

	// frames are the frames a check within a behavior run reads, innermost last:
	// the performance's own values and those around it. empty outside a run.
	frames []frame

	// around is the run an invoked predicate declared in a behavior's body reads in
	// bindings, of which a condition it inherits reads its own part; nil outside a run.
	around *predicateRun

	// negated inverts the verdict: the element asserts that its required
	// conditions do not all hold (`assert not …`, Invariant::isNegated).
	negated bool

	// about is the requirement whose claim a satisfaction judges; nil reads sym.
	about *symbols.Symbol
}

// predicateRun is the run around an invoked predicate declared in the body of host:
// the frames of that run, outermost first, and the predicate whose parameters the
// check's bindings hold over them.
type predicateRun struct {
	host   *symbols.Symbol
	frames []frame
	shape  *loadedCalc

	// features are the features of a host checked as an element, which a condition
	// written in the host reads beneath the predicate's own; nil for a host that is run.
	features map[string]scopedExpr
}

// featuresAt is the features an expression written in scope reads: own, over those of
// the host it names there, when written in the behavior the predicate is declared in.
func (c conditionCheck) featuresAt(ctx *Context, scope *symbols.Scope, own map[string]scopedExpr) map[string]scopedExpr {
	around := c.around
	if around == nil || len(around.features) == 0 || scope == nil || !scopeWithin(scope, around.host) {
		return own
	}
	stating := scopeBehavior(scope)
	out := make(map[string]scopedExpr, len(around.features)+len(own))
	for name, feat := range around.features {
		if _, bound := c.bindings.vars[name]; !bound && ctx.statedAround(scope, name, stating) != nil {
			out[name] = feat
		}
	}
	for name, feat := range own {
		out[name] = feat
	}
	return out
}

// bindingsAt is the bindings an expression written in scope reads: the predicate's
// parameters, over what it names there of the check's bindings or of the runs around it.
func (c conditionCheck) bindingsAt(ctx *Context, scope *symbols.Scope) frame {
	around := c.around
	if around == nil || scope == nil {
		return c.bindings
	}
	params := make(map[string]bool, len(around.shape.ParamNames))
	for _, name := range around.shape.ParamNames {
		params[program.Canonical(c.bindings.aliases, name)] = true
	}
	if scopeWithin(scope, around.host) {
		if lexicalRuns([]frame{c.bindings}, scope) {
			return c.bindings
		}
		return viewOf(c.bindings, ctx.namedWhereWritten(c.bindings, scope, scopeBehavior(scope), params))
	}
	var read []frame
	for _, f := range around.frames {
		for behavior := scopeBehavior(scope); behavior != nil; behavior = enclosingBehavior(behavior) {
			if f.runs(ctx, behavior) {
				read = append(read, f)
				break
			}
		}
	}
	out := flattenFrames(read)
	out.aliases = mergeAliases(out.aliases, around.shape.Aliases)
	for name := range params {
		if value, bound := c.bindings.vars[name]; bound {
			out.vars[name] = value
		}
	}
	out.owner, out.run = c.bindings.owner, c.bindings.run
	if !lexicalRuns(read, scope) {
		return viewOf(out, ctx.namedWhereWritten(out, scope, scopeBehavior(scope), params))
	}
	return out
}

// writtenIn is the scope the condition's expressions are written in; nil for an empty group.
func (c Condition) writtenIn() *symbols.Scope {
	if c.Scope != nil {
		return c.Scope
	}
	for _, member := range c.Group {
		if scope := member.writtenIn(); scope != nil {
			return scope
		}
	}
	return nil
}

// scopeWithin reports whether scope is the body of behavior or of a declaration in it.
func scopeWithin(scope *symbols.Scope, behavior *symbols.Symbol) bool {
	owner := scopeBehavior(scope)
	return owner != nil && (owner == behavior || declaredWithin(owner, behavior))
}

// scopeBehavior is the declaration whose body, directly or through body-local blocks,
// scope is; nil for the scope of a package.
func scopeBehavior(scope *symbols.Scope) *symbols.Symbol {
	for ; scope != nil; scope = scope.Parent() {
		if owner := scope.Owner(); owner != nil {
			return owner
		}
		if !scope.BodyLocal() {
			return nil
		}
	}
	return nil
}

// name returns how the checked element is named in messages.
func (c conditionCheck) name() string {
	if c.element != "" {
		return c.element
	}
	return c.sym.Name
}

// conditionVerdict is what evaluating an element's conditions established.
type conditionVerdict struct {
	holds bool

	// vacuous says why a holding requirement check judged no required condition:
	// it states none, or an assumption did not hold. "" for a verdict about conditions.
	vacuous string
}

// evaluateConditions evaluates conds in order and reports whether every required
// one holds, or — for a negated element — whether one of them fails. check.self
// is the subject already, as checkSubject resolved it.
func (ctx *Context) evaluateConditions(check conditionCheck, conds []Condition) (bool, error) {
	verdict, err := ctx.judgeConditions(check, conds)
	return verdict.holds, err
}

// judgeConditions is evaluateConditions with the verdict's vacuity: a requirement check is
// `allTrue(assumptions()) implies allTrue(constraints())`; a constraint's assumption binds no result.
func (ctx *Context) judgeConditions(check conditionCheck, conds []Condition) (conditionVerdict, error) {
	if conflict := conflictingResultExpression(conds); conflict != nil {
		return conditionVerdict{}, fmt.Errorf("%s %s: %s evaluation failed: %s: %w; a redefinition keeps the inherited condition and tightens it with a nested `assert constraint { … }`",
			check.kind, check.name(), check.what, conflictText(conflict), errConflictingResultExpressions)
	}
	// A requirement over no required constraint is true whatever its assumptions
	// read, so they are not evaluated; a constraint stating nothing binds no result.
	if check.isRequirementCheck() && !requiresAny(conds) {
		return check.vacuous(vacuousClaim(check.claimed()))
	}
	if len(conds) == 0 {
		return conditionVerdict{}, check.noResultValue("the constraint declares no condition")
	}
	features := ctx.conditionFeatures(check.sym)
	self := check.self
	defer ctx.beginCheckObjects(self == nil)()
	// One check is one evaluation: its conditions share what a calc usage they
	// read answers, and the next check reads it again.
	activation, endStep := ctx.beginStep()
	defer endStep()
	required := false
	for _, cond := range check.assumptionsFirst(conds) {
		required = required || cond.Required
		if err := ctx.circularCondition(check, cond); err != nil {
			return conditionVerdict{}, err
		}
		if cond.Steps != nil && !cond.Negated {
			// The body's steps ran once; each condition it left is judged on its
			// own Required, as the conditions of a body stating no steps are.
			verdict, done, err := ctx.evaluateStepsConditions(activation, check, cond, features, self)
			if err != nil {
				return conditionVerdict{}, err
			}
			if done {
				return verdict, nil
			}
			continue
		}
		holds, err := ctx.conditionHoldsAt(cond, conditionReading{
			activation:  activation,
			features:    check.featuresAt(ctx, cond.writtenIn(), features),
			self:        self,
			occurrence:  check.occurrence,
			frames:      check.frames,
			bindings:    check.bindingsAt(ctx, cond.writtenIn()),
			requirement: check.isRequirementCheck(),
		})
		if err != nil {
			return conditionVerdict{}, fmt.Errorf("%s %s: %s evaluation failed: %w", check.kind, check.name(), check.what, err)
		}
		if !holds && check.decidedBy(cond) {
			return check.failedCondition(cond)
		}
	}
	if check.negated {
		// A constraint's assumption binds no result, so a negated constraint
		// stating only assumptions denies nothing.
		if !required {
			return conditionVerdict{}, check.noResultValue("the constraint declares no required condition, only assumptions")
		}
		return conditionVerdict{}, &ViolationError{Kind: check.kind, Element: check.name(), What: check.what, Condition: negatedText(conds)}
	}
	return conditionVerdict{holds: true}, nil
}

// assumptionsFirst judges a requirement's assumptions before its required conditions whatever
// the body's order, as `implies` reads its consequent after its antecedent; a constraint's keep it.
func (c conditionCheck) assumptionsFirst(conds []Condition) []Condition {
	if !c.isRequirementCheck() {
		return conds
	}
	ordered := make([]Condition, 0, len(conds))
	for _, cond := range conds {
		if !cond.Required {
			ordered = append(ordered, cond)
		}
	}
	for _, cond := range conds {
		if cond.Required {
			ordered = append(ordered, cond)
		}
	}
	return ordered
}

// decidedBy reports whether cond reading false settles the check: a required condition
// always does, an assumption only a requirement's (a constraint's binds no result).
func (c conditionCheck) decidedBy(cond Condition) bool {
	return cond.Required || c.isRequirementCheck()
}

// failedCondition is the verdict cond reading false settles the check with: a required one
// is the violation (what a negated check asserts); an assumption makes the implication true.
func (c conditionCheck) failedCondition(cond Condition) (conditionVerdict, error) {
	if cond.Required {
		if c.negated {
			return conditionVerdict{holds: true}, nil
		}
		return conditionVerdict{}, &ViolationError{Kind: c.kind, Element: c.name(), What: c.what, Condition: conditionLabel(cond)}
	}
	return c.vacuous(failedAssumption(c.claimed(), cond))
}

// vacuous is the verdict of a requirement check true for the reason why rather
// than on its required conditions; a negated one fails for that same reason.
func (c conditionCheck) vacuous(why string) (conditionVerdict, error) {
	if c.negated {
		return conditionVerdict{}, &ViolationError{Kind: c.kind, Element: c.name(), What: c.what, Condition: why}
	}
	return conditionVerdict{holds: true, vacuous: "vacuous: " + why}, nil
}

// noResultValue is the error for a constraint whose result nothing binds (KerML 1.1
// §7.4.8.2): no value, not a verdict, with the unbound-return hint or else cause.
func (check conditionCheck) noResultValue(cause string) error {
	if hint := lower.UnboundResultHint([]*symbols.Symbol{check.sym}); hint != "" {
		return fmt.Errorf("%s %s: %w%s", check.kind, check.name(), ErrNoValue, hint)
	}
	return fmt.Errorf("%s %s: %w: %s", check.kind, check.name(), ErrNoValue, cause)
}

// circularCondition is the error for a condition that, reached in order, names
// the requirement being checked; nil for one that does not.
func (ctx *Context) circularCondition(check conditionCheck, cond Condition) error {
	cycle := circularReference([]Condition{cond})
	if cycle == nil {
		return nil
	}
	return check.noResultValue(fmt.Sprintf("require %s names the requirement being checked", cycle.Name))
}

// requiresAny reports whether any of conds is required rather than assumed; a required
// subrequirement requires what its own conditions require, an assumed one nothing.
func requiresAny(conds []Condition) bool {
	for _, cond := range conds {
		if cond.Subrequirement != nil {
			if cond.Required && requiresAny(cond.Group) {
				return true
			}
			continue
		}
		if cond.Steps != nil && !cond.Negated && len(cond.Group) > 0 {
			// The conditions a body's steps leave are judged each on its own Required
			// (evaluateStepsConditions), so the body requires what they do.
			if cond.Required && requiresAny(cond.Group) {
				return true
			}
			continue
		}
		if cond.Required {
			return true
		}
	}
	return false
}

// isRequirementCheck reports whether the checked element is a requirement
// (a requirement, concern, viewpoint or objective usage, or a satisfaction of
// one), whose verdict is Requirements::RequirementConstraintCheck::result.
func (c conditionCheck) isRequirementCheck() bool {
	switch c.kind {
	case "requirement", "satisfaction", "objective":
		return true
	}
	return false
}

// claimed is the requirement whose claim the check judges.
func (c conditionCheck) claimed() *symbols.Symbol {
	if c.about != nil {
		return c.about
	}
	return c.sym
}

// vacuousClaim says why a requirement over no required condition holds: `allTrue(constraints())`
// over no constraint is true (KerML 9.2.3 ControlFunctions::allTrue over an empty sequence).
func vacuousClaim(sym *symbols.Symbol) string {
	return fmt.Sprintf("%s %s states no required constraint, so it holds vacuously", requirementKeyword(sym), sym.Name)
}

// failedAssumption says why a requirement whose assumption cond does not hold
// holds: `false implies allTrue(constraints())` is true.
func failedAssumption(sym *symbols.Symbol, cond Condition) string {
	return fmt.Sprintf("assumption %s of %s %s did not hold, so it holds vacuously", conditionLabel(cond), requirementKeyword(sym), sym.Name)
}

// requirementKeyword is the keyword a requirement was declared with
// (`requirement`, `concern`, `viewpoint`, `objective`), `requirement` when it has none.
func requirementKeyword(sym *symbols.Symbol) string {
	if sym != nil {
		switch d := sym.Decl.(type) {
		case *ast.Usage:
			if d.Keyword != "" {
				return d.Keyword
			}
		case *ast.Definition:
			if d.Keyword != "" {
				return d.Keyword
			}
		}
	}
	return "requirement"
}

// circularReference is the requirement a condition of conds names back into the
// check, nil when none does.
func circularReference(conds []Condition) *symbols.Symbol {
	for _, cond := range conds {
		if cond.Circular != nil {
			return cond.Circular
		}
		if nested := circularReference(cond.Group); nested != nil {
			return nested
		}
	}
	return nil
}

// evaluateStepsConditions is judgeConditions' loop over one body stating steps: the steps run
// once, then each condition is judged in the frame they left; done reports a verdict settled early.
func (ctx *Context) evaluateStepsConditions(activation int64, check conditionCheck, cond Condition, features map[string]scopedExpr, self *Instance) (verdict conditionVerdict, done bool, err error) {
	// The steps and each condition read the bindings of where they are written.
	scopedAt := func(written *symbols.Scope) (map[string]scopedExpr, frame, []frame) {
		scoped, bindings, frames := check.featuresAt(ctx, written, features), check.bindingsAt(ctx, written), check.frames
		for _, constraint := range cond.Constraints {
			scoped, bindings, frames = ctx.constraintScope(scoped, bindings, frames, constraint)
		}
		return scoped, bindings, frames
	}
	scoped, bindings, frames := scopedAt(cond.Steps.Scope)
	stepFrame, err := ctx.runConstraintSteps(cond.Steps, scoped, self, frames, bindings)
	if err != nil {
		return verdict, false, fmt.Errorf("%s %s: %s evaluation failed: %w", check.kind, check.name(), check.what, err)
	}
	if len(cond.Group) == 0 {
		return verdict, false, check.noResultValue("the body's steps leave it no result expression to evaluate")
	}
	for _, sub := range check.assumptionsFirst(cond.Group) {
		if err := ctx.circularCondition(check, sub); err != nil {
			return verdict, false, err
		}
		scoped, bindings, frames := scopedAt(sub.writtenIn())
		holds, err := ctx.conditionHoldsAt(sub, conditionReading{activation: activation, features: scoped, self: self, occurrence: check.occurrence, frames: frames, bindings: bindings, stepFrame: &stepFrame, requirement: check.isRequirementCheck()})
		if err != nil {
			return verdict, false, fmt.Errorf("%s %s: %s evaluation failed: %w", check.kind, check.name(), check.what, err)
		}
		if !holds && check.decidedBy(sub) {
			verdict, err = check.failedCondition(sub)
			return verdict, true, err
		}
	}
	return verdict, false, nil
}

// conditionSubject is the object a check is about: the one supplied when it
// carries the checked element, else the single object of this runtime that does.
// A nested object counts, since a redefinition on an object gives a nested
// feature values of its own; no such object leaves the check about the
// declaration.
func (ctx *Context) conditionSubject(sym *symbols.Symbol, self *Instance) (carrier, error) {
	owner := declaringType(sym)
	if owner == nil {
		return carrier{instance: self, root: self}, nil
	}
	roots := []*Instance{self}
	if self == nil {
		roots = ctx.LiveRoots()
	} else if ctx.modelConforms(self.Type, owner) {
		return carrier{instance: self, root: self}, nil
	}
	carriers := ctx.carriersUnder(roots, owner)
	switch len(carriers) {
	case 0:
		return carrier{instance: self, root: self}, nil
	case 1:
		return carriers[0], nil
	}
	name := sym.Name
	if name == "" {
		name = "it"
	}
	return carrier{}, fmt.Errorf("%w: %s is carried by %s: check it on one of them",
		ErrAmbiguousSubject, name, strings.Join(ctx.carrierLabels(carriers), ", "))
}

// checkSubject resolves the object a check is about before its bindings are
// evaluated, so the bindings and the conditions read one object. An ambiguity is
// named after the checked element, as a verdict is.
func (ctx *Context) checkSubject(kind, element string, sym *symbols.Symbol, self *Instance) (carrier, error) {
	subject, err := ctx.conditionSubject(sym, self)
	if err != nil {
		return carrier{}, fmt.Errorf("%s %s: %w", kind, element, err)
	}
	return subject, nil
}

// ConditionCarrier is the object a check of sym is about, resolved as
// evaluation resolves it — self when it carries the element, else the single
// object of this runtime that does — with the same error, ambiguity included,
// an evaluation reports.
func (ctx *Context) ConditionCarrier(kind, element string, sym *symbols.Symbol, self *Instance) (*Instance, error) {
	subject, err := ctx.checkSubject(kind, element, sym, self)
	if err != nil {
		return nil, err
	}
	return subject.instance, nil
}

// declaringType is the type whose objects carry sym, nil when sym is declared
// somewhere that has no objects — a package, a library namespace.
func declaringType(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.OwnerScope == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return nil
	}
	switch owner.Decl.(type) {
	case *ast.Definition, *ast.Usage:
		return owner
	}
	return nil
}

// nestedFeature reports whether sym is a feature a type declares. A definition
// nested in another is not one: objects materialize it in their own right.
func nestedFeature(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if _, ok := sym.Decl.(*ast.Usage); !ok {
		return false
	}
	return declaringType(sym) != nil
}

// readThrough reports whether inst is the object a value expression materialized
// to read a declaration through, which is an occurrence of nothing.
func (ctx *Context) readThrough(inst *Instance) bool {
	return !inst.explicit && ctx.denotesOccurrence(inst)
}

// LiveRoots returns every object this runtime holds that stands on its own — not held
// by another's feature value, not materialized only to read a nested declaration, not
// destroyed — in identity order. A declaration materialized twice is two of them: the
// name denotes the latest, but a feature of the definition is a feature of each object.
func (ctx *Context) LiveRoots() []*Instance {
	held := ctx.heldObjectIDs()
	var out []*Instance
	for _, inst := range ctx.instances {
		if inst == nil || held[inst.ID] || (nestedFeature(inst.Type) && ctx.readThrough(inst)) {
			continue
		}
		if ctx.checkNotDestroyed(inst) != nil {
			continue
		}
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// heldObjectIDs returns the identities a feature value of another object already holds, so
// an object reached through its holder is no root of its own. Feature values are read as
// they stand, since materializing one is the search that asked for these.
func (ctx *Context) heldObjectIDs() map[int64]bool {
	held := make(map[int64]bool)
	for _, inst := range ctx.instances {
		if inst == nil {
			continue
		}
		destroyed := ctx.checkNotDestroyed(inst) != nil
		for _, fv := range inst.FeatureValues {
			for _, id := range heldObjects(fv.HeldValue()) {
				// A destroyed holder is not walked, so a live object it refers to stands on its own.
				if child, ok := ctx.instances[id]; destroyed && ok && ctx.checkNotDestroyed(child) == nil {
					continue
				}
				held[id] = true
			}
		}
	}
	return held
}

// carriersUnder returns the objects reachable from roots whose type carries the
// features owner declares, roots included, one object standing for each declaration
// reached, in identity order: the subject a check that names a declaration is about,
// so objects a multiplicity repeated are one candidate however deep the named
// declaration sits in them, while two declarations feeding one collection are two.
func (ctx *Context) carriersUnder(roots []*Instance, owner *symbols.Symbol) []carrier {
	return sortedCarriers(oneCarrierPerOccurrence(ctx.reachCarriers(roots, ctx.objectOf(owner))))
}

// objectsUnder returns every object reachable from roots whose type carries the
// features owner declares, roots included, in identity order: each one is an object a
// feature owner declares is a feature of, the objects a multiplicity repeated each on their own.
func (ctx *Context) objectsUnder(roots []*Instance, owner *symbols.Symbol) []carrier {
	return ctx.carriersWhere(roots, ctx.objectOf(owner))
}

// objectOf chooses the objects whose type conforms to owner.
func (ctx *Context) objectOf(owner *symbols.Symbol) func(*Instance) bool {
	return func(inst *Instance) bool { return ctx.modelConforms(inst.Type, owner) }
}

// carriersWhere is objectsUnder with the carrying objects chosen by carries.
func (ctx *Context) carriersWhere(roots []*Instance, carries func(*Instance) bool) []carrier {
	return sortedCarriers(ctx.reachCarriers(roots, carries))
}

// reachCarriers walks the objects reachable from roots, roots included, and returns
// each one carries chooses in the order reached, with the declaration it occurs as; a
// destroyed object is passed over with what it holds. A declaration is descended into
// once per path, so recursive composition is a finite search.
func (ctx *Context) reachCarriers(roots []*Instance, carries func(*Instance) bool) []carrier {
	var out []carrier
	seen := make(map[int64]bool, len(roots))
	path := make(map[*symbols.Symbol]bool)
	var descend func(root, inst *Instance, through string, features, segments []string)
	descend = func(root, inst *Instance, through string, features, segments []string) {
		// A destroyed object a live holder retains is no carrier, and holds nothing to walk.
		if inst == nil || seen[inst.ID] || ctx.checkNotDestroyed(inst) != nil {
			return
		}
		seen[inst.ID] = true
		if carries(inst) {
			occurrence := carrierOccurrence{through: through, decl: inst.Type}
			out = append(out, carrier{instance: inst, root: root, features: features, segments: segments, occurrence: occurrence})
		}
		if inst.Type != nil {
			if path[inst.Type] {
				return
			}
			path[inst.Type] = true
			defer delete(path, inst.Type)
		}
		for _, child := range ctx.nestedObjects(inst) {
			nested := append(features[:len(features):len(features)], child.feature)
			walked := append(segments[:len(segments):len(segments)], child.segment)
			descend(root, child.instance, through+"/"+strconv.Quote(child.feature), nested, walked)
		}
	}
	for _, root := range roots {
		descend(root, root, ctx.rootPath(root), nil, nil)
	}
	return out
}

// oneCarrierPerOccurrence keeps the first carrier reached of each declaration occurrence.
func oneCarrierPerOccurrence(carriers []carrier) []carrier {
	out := make([]carrier, 0, len(carriers))
	declared := make(map[carrierOccurrence]bool, len(carriers))
	for _, c := range carriers {
		if !declared[c.occurrence] {
			declared[c.occurrence] = true
			out = append(out, c)
		}
	}
	return out
}

// sortedCarriers orders carriers by object identity.
func sortedCarriers(carriers []carrier) []carrier {
	sort.Slice(carriers, func(i, j int) bool { return carriers[i].instance.ID < carriers[j].instance.ID })
	return carriers
}

// rootPath is the path a subject search starts a root at: the objects one usage denotes share
// its name, as objects a multiplicity repeated do, while any other root is its own.
func (ctx *Context) rootPath(root *Instance) string {
	if ctx.denotesOccurrence(root) {
		return strconv.Quote(ctx.QualifiedName(root.Type))
	}
	return strconv.FormatInt(root.ID, 10)
}

// carrier is an object a search reached: the object the search started from and
// the features walked from it name a nested one, which has no name of its own.
type carrier struct {
	instance *Instance
	root     *Instance
	features []string
	// segments spell the features walked as a path names them (heldSegmenter.segment),
	// ending in the declaration the carrier materializes: what a verdict labels it by.
	segments   []string
	occurrence carrierOccurrence
}

// carrierOccurrence identifies the declaration an object occurs as: the features
// walked through to reach it, each quoted so any name is one segment, and the
// declaration it materializes. Objects a multiplicity repeated share both, while
// ones a collection gathers from different declarations — the features
// subsetting it — do not. A check about a declaration resolves one object per
// occurrence; a sweep over the objects of a type visits every one.
type carrierOccurrence struct {
	through string
	decl    *symbols.Symbol
}

// heldObject is an object a feature of another object holds, named by that
// feature.
type heldObject struct {
	feature  string
	instance *Instance
	// segment names the object under its feature as a path spells it: the
	// feature's name, indexed for a collection's element (`wheels[2]`).
	segment string
}

// nestedObjects returns the objects the object-valued features of inst hold,
// materializing a lazy one as reading its feature value does. A feature value that cannot be read
// yields no object: one that is not there is no subject either.
func (ctx *Context) nestedObjects(inst *Instance) []heldObject {
	out, _ := ctx.heldObjectsOf(inst, nil, false, holdsObjects)
	return out
}

// heldObjectsOf is nestedObjects reading a feature as `through` reads it (every one, when nil),
// taking what a feature it leaves unread already holds; a failed read is skipped or, where every
// object counts, is the error.
func (ctx *Context) heldObjectsOf(inst *Instance, through func(*Instance, ObjectFeature) (*FeatureValue, error), everyObject bool, holds func(*EffectiveFeature) bool) ([]heldObject, error) {
	var out []heldObject
	read := map[*FeatureValue]bool{}
	for _, of := range ctx.FeaturesOfObject(inst) {
		if of.Name == "" || !holds(of.Feature) {
			continue
		}
		var fv *FeatureValue
		var err error
		if through == nil {
			fv, err = inst.GetFeatureValue(ctx, of.Name)
		} else {
			fv, err = through(inst, of)
		}
		if err != nil {
			if everyObject {
				return nil, fmt.Errorf("feature %s: %w", of.Name, err)
			}
			continue
		}
		if fv == nil {
			if fv = inst.FeatureValues[of.Name]; fv == nil || !fv.Materialized {
				continue
			}
		}
		if read[fv] {
			continue
		}
		read[fv] = true
		held, err := ctx.heldInFull(fv.HeldValue())
		if err != nil {
			if everyObject {
				return nil, fmt.Errorf("feature %s: %w", of.Name, err)
			}
			held = NewSequenceValue(&Sequence{elements: standingElements(fv.HeldValue())})
		}
		for _, held := range ctx.heldSegments(inst, of.Name, held) {
			if child, ok := ctx.instances[held.id]; ok {
				out = append(out, heldObject{feature: of.Name, instance: child, segment: held.segment})
			}
		}
	}
	return out, nil
}

// holdsObjects reports whether a feature holds objects rather than values: a
// nested part has features and conditions of its own, an attribute has neither.
func holdsObjects(feat *EffectiveFeature) bool {
	return objectFeature(feat.Symbol)
}

// holdsObjectValues reports whether a feature's values are objects its owner holds:
// an object usage's, or the structured values of an attribute, stated explicitly or not.
func (ctx *Context) holdsObjectValues(feat *EffectiveFeature) bool {
	return holdsObjects(feat) || feat.Symbol != nil && (ctx.namesStructuredValue(feat.Symbol) || ctx.statesStructuredValue(feat.Symbol))
}

// reachesObjects reports whether a feature's values are objects validating its owner
// reaches: the ones it holds, and the ones a reference usage of it is bound to.
func (ctx *Context) reachesObjects(feat *EffectiveFeature) bool {
	return ctx.holdsObjectValues(feat) || feat.Symbol != nil && ctx.referencesObjects(feat)
}

// referencesObjects reports whether a feature is a reference usage that may be bound to
// objects: a subject or a parameter is bound per evaluation, and one typed by data holds values.
func (ctx *Context) referencesObjects(feat *EffectiveFeature) bool {
	sym := feat.Symbol
	if sym.Kind != symbols.SymbolReferenceUsage || isSubjectUsage(sym) || semantics.IsBehaviorParameter(sym) {
		return false
	}
	_, declared := sym.Decl.(*ast.Usage)
	return declared && !ctx.model.semantics.IsDataType(feat.Type)
}

// objectFeature reports whether sym declares a feature whose values are objects.
func objectFeature(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return false
	}
	return objectUsageKind(usage.Kind) || usage.Kind == ast.UsagePort
}

// heldSegment is the identity of an object a feature value holds and the segment
// naming it there.
type heldSegment struct {
	segment string
	id      int64
}

// heldSegments returns the identities the value of holder's feature denotes, a
// collection's elements included, each under the segment a path names it by.
func (ctx *Context) heldSegments(holder *Instance, feature string, val Value) []heldSegment {
	named := ctx.segmenter(holder)
	if id, ok := val.Object(); ok {
		segment, _ := named.segment(feature, id, -1)
		return []heldSegment{{segment: segment, id: id}}
	}
	var out []heldSegment
	for i, element := range standingCollection(val) {
		if id, ok := element.Object(); ok {
			segment, _ := named.segment(feature, id, i)
			out = append(out, heldSegment{segment: segment, id: id})
		}
	}
	return out
}

// heldSegmenter names the objects holder's features hold in a path, indexing each
// subsetting collection once however many of its objects are named.
type heldSegmenter struct {
	ctx      *Context
	holder   *Instance
	declared map[string]map[int64]int
}

func (ctx *Context) segmenter(holder *Instance) *heldSegmenter {
	return &heldSegmenter{ctx: ctx, holder: holder}
}

// segment names the object id that feature holds, at i of its collection or alone for i < 0: the
// usage that materialized it where that usage subsets feature (`small`, `smalls[2]`), else feature, indexed.
func (s *heldSegmenter) segment(feature string, id int64, i int) (segment string, indexed bool) {
	if child, ok := s.ctx.instances[id]; ok && s.holder != nil {
		if owner, decl := child.Owner(); owner == s.holder && decl != "" && decl != feature && s.ctx.subsetsFeature(s.holder, decl, feature) {
			if segment, indexed, ok := s.declaredSegment(decl, id); ok {
				return segment, indexed
			}
		}
	}
	if i < 0 {
		return source.NameText(feature), false
	}
	return indexedSegment(source.NameText(feature), i), true
}

// subsetsFeature reports whether holder's feature decl subsets its feature name,
// directly or through other features of the holder.
func (ctx *Context) subsetsFeature(holder *Instance, decl, name string) bool {
	seen := map[string]bool{name: true}
	queue := []string{name}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, feat := range ctx.subsettingFeaturesOf(holder, next) {
			if feat.Name == decl {
				return true
			}
			if !seen[feat.Name] {
				seen[feat.Name] = true
				queue = append(queue, feat.Name)
			}
		}
	}
	return false
}

// declaredSegment names the object id by the holder's feature decl: the name alone for one
// value, indexed by the object's position in a collection; false when decl does not hold it.
func (s *heldSegmenter) declaredSegment(decl string, id int64) (segment string, indexed, ok bool) {
	fv := s.holder.FeatureValues[decl]
	if fv == nil {
		return "", false, false
	}
	val := fv.HeldValue()
	if held, isObject := val.Object(); isObject {
		return source.NameText(decl), false, held == id
	}
	positions, ok := s.declared[decl]
	if !ok {
		positions = map[int64]int{}
		for j, element := range standingCollection(val) {
			if held, isObject := element.Object(); isObject {
				positions[held] = j
			}
		}
		if s.declared == nil {
			s.declared = map[string]map[int64]int{}
		}
		s.declared[decl] = positions
	}
	j, ok := positions[id]
	if !ok {
		return "", false, false
	}
	return indexedSegment(source.NameText(decl), j), true, true
}

// standingCollection returns the elements a collection value already holds,
// without materializing a lazy one; nil for a value that is no collection.
func standingCollection(val Value) []Value {
	switch {
	case val.Kind == ValSequence && val.Sequence() != nil:
		return standingElements(val)
	case val.Kind == ValSet && val.Set() != nil:
		return val.Set().Elements()
	}
	return nil
}

// heldObjects returns the identities a feature value denotes, a collection's
// elements included.
func heldObjects(val Value) []int64 {
	if id, ok := val.Object(); ok {
		return []int64{id}
	}
	var out []int64
	for _, element := range standingCollection(val) {
		if id, ok := element.Object(); ok {
			out = append(out, id)
		}
	}
	return out
}

// indexedSegment names a collection's element in a path: the feature's name
// indexed from 1, `wheels[2]`, as every surface reporting an object spells it.
func indexedSegment(name string, i int) string {
	return fmt.Sprintf("%s[%d]", name, i+1)
}

// carrierLabels names carriers as a diagnostic can quote them: the definition
// each is an object of, its identity, and the feature path telling two apart; one
// reached from a root its usage no longer denotes says so, as %instances lists it.
func (ctx *Context) carrierLabels(carriers []carrier) []string {
	out := make([]string, 0, len(carriers))
	for _, c := range carriers {
		inst := c.instance
		name := "object"
		if def := ctx.definitionOf(inst.Type); def != nil && def.Named() {
			name = def.Name
		}
		label := fmt.Sprintf("%s #%d", name, inst.ID)
		path := carrierPath(c, name)
		switch displaced := ctx.displacedRoot(c.root); {
		case displaced && len(c.features) != 0:
			label += fmt.Sprintf(" (%s of displaced #%d)", qualifiedText(path), c.root.ID)
		case displaced && len(path) != 0:
			label += " (displaced from " + qualifiedText(path) + ")"
		case displaced:
			label += " (displaced)"
		case len(path) != 0:
			label += " (" + qualifiedText(path) + ")"
		}
		out = append(out, label)
	}
	return out
}

// displacedRoot reports whether root is an object a later materialization of its
// usage displaced from the name: the usage records one occurrence, and this is not it.
func (ctx *Context) displacedRoot(root *Instance) bool {
	if root == nil || root.Type == nil {
		return false
	}
	if _, ok := root.Type.Decl.(*ast.Usage); !ok {
		return false
	}
	return ctx.registersOccurrence(root.Type) && !ctx.denotesOccurrence(root)
}

// qualifiedText spells walked feature names as a `::`-joined path in the
// notation, each quoted where its spelling needs it.
func qualifiedText(names []string) string {
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = source.NameText(name)
	}
	return strings.Join(parts, "::")
}

// carrierDeclaration is the name of the declaration a carrier materializes where
// it is not the definition it is an object of; empty where it is.
func carrierDeclaration(c carrier, definition string) string {
	if c.instance.Type != nil && c.instance.Type.Name != definition {
		return c.instance.Type.Name
	}
	return ""
}

// carrierPath names a carrier apart from its siblings: the features walked to
// it, ending in the declaration it materializes — which differs from the feature
// holding it when a collection gathers objects of several declarations.
func carrierPath(c carrier, definition string) []string {
	decl := carrierDeclaration(c, definition)
	if len(c.features) == 0 {
		if decl == "" {
			return nil
		}
		return []string{decl}
	}
	walked := append([]string(nil), c.features...)
	if decl != "" && walked[len(walked)-1] != decl {
		walked[len(walked)-1] = decl
	}
	return walked
}

// definitionOf is the definition objects of sym are objects of: sym itself when
// it declares one, else the nearest definition it specializes.
func (ctx *Context) definitionOf(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil {
		return nil
	}
	if _, ok := sym.Decl.(*ast.Definition); ok {
		return sym
	}
	for _, super := range ctx.model.semantics.AllSupertypes(sym) {
		if _, ok := super.Decl.(*ast.Definition); ok {
			return super
		}
	}
	return sym
}

// conditionReading is what one condition is read in: the features it may name, the object it is judged
// on, and the frames read, innermost last — frames, bindings, then the frame the body's steps left.
type conditionReading struct {
	activation       int64
	features         map[string]scopedExpr
	self, occurrence *Instance
	frames           []frame
	bindings         frame
	stepFrame        *frame
	// requirement says the check reading the condition is a requirement's, whose assumptions
	// imply what it requires; a constraint's bind no result (Condition.Body).
	requirement bool
}

// evalContext is an evaluation context reading env's features and frames from scope.
func (env conditionReading) evalContext(ctx *Context, scope *symbols.Scope) *EvalContext {
	ec := NewEvalContextIn(ctx, scope, env.self)
	ec.activation = env.activation
	ec.features = env.features
	for _, f := range env.frames {
		ec.pushFrame(f)
	}
	if env.bindings.vars != nil {
		ec.pushFrame(env.bindings)
	}
	if env.stepFrame != nil {
		ec.pushFrame(*env.stepFrame)
	}
	ec.beginCheck()
	return ec
}

// conditionHoldsAt evaluates one condition, an expression or a group holding when all its conditions do, negation
// last, in the state env.stepFrame left: a condition stating steps runs them first, replacing that frame for its group.
func (ctx *Context) conditionHoldsAt(cond Condition, env conditionReading) (bool, error) {
	if env.stepFrame != nil && (len(cond.Constraints) > 0 || cond.Steps != nil) {
		// A nested body is its own performance: the outer body's step frame
		// encloses it read-only, shadowed by its bindings and its own steps.
		env.frames = append(append([]frame{}, env.frames...), *env.stepFrame)
		env.stepFrame = nil
	}
	var bound []*Instance
	if cond.Bound != nil {
		var err error
		if bound, err = ctx.boundSubrequirements(cond, env); err != nil {
			return false, err
		}
	}
	for _, constraint := range cond.Constraints {
		env.features, env.bindings, env.frames = ctx.constraintScope(env.features, env.bindings, env.frames, constraint)
	}
	if cond.Steps != nil {
		left, err := ctx.runConstraintSteps(cond.Steps, env.features, env.self, env.frames, env.bindings)
		if err != nil {
			return false, err
		}
		env.stepFrame = &left
		if len(cond.Group) == 0 {
			return false, fmt.Errorf("%w: the body's steps leave it no result expression to evaluate", ErrNoValue)
		}
	}
	holds, err := ctx.scopedConditionHolds(cond, bound, env)
	if err != nil {
		return false, err
	}
	if cond.Negated {
		holds = !holds
	}
	return holds, nil
}

// scopedConditionHolds is conditionHoldsAt once env is the condition's own scope, before its negation.
func (ctx *Context) scopedConditionHolds(cond Condition, bound []*Instance, env conditionReading) (bool, error) {
	switch {
	case cond.Bound != nil:
		return ctx.boundSubrequirementsHold(cond, bound, env)
	case cond.Subrequirement != nil:
		return ctx.subrequirementHoldsAt(cond, env)
	case cond.Body, cond.Steps != nil && cond.Required:
		// A required body with steps is one performance, so it is one verdict wherever it is
		// nested; one only assumed is the conjunction of what it states, as at the top of a check.
		return ctx.bodyHoldsAt(cond.Group, cond.Negated, env)
	case cond.Steps != nil && env.requirement:
		// The conditions an assumed body's steps leave are read in turn, as at the top of a
		// check: under a requirement the first that fails is its verdict, a later one not
		// reached; a constraint's assumption stops nothing, so there each is read.
		for _, sub := range cond.Group {
			holds, err := ctx.conditionHoldsAt(sub, env)
			if err != nil || !holds {
				return false, err
			}
		}
		return true, nil
	case cond.Group != nil:
		holds := true
		for _, sub := range cond.Group {
			subHolds, err := ctx.conditionHoldsAt(sub, env)
			if err != nil {
				return false, err
			}
			holds = holds && subHolds
		}
		return holds, nil
	}
	return ctx.expressionHolds(cond, env)
}

// bodyHoldsAt is the verdict of a constraint body judged whole (Condition.Body), as the check
// reading it judges its conditions: a requirement's as an implication (checkHoldsAt), a
// constraint's on what the body requires, its assumptions read in order but binding no result
// (judgeConditions). A body `assert not` denies is read to its end, so a required condition
// after one that fails is still evaluated and its error is the body's.
func (ctx *Context) bodyHoldsAt(body []Condition, denied bool, env conditionReading) (bool, error) {
	if env.requirement {
		// Over no required condition it holds whatever its assumptions read, so they are not
		// evaluated (judgeConditions).
		if !requiresAny(body) {
			return true, nil
		}
		return ctx.checkHoldsAt(body, nil, denied, env, env.bindings)
	}
	verdict := true
	for _, sub := range body {
		holds, err := ctx.conditionHoldsAt(sub, env)
		if err != nil {
			return false, err
		}
		if !holds && sub.Required {
			if !denied {
				return false, nil
			}
			verdict = false
		}
	}
	return verdict, nil
}

// boundSubrequirementsHold is `allTrue` over the values of a bound subrequirement: one violated
// decides it whatever another, reaching no verdict, reads.
func (ctx *Context) boundSubrequirementsHold(cond Condition, bound []*Instance, env conditionReading) (bool, error) {
	holds := true
	var unjudged error
	for _, value := range bound {
		valueHolds, err := ctx.boundSubrequirementHolds(cond, value, env)
		if err != nil {
			unjudged = cmp.Or(unjudged, err)
			continue
		}
		holds = holds && valueHolds
	}
	if holds && unjudged != nil {
		return false, unjudged
	}
	return holds, nil
}

// expressionHolds is the Boolean a condition's own expression evaluates to in env.
func (ctx *Context) expressionHolds(cond Condition, env conditionReading) (bool, error) {
	ec := env.evalContext(ctx, cond.Scope)
	ec.occurrence = env.occurrence
	result, err := ec.reading(ctx.model.exprs).evalPayload(cond.ExprID)
	if err != nil {
		return false, err
	}
	if u := result.Undetermined(); u != nil {
		return false, fmt.Errorf("%w: condition is undetermined: %s", ErrNoValue, u.Reason())
	}
	result = soleElement(result)
	if result.Kind != ValConst || result.Const.Kind != semantics.ValBool {
		return false, fmt.Errorf("condition must evaluate to boolean, got %v", result.Kind)
	}
	return result.Const.Bool, nil
}

// subrequirementHoldsAt is a subrequirement's RequirementCheck::result within its container's
// check: `allTrue(assumptions()) implies allTrue(constraints())` over its group, true over no required one.
func (ctx *Context) subrequirementHoldsAt(cond Condition, env conditionReading) (bool, error) {
	return ctx.checkHoldsAt(cond.Group, nil, false, env, env.bindings)
}

// checkHoldsAt is a requirement check over two groups of conditions read in their own bindings: the
// assumptions of both implying the required conditions of both. own is read in ownBindings. A false
// assumption ends the reading; whole reads every required condition after one that fails.
func (ctx *Context) checkHoldsAt(group, own []Condition, whole bool, env conditionReading, ownBindings frame) (bool, error) {
	bindings := env.bindings
	env.requirement = true
	verdict := true
	for _, required := range []bool{false, true} {
		for i, sub := range slices.Concat(group, own) {
			if sub.Required != required {
				continue
			}
			env.bindings = bindings
			if i >= len(group) {
				env.bindings = ownBindings
			}
			holds, err := ctx.conditionHoldsAt(sub, env)
			if err != nil {
				return false, err
			}
			if holds {
				continue
			}
			if !required {
				return true, nil
			}
			if !whole {
				return false, nil
			}
			verdict = false
		}
	}
	return verdict, nil
}

// boundSubrequirements is the requirement objects the binding of a bound subrequirement yields in its
// container's check: those self holds for it, else the binding read in the container's environment.
func (ctx *Context) boundSubrequirements(cond Condition, env conditionReading) ([]*Instance, error) {
	feat := cond.Bound
	var value Value
	if ctx.heldBy(env.self, feat) {
		fv, err := env.self.GetFeatureValue(ctx, feat.Name)
		if err != nil {
			return nil, err
		}
		value = fv.HeldValue()
	} else {
		var err error
		ec := env.evalContext(ctx, feat.DefaultScope())
		if value, err = ec.reading(ctx.model.exprs).evalPayload(feat.DefaultValueID); err != nil {
			return nil, err
		}
	}
	if u := value.Undetermined(); u != nil {
		return nil, fmt.Errorf("%w: %s %s is undetermined: %s", ErrNoValue, requirementKeyword(cond.Subrequirement), feat.Name, u.Reason())
	}
	var out []*Instance
	for _, element := range elementsOf(value) {
		inst, ok := ctx.Instance(element.Instance)
		if element.Kind != ValInstance || !ok {
			return nil, fmt.Errorf("%s %s must be bound to requirements, got %s", requirementKeyword(cond.Subrequirement), feat.Name, FormatValue(element))
		}
		out = append(out, inst)
	}
	return out, nil
}

// heldBy reports whether self is an object holding feat, the feature of its type so named.
func (ctx *Context) heldBy(self *Instance, feat *EffectiveFeature) bool {
	if self == nil || feat.Name == "" {
		return false
	}
	fv, ok := self.FeatureValues[feat.Name]
	return ok && fv.Feature != nil && fv.Feature.Symbol == feat.Symbol
}

// boundSubrequirementHolds is the check of one value of a bound subrequirement: the conditions its
// declaration states and those of the value's own type, judged on the value.
func (ctx *Context) boundSubrequirementHolds(cond Condition, value *Instance, env conditionReading) (bool, error) {
	var own []Condition
	ownBindings := env.bindings
	if typ := value.Type; typ != nil && typ != cond.Subrequirement && !slices.Contains(ctx.model.semantics.AllSupertypes(cond.Subrequirement), typ) {
		own = ctx.conditionsOf(typ, ctx.chainMembers(typ, typ.OwnerScope))
		ownBindings = ctx.withSubjectNamesOf(typ, cond.Subrequirement, env.bindings)
	}
	env.self = value
	return ctx.checkHoldsAt(cond.Group, own, false, env, ownBindings)
}

// withSubjectNamesOf is bindings with the subject sub reads there bound also under the names typ,
// a requirement definition specializing sub's, gives the subject it redefines it by.
func (ctx *Context) withSubjectNamesOf(typ, sub *symbols.Symbol, bindings frame) frame {
	var subject Value
	bound := false
	for _, name := range ctx.subjectParameterNames(sub) {
		if subject, bound = bindings.lookup(name); bound {
			break
		}
	}
	if !bound {
		return bindings
	}
	vars := maps.Clone(bindings.vars)
	for _, name := range ctx.subjectParameterNames(typ) {
		if _, ok := vars[name]; !ok {
			vars[name] = subject
		}
	}
	return bindings.withVars(vars)
}

// negatedText renders what a negated element asserted and did not get: that not
// every required condition holds.
func negatedText(conds []Condition) string {
	var texts []string
	var only Condition
	for _, cond := range conds {
		if !cond.Required {
			continue
		}
		only = cond
		texts = append(texts, conditionLabel(cond))
	}
	if len(texts) == 1 {
		if only.Group == nil && only.Conflict == nil && only.Circular == nil && !only.Negated {
			return negatedConditionText(only.Expr)
		}
		return "not " + texts[0]
	}
	return "not (" + strings.Join(texts, " and ") + ")"
}

// conditionFeatures returns the features the conditions of sym may name: its
// own, the ones it inherits, and the ones a typed usage rebinds, which mask the
// declaration they redefine. A feature carrying no value maps to a nil
// expression, so naming it reports an uninitialized feature rather than an
// unresolved one.
func (ctx *Context) conditionFeatures(sym *symbols.Symbol) map[string]scopedExpr {
	features := ctx.FeaturesOf(sym)
	params := ctx.parameterFeatures(sym)
	if len(features)+len(params) == 0 {
		return nil
	}
	out := make(map[string]scopedExpr, len(features)+len(params))
	add := func(feat *EffectiveFeature) {
		if _, present := out[feat.Name]; feat.Name == "" || present {
			return
		}
		expr, valued := feat.DefaultValue, ctx.valueBinds(feat)
		if !valued {
			// A body governing over the inherited value supersedes it, so a
			// condition read without an object reports the feature
			// uninitialized rather than the value materializing replaces.
			expr = nil
		}
		out[feat.Name] = scopedExpr{expr: expr, scope: feat.DefaultScope(), decl: feat.DefaultDecl, held: feat.Symbol, owner: sym, valued: valued, fallback: feat.defaultIsFallback()}
	}
	for i := range features {
		add(&features[i])
	}
	for i := range params {
		add(&params[i])
	}
	return out
}

// constraintScope overlays a constraint usage's features, masking same-named ones in scope and in the run's
// frames: its arguments (`in v = v`) read the enclosing environment, its definition's defaults its own parameters.
func (ctx *Context) constraintScope(
	features map[string]scopedExpr, bindings frame, frames []frame, constraint *symbols.Symbol,
) (map[string]scopedExpr, frame, []frame) {
	own := ctx.conditionFeatures(constraint)
	if len(own) == 0 {
		return features, bindings, frames
	}
	enclosing := &conditionEnv{features: features, bindings: bindings, frames: frames, enclosing: true}
	out := make(map[string]scopedExpr, len(features)+len(own))
	for name, feat := range features {
		if feat.around == nil {
			feat.around = enclosing
		}
		out[name] = feat
	}
	inner := &conditionEnv{features: out, bindings: unmasked(bindings, own), frames: maskedFrames(frames, own)}
	if names, value, ok := ctx.subrequirementSubject(constraint, bindings); ok {
		vars := make(map[string]Value, len(inner.bindings.vars)+len(names))
		for name, v := range inner.bindings.vars {
			vars[name] = v
		}
		for _, name := range names {
			vars[name] = value
		}
		inner.bindings = inner.bindings.withVars(vars)
	}
	for name, feat := range own {
		feat.env = inner
		if isArgument(feat.decl) {
			feat.env = enclosing
		}
		out[name] = feat
	}
	return out, inner.bindings, inner.frames
}

// subrequirementSubject is the container's subject value a subrequirement owning no subject declaration
// binds under its inherited subject names (SysML v2 §7.21.2); ok is false otherwise or when it is unbound.
func (ctx *Context) subrequirementSubject(sub *symbols.Symbol, bindings frame) (names []string, value Value, ok bool) {
	if !ctx.model.semantics.IsSubrequirement(sub) {
		return nil, Value{}, false
	}
	if owned, _ := ctx.model.semantics.SubjectsOf(sub); len(owned) > 0 {
		return nil, Value{}, false
	}
	names = ctx.subjectParameterNames(sub)
	if len(names) == 0 {
		return nil, Value{}, false
	}
	for _, name := range ctx.subjectParameterNames(declaringType(sub)) {
		if value, ok := bindings.lookup(name); ok {
			return names, value, true
		}
	}
	return nil, Value{}, false
}

// isArgument reports whether a parameter value was written on a usage rather
// than on the definition declaring the parameter.
func isArgument(decl *symbols.Symbol) bool {
	if decl == nil || decl.OwnerScope == nil || decl.OwnerScope.Owner() == nil {
		return false
	}
	_, definition := decl.OwnerScope.Owner().Decl.(*ast.Definition)
	return !definition
}

// maskedFrames returns frames whose behavior runs and state machines pass over the names features
// declare, as a parameter masks a same-named feature around its usage; a constraint body's own
// frame is neither.
func maskedFrames[V any](frames []frame, features map[string]V) []frame {
	behavior := func(f frame) bool { return f.run != 0 || f.machine != nil }
	if !slices.ContainsFunc(frames, behavior) {
		return frames
	}
	out := slices.Clone(frames)
	for i := range out {
		if !behavior(out[i]) {
			continue
		}
		masked := make(map[string]bool, len(out[i].masked)+len(features))
		maps.Copy(masked, out[i].masked)
		for name := range features {
			masked[program.Canonical(out[i].aliases, name)] = true
		}
		out[i].masked = masked
	}
	return out
}

// unmasked returns bindings without the names features declare.
func unmasked(bindings frame, features map[string]scopedExpr) frame {
	masked := false
	for name := range bindings.vars {
		if _, ok := features[name]; ok {
			masked = true
			break
		}
	}
	if !masked {
		return bindings
	}
	out := make(map[string]Value, len(bindings.vars))
	for name, value := range bindings.vars {
		if _, ok := features[name]; !ok {
			out[name] = value
		}
	}
	return bindings.withVars(out)
}

// conditionLabel renders a condition as written, so a violation names the
// condition that failed, negation and grouping included.
func conditionLabel(cond Condition) string {
	if cond.Steps != nil {
		parts := make([]string, 0, len(cond.Group))
		for _, sub := range cond.Group {
			parts = append(parts, conditionLabel(sub))
		}
		if len(parts) == 0 {
			return "the body's steps"
		}
		text := "the body's steps then { " + strings.Join(parts, "; ") + " }"
		if cond.Negated {
			text = "not " + text
		}
		return text
	}
	if cond.Conflict != nil {
		return "conflicting result expression"
	}
	if cond.Circular != nil {
		return "require " + cond.Circular.Name
	}
	text := conditionText(cond.Expr)
	if cond.Group != nil {
		parts := make([]string, 0, len(cond.Group))
		for _, sub := range cond.Group {
			if cond.Subrequirement != nil && !sub.Required {
				continue
			}
			parts = append(parts, conditionLabel(sub))
		}
		text = "{ " + strings.Join(parts, "; ") + " }"
		if cond.Subrequirement != nil {
			text = requirementKeyword(cond.Subrequirement) + " " + cond.Subrequirement.Name + " " + text
		}
	}
	switch {
	case cond.Negated && cond.Group == nil:
		return negatedConditionText(cond.Expr)
	case cond.Negated:
		return "not " + text
	}
	return text
}

// ConditionText is the text a NoValueError names the expression n by.
func ConditionText(n ast.Node) string { return conditionText(n) }

// qualifiedNameText writes a qualified name as the notation does, each segment
// quoted when it needs quoting.
func qualifiedNameText(qn *ast.QualifiedName) string { return ast.QualifiedNameText(qn) }

// conditionPrinter renders a condition compactly, so a violation names the
// condition that failed rather than only the element that states it.
var conditionPrinter = ast.ExprPrinter{Unit: semantics.UnitExprText, Other: lower.ExprLabel}

func conditionText(n ast.Node) string { return conditionPrinter.Text(n) }

// negatedConditionText renders `not` over a condition's expression, grouping a
// binary one so the text reads back as the negation of the whole.
func negatedConditionText(expr ast.Node) string {
	return conditionText(&ast.OperatorExpr{Operator: ast.OpNot, Operands: []ast.Node{expr}})
}
