package passes

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	// noteInferredTyping marks a finding only the element types OpenSysML infers make.
	noteInferredTyping = " (judged by the element type OpenSysML infers for a collection operation, which the specification types Anything)"
	// noteSpecificationTyping marks a finding only the inferred element types avoid.
	noteSpecificationTyping = " (accepted only by the element type OpenSysML infers for a collection operation, an extension: the specification types it Anything)"
)

// specificationTyping judges a document a second time under the typing the specification
// states for collection operations, telling a finding of both from one of either alone.
type specificationTyping struct {
	ctx, spec   *Context
	root        *ast.RootNamespace
	failed      bool
	failedLevel PassLevel
	byLevel     map[PassLevel][]source.Span
	// agreed are the passes run before the inferred typing answered anything, whose
	// findings the two typings share.
	agreed []agreedPass
	// bodies and chains are the document's body expressions and feature chains,
	// gathered once for the quick fixes.
	bodies []*ast.BodyExpr
	chains []*ast.FeatureChainExpr
	scopes map[*ast.BodyExpr]*symbols.Scope
	// answered is the model's count of inferred answers before this document, or zero for
	// one applying a collection operation, which a memoized answer is not counted for again.
	answered int
}

type agreedPass struct {
	pass     Pass
	failures []source.Span
}

func newSpecificationTyping(ctx *Context, root *ast.RootNamespace) *specificationTyping {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	s := &specificationTyping{ctx: ctx, root: root, byLevel: map[PassLevel][]source.Span{}}
	if !appliesCollectionOperation(root) {
		s.answered = ctx.Model().InferredAnswers()
	}
	return s
}

// appliesCollectionOperation reports a body expression, `xs.{…}`, `xs.?{…}` or `xs->f …`.
func appliesCollectionOperation(root *ast.RootNamespace) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.BodyExpr, *ast.CollectExpr, *ast.SelectExpr:
			found = true
		case *ast.InvocationExpr:
			found = found || e.Operand != nil
		}
		return !found
	})
	return found
}

// begun reports the second judging under way, starting it once the inferred typing has
// answered: until then p is only kept, to bring the second resolver and model to this point.
func (s *specificationTyping) begun(p Pass, name string, failures []source.Span) bool {
	if s.spec != nil {
		return true
	}
	if s.ctx.Model().InferredAnswers() == s.answered {
		s.agreed = append(s.agreed, agreedPass{p, failures})
		return false
	}
	s.spec = s.ctx.Specification()
	for _, earlier := range s.agreed {
		s.spec.SetFailures(earlier.failures)
		earlier.pass.Run(s.spec, name, s.root)
	}
	s.agreed = nil
	return true
}

// reconcile runs p under the specification's typing and returns diags, p's findings under
// the inferred typing, with those of one reading alone marked and rated as such.
func (s *specificationTyping) reconcile(p Pass, name string, failures []source.Span, diags []diag.Diagnostic) []diag.Diagnostic {
	if !s.begun(p, name, failures) {
		return diags
	}
	_, elementScoped := p.(ElementScoped)
	// Past a finding of the specification's typing alone, p under it only confirms
	// the errors it shares; what it adds follows from that finding and is dropped.
	below := spansBelow(s.byLevel, p.Level())
	confirming := s.failed && p.Level() > s.failedLevel && !elementScoped
	if confirming && !slices.ContainsFunc(diags, func(d diag.Diagnostic) bool {
		return d.Severity == diag.SeverityError && around(below, d.Span)
	}) {
		return diags
	}
	s.spec.SetFailures(append(below, failures...))
	specified := p.Run(s.spec, name, s.root)
	s.spec.SetFailures(nil)

	type finding struct {
		code string
		span source.Span
	}
	unmatched := map[finding]int{}
	for _, d := range specified {
		unmatched[finding{d.Code, d.Span}]++
	}
	out := make([]diag.Diagnostic, 0, len(diags))
	for _, d := range diags {
		key := finding{d.Code, d.Span}
		if unmatched[key] > 0 {
			unmatched[key]--
		} else if d.Severity == diag.SeverityError && (!confirming || around(below, d.Span)) {
			d.Severity = diag.SeverityWarning
			d.Message += noteInferredTyping
		}
		out = append(out, d)
	}
	if confirming {
		return out
	}
	matched := map[finding]int{}
	for _, d := range diags {
		matched[finding{d.Code, d.Span}]++
	}
	for _, d := range specified {
		key := finding{d.Code, d.Span}
		if matched[key] > 0 {
			matched[key]--
			continue
		}
		if d.Blocking() {
			s.byLevel[p.Level()] = append(s.byLevel[p.Level()], d.Span)
			if !s.failed || p.Level() < s.failedLevel {
				s.failedLevel = p.Level()
			}
			s.failed = true
		}
		if d.Severity == diag.SeverityError && !s.ctx.Options.Conformance.IsStrict() {
			d.Severity = diag.SeverityWarning
		}
		d.Message += noteSpecificationTyping
		d.Fixes = append(d.Fixes, s.declareParameterFixes(d.Span)...)
		out = append(out, d)
	}
	return out
}

