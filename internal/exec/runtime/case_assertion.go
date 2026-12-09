package runtime

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// caseAssertions holds what a case's flow decided of the assertions its
// successions order, each judged where the token reached it (SysML v2 §7.20.3).
type caseAssertions struct {
	shape *loadedCalc
	// judged are the verdicts by asserting member, one per required condition.
	judged map[ast.Node][]AnalysisVerdict
}

// judgeAssertions makes the run about to start record its ordered assertions as
// verdicts for a report; a case run for its value keeps a violation as its error.
func (start *calcUsageStart) judgeAssertions() {
	if perfs := start.host.perfs; perfs != nil {
		perfs.root.assertions = &caseAssertions{shape: start.shape, judged: make(map[ast.Node][]AnalysisVerdict)}
	}
}

// caseUsageRun is calcUsageRun for a run whose assertion verdicts are reported.
func (ctx *Context) caseUsageRun(reader *EvalContext, sym *symbols.Symbol) (*calcRun, error) {
	start, run, err := ctx.beginCalcUsage(reader, sym)
	if err != nil || run != nil {
		return run, err
	}
	start.judgeAssertions()
	return ctx.finishCalcUsageRun(start)
}

// clone copies the verdicts for a snapshot, nil staying nil.
func (a *caseAssertions) clone() *caseAssertions {
	if a == nil {
		return nil
	}
	judged := make(map[ast.Node][]AnalysisVerdict, len(a.judged))
	for node, verdicts := range a.judged {
		judged[node] = slices.Clone(verdicts)
	}
	return &caseAssertions{shape: a.shape, judged: judged}
}

// unreachedAssertion is why an ordered assertion the flow never reached is undecided.
const unreachedAssertion = "the flow did not reach the assertion"

// judge checks the assertion against the values in reach where the flow stands, occurrence
// the performance the case is by then; a later reach keeps each condition's graver verdict.
func (a *caseAssertions) judge(ctx *Context, ec *EvalContext, occurrence *Instance, s lower.Assert) {
	check := conditionCheck{
		sym: a.shape.Sym, kind: a.shape.Kind, what: "assertion",
		element: a.shape.Name, self: ec.self, frames: slices.Clone(ec.frames),
		occurrence: occurrence,
	}
	member := scopedMember{node: s.Node, scope: s.Scope}
	var verdicts []AnalysisVerdict
	for _, cond := range ctx.requiredCaseConditions(member) {
		verdicts = append(verdicts, ctx.assertionVerdict(check, cond))
	}
	if empty, ok := ctx.emptyAssertion(member, len(verdicts), ""); ok {
		verdicts = append(verdicts, empty)
	}
	earlier, reached := a.judged[s.Node]
	if !reached {
		a.judged[s.Node] = verdicts
		return
	}
	for i := range verdicts {
		if i < len(earlier) && verdictGravity(verdicts[i].Status) > verdictGravity(earlier[i].Status) {
			earlier[i] = verdicts[i]
		}
	}
}

// requiredCaseConditions are the conditions member requires of the case, assumptions left out.
func (ctx *Context) requiredCaseConditions(member scopedMember) []Condition {
	var required []Condition
	for _, cond := range ctx.caseMemberConditions(member) {
		if cond.Required {
			required = append(required, cond)
		}
	}
	return required
}

// emptyAssertion is the undecided verdict of an asserted constraint stating no condition, whose
// result has no value to hold true (KerML 7.4.9.2); detail replaces that reason when not empty.
func (ctx *Context) emptyAssertion(member scopedMember, stated int, detail string) (AnalysisVerdict, bool) {
	sym, required, ok := checkedConstraint(member)
	if !ok || !required || stated > 0 {
		return AnalysisVerdict{}, false
	}
	verdict := AnalysisVerdict{Kind: "assertion", Name: "constraint", Status: VerdictUndecided, Detail: detail}
	if sym.Named() {
		verdict.Name, verdict.Symbol = sym.Name, sym
	}
	if detail == "" {
		check := conditionCheck{sym: sym, kind: "constraint", what: "assertion", element: verdict.Name}
		verdict.Detail = check.noResultValue("the constraint declares no condition").Error()
	}
	return verdict, true
}

// verdictGravity orders the statuses by what a repeated check reports: a
// violation over a check that could not be evaluated, either over one that held.
func verdictGravity(status VerdictStatus) int {
	switch status {
	case VerdictNotSatisfied:
		return 2
	case VerdictUndecided:
		return 1
	default:
		return 0
	}
}

// assertionVerdict is the verdict of one asserted condition of a case.
func (ctx *Context) assertionVerdict(check conditionCheck, cond Condition) AnalysisVerdict {
	name, named := assertionName(cond)
	verdict := ctx.analysisVerdict("assertion", name, check, []Condition{cond})
	verdict.Symbol = named
	return verdict
}

// positionalAssertions are the verdicts the run's flow reached for the asserting
// member, and whether the flow orders it at all, so is judged there alone.
func (run *calcRun) positionalAssertions(node ast.Node) (verdicts []AnalysisVerdict, reached, ordered bool) {
	if run.perf != nil && run.perf.assertions != nil {
		verdicts, reached = run.perf.assertions.judged[node]
	}
	return verdicts, reached, reached || run.shape.ordersAssertion(node)
}

// ordersAssertion reports whether the flow the case's body states performs the
// asserting member as a step.
func (shape *loadedCalc) ordersAssertion(node ast.Node) bool {
	for _, step := range shape.Steps {
		block, ok := step.(lower.Block)
		if !ok || block.Graph == nil {
			continue
		}
		for _, stmt := range block.Graph.BodyOf(nodeID(block.Graph, node)) {
			if _, asserts := stmt.(lower.Assert); asserts {
				return true
			}
		}
	}
	return false
}
