package repl

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// EvalModelValues evaluates every attribute value the model states, or those under
// name: a verdict per context, and an unresolved one per value that failed.
func (s *Session) EvalModelValues(name string) []Verdict {
	defer s.enter()()
	return s.modelValues(name)
}

// modelValues is EvalModelValues with the session already held.
func (s *Session) modelValues(name string) []Verdict {
	verdicts := s.modelValueVerdicts(name)
	if len(verdicts) > 0 {
		verdicts[0] = s.withTrace(verdicts[0])
	}
	return verdicts
}

func (s *Session) modelValueVerdicts(name string) []Verdict {
	docScopes := s.docScopes()
	if len(docScopes) == 0 {
		return []Verdict{unresolvedVerdict(name, "no declarations loaded")}
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return []Verdict{unresolvedVerdict(name, err.Error())}
	}
	var roots []*symbols.Symbol
	collect := func(sym *symbols.Symbol) {
		if ctx.ModelRoot(sym) {
			roots = append(roots, sym)
		}
	}
	if name == "" {
		for _, scope := range docScopes {
			scope.WalkDeclarations(collect)
		}
	} else {
		sym, _, lerr := s.lookupSymbol(name)
		if lerr != nil {
			return []Verdict{unresolvedVerdict(name, lerr.Error())}
		}
		if root, ok := ctx.ModelRootNamed(sym); ok {
			roots = append(roots, root)
		} else if sym.Scope != nil {
			sym.Scope.WalkDeclarations(collect)
		}
	}
	var verdicts []Verdict
	for _, root := range roots {
		verdicts = append(verdicts, s.rootValueVerdicts(ctx, root)...)
	}
	if len(verdicts) > 0 {
		return verdicts
	}
	if name != "" {
		return []Verdict{unresolvedVerdict(name, fmt.Sprintf("%s states no attribute value", name))}
	}
	return []Verdict{{Subject: "model values", Lines: []string{"✓ The model states no attribute value"}}}
}

// rootValueVerdicts reads the values one context holds: a verdict listing those
// evaluated, if any, then one for each that could not be.
func (s *Session) rootValueVerdicts(ctx *runtime.Context, root *symbols.Symbol) []Verdict {
	label := source.QualifiedNameText(ctx.QualifiedName(root))
	held := Verdict{Subject: label, Lines: []string{"✓ " + label}}
	var failed []Verdict
	fail := func(subject string, err error) {
		failed = append(failed, unevaluableVerdict(subject, subject, err, nil, ""))
	}
	err := ctx.ReadModelValues(root, func(read runtime.ModelValue) bool {
		subject := modelValueName(label, root, read.Path)
		if read.Err != nil {
			fail(subject, read.Err)
			return true
		}
		text := answered(subject, ctx, read.Value, formatValue(ctx, read.Value)).text
		held.Values = append(held.Values, NamedValue{Name: subject, Value: text})
		held.Lines = append(held.Lines, fmt.Sprintf("  %s = %s", subject, text))
		return true
	})
	if err != nil {
		fail(label, err)
	}
	if len(held.Values) == 0 {
		return failed
	}
	return append([]Verdict{held}, failed...)
}

// modelValueName spells the value at path as the expression that evaluates to it:
// `::` for a member of a definition, `.` below it and below a usage.
func modelValueName(label string, root *symbols.Symbol, path []string) string {
	if len(path) == 0 {
		return label
	}
	names := make([]string, len(path))
	for i, name := range path {
		names[i] = source.NameText(name)
	}
	if root.Kind.IsDefinition() {
		return objectPath(label+"::"+names[0], names[1:])
	}
	return objectPath(label, names)
}

// modelRead evaluates expr, when it names a value EvalModelValues reads, as its
// context holds it. Not ok for a context the session holds an object of.
func (s *Session) modelRead(ctx *runtime.Context, expr string) (evaluated, bool, error) {
	node, diags := parseExprAlone(expr)
	if node == nil || len(diags) > 0 {
		return evaluated{}, false, nil
	}
	var chained []ast.NameSegment
	if chain, ok := node.(*ast.FeatureChainExpr); ok {
		node, chained = ast.FeatureChainBase(chain)
	}
	qn := ast.AsQualifiedName(node)
	if qn == nil || qn.Global || ast.QualifiedNameHasChain(qn) || len(qn.Parts) < 2 {
		return evaluated{}, false, nil
	}
	owner := make([]string, len(qn.Parts)-1)
	for i, part := range qn.Parts[:len(owner)] {
		owner[i] = source.NameText(part.Text)
	}
	named, fqn, err := s.lookupSymbol(strings.Join(owner, "::"))
	if err != nil {
		return evaluated{}, false, nil
	}
	root, ok := ctx.ModelRootNamed(named)
	if !ok {
		return evaluated{}, false, nil
	}
	if inst, _ := s.objectNamed(fqn); inst != nil {
		return evaluated{}, false, nil
	}
	path := []string{qn.Parts[len(owner)].Text}
	for _, part := range chained {
		path = append(path, part.Text)
	}
	read, found, err := ctx.ReadModelValue(root, path)
	// A context no object can be made of leaves the member to its own declaration.
	if err != nil || !found {
		return evaluated{}, false, nil
	}
	ev, err := declaredAnswer(ctx, expr, read.Value, read.Err)
	return ev, true, err
}
