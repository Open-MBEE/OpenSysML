package passes

import (
	"fmt"
	"slices"
	"strings"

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
	// bodies are the document's body expressions, gathered once for the quick fixes.
	bodies []*ast.BodyExpr
	scopes map[*ast.BodyExpr]*symbols.Scope
}

type agreedPass struct {
	pass     Pass
	failures []source.Span
}

func newSpecificationTyping(ctx *Context, root *ast.RootNamespace) *specificationTyping {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	return &specificationTyping{ctx: ctx, root: root, byLevel: map[PassLevel][]source.Span{}}
}

// begun reports the second judging under way, starting it once the inferred typing has
// answered: until then p is only kept, to bring the second resolver and model to this point.
func (s *specificationTyping) begun(p Pass, name string, failures []source.Span) bool {
	if s.spec != nil {
		return true
	}
	if !s.ctx.Model().InferredTyping() {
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
	if s.failed && p.Level() > s.failedLevel && !elementScoped {
		return s.aroundFailures(p.Level(), diags)
	}
	s.spec.SetFailures(append(spansBelow(s.byLevel, p.Level()), failures...))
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
		} else if d.Severity == diag.SeverityError {
			d.Severity = diag.SeverityWarning
			d.Message += noteInferredTyping
		}
		out = append(out, d)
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

// aroundFailures rates as inferred each error of diags on an expression holding a finding
// of the specification's typing alone below level, which that typing never came to judge.
func (s *specificationTyping) aroundFailures(level PassLevel, diags []diag.Diagnostic) []diag.Diagnostic {
	failures := spansBelow(s.byLevel, level)
	out := make([]diag.Diagnostic, 0, len(diags))
	for _, d := range diags {
		if d.Severity == diag.SeverityError && slices.ContainsFunc(failures, func(f source.Span) bool {
			return encloses(d.Span, f) || encloses(f, d.Span)
		}) {
			d.Severity = diag.SeverityWarning
			d.Message += noteInferredTyping
		}
		out = append(out, d)
	}
	return out
}

// declareParameterFixes writes the inferred type on each untyped parameter of the
// innermost body expression around span.
func (s *specificationTyping) declareParameterFixes(span source.Span) []diag.Fix {
	body, scope := s.bodyAround(span)
	if scope == nil {
		return nil
	}
	var fixes []diag.Fix
	for _, param := range body.Params {
		if param.Type != nil || len(param.Relationships) > 0 || param.Name == "" {
			continue
		}
		sym, ok := scope.LookupLocal(param.Name)
		if !ok {
			continue
		}
		types := s.ctx.Model().BodyParameterElementTypes(sym)
		if len(types) != 1 {
			continue
		}
		typeName := s.nameFrom(scope, types[0])
		if typeName == "" {
			continue
		}
		fixes = append(fixes, diag.Fix{
			Title: fmt.Sprintf("Declare `%s : %s`", param.Name, typeName),
			Edits: []diag.Edit{diag.Insert(param.Span.Offset+param.Span.Len, " : "+typeName)},
		})
	}
	return fixes
}

// bodyAround is the innermost body expression around span and the scope it declares into.
func (s *specificationTyping) bodyAround(span source.Span) (*ast.BodyExpr, *symbols.Scope) {
	if s.scopes == nil {
		s.scopes = map[*ast.BodyExpr]*symbols.Scope{}
		ast.Inspect(s.root, func(n ast.Node) bool {
			if b, ok := n.(*ast.BodyExpr); ok {
				s.bodies = append(s.bodies, b)
			}
			return true
		})
		bodyScopes(s.ctx.Index.DocumentRoot(s.ctx.Name), s.scopes)
	}
	var body *ast.BodyExpr
	for _, b := range s.bodies {
		if encloses(b.Span(), span) {
			body = b
		}
	}
	return body, s.scopes[body]
}

// nameFrom is a name sym resolves by from scope: its own where that reaches it, else
// its qualified name; empty where neither does.
func (s *specificationTyping) nameFrom(scope *symbols.Scope, sym *symbols.Symbol) string {
	resolver := s.ctx.Resolver()
	if found, ok := resolver.LookupName(scope, sym.Name); ok && found == sym {
		return source.NameText(sym.Name)
	}
	fqn := s.ctx.Index.GetFQN(sym)
	if fqn == "" {
		return ""
	}
	segments := strings.Split(fqn, "::")
	if found, ok := resolver.ResolveSegments(scope, segments...); !ok || found != sym {
		return ""
	}
	return fqn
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