// around reports span on an expression holding one of failures, or held by one.
func around(failures []source.Span, span source.Span) bool {
	return slices.ContainsFunc(failures, func(f source.Span) bool {
		return encloses(span, f) || encloses(f, span)
	})
}

// declareParameterFixes writes the inferred type on the untyped body parameter a member
// read at span goes through, else on each one of the body expressions around span.
func (s *specificationTyping) declareParameterFixes(span source.Span) []diag.Fix {
	bodies := s.bodiesAround(span)
	read := s.readThrough(span)
	var fixes []diag.Fix
	for i := len(bodies) - 1; i >= 0; i-- {
		declares := false
		for _, param := range bodies[i].Params {
			if read != "" && param.Name != read {
				continue
			}
			declares = true
			if fix, ok := s.declareFix(bodies[i], param); ok {
				fixes = append(fixes, fix)
			}
		}
		if read != "" && declares {
			break
		}
	}
	return fixes
}

// declareFix writes on param of body the one type inferred for it, where it has none.
func (s *specificationTyping) declareFix(body *ast.BodyExpr, param ast.BodyParam) (diag.Fix, bool) {
	scope := s.scopes[body]
	if scope == nil || param.Type != nil || len(param.Relationships) > 0 || param.Name == "" {
		return diag.Fix{}, false
	}
	sym, ok := scope.LookupLocal(param.Name)
	if !ok {
		return diag.Fix{}, false
	}
	types := s.ctx.Model().BodyParameterElementTypes(sym)
	if len(types) != 1 {
		return diag.Fix{}, false
	}
	typeName := s.nameFrom(scope, types[0])
	if typeName == "" {
		return diag.Fix{}, false
	}
	return diag.Fix{
		Title: fmt.Sprintf("Declare `%s : %s`", source.NameText(param.Name), typeName),
		Edits: []diag.Edit{diag.Insert(param.Span.Offset+param.Span.Len, " : "+typeName)},
	}, true
}

// readThrough is the bare name a feature chain holding span as a member starts from.
func (s *specificationTyping) readThrough(span source.Span) string {
	var operand ast.Node
	for _, chain := range s.chains {
		if chain.Member != nil && encloses(chain.Member.Span(), span) {
			operand = chain.Operand
		}
	}
	for {
		switch n := operand.(type) {
		case *ast.FeatureChainExpr:
			operand = n.Operand
		case *ast.FeatureReference:
			if n.Name != nil && len(n.Name.Parts) == 1 {
				return n.Name.Parts[0].Text
			}
			return ""
		default:
			return ""
		}
	}
}

// bodiesAround are the body expressions around span, outermost first.
func (s *specificationTyping) bodiesAround(span source.Span) []*ast.BodyExpr {
	if s.scopes == nil {
		s.scopes = map[*ast.BodyExpr]*symbols.Scope{}
		ast.Inspect(s.root, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BodyExpr:
				s.bodies = append(s.bodies, n)
			case *ast.FeatureChainExpr:
				s.chains = append(s.chains, n)
			}
			return true
		})
		bodyScopes(s.ctx.Index.DocumentRoot(s.ctx.Name), s.scopes)
	}
	var around []*ast.BodyExpr
	for _, b := range s.bodies {
		if encloses(b.Span(), span) {
			around = append(around, b)
		}
	}
	return around
}

// nameFrom is a name sym resolves by from scope, as notation writes it: its own where
// that reaches it, else its qualified name; empty where neither does.
func (s *specificationTyping) nameFrom(scope *symbols.Scope, sym *symbols.Symbol) string {
	resolver := s.ctx.Resolver()
	if found, ok := resolver.LookupName(scope, sym.Name); ok && found == sym {
		return source.NameText(sym.Name)
	}
	segments := symbols.NameChain(sym)
	if found, ok := resolver.ResolveSegments(scope, segments...); !ok || found != sym {
		return ""
	}
	return source.QualifiedNameOf(segments)
}

// encloses reports outer covering inner.
func encloses(outer, inner source.Span) bool {
	return outer.Offset <= inner.Offset && inner.Offset+inner.Len <= outer.Offset+outer.Len
}

// bodyScopes fills into with the scope each body expression at or below scope declares into.
func bodyScopes(scope *symbols.Scope, into map[*ast.BodyExpr]*symbols.Scope) {
	if scope == nil {
		return
	}
	if b, ok := scope.Node().(*ast.BodyExpr); ok {
		into[b] = scope
	}
	for _, child := range scope.Children() {
		bodyScopes(child, into)
	}
}
