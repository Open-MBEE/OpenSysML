package passes

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Reference messages of the feature-conformance rules (KerML 8.3.3.3).
const (
	msgDirectionConformance  = "Redefining feature must have a compatible direction"
	msgUniquenessConformance = "Subsetting/redefining feature cannot be nonunique if subsetted/redefined feature is unique"
	msgParameterTypeConflict = "Redefining parameter must have a type related to the redefined parameter's"
	msgConstancyConformance  = "Subsetting/redefining feature must be constant if subsetted/redefined feature is constant"
)

// RedefinitionConformancePass reports the feature-conformance rules a subsetting
// or redefinition breaks: direction, uniqueness and constancy (KerML 8.3.3.3).
// The predicates live in semantics; this pass only locates and words them.
type RedefinitionConformancePass struct{}

func (RedefinitionConformancePass) Level() PassLevel { return LevelConstraint }

func (RedefinitionConformancePass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	rc := &redefinitionConformanceChecker{
		model:         ctx.Model(),
		seen:          make(map[*symbols.Symbol]bool),
		directionOnly: false,
	}
	rc.walk(rootScope)
	return rc.diags
}

// RedefinitionDirectionPass reports direction conformance, and a behavior parameter's type
// conformance to the parameter it redefines, as typing properties.
type RedefinitionDirectionPass struct{}

func (RedefinitionDirectionPass) Level() PassLevel { return LevelType }

func (RedefinitionDirectionPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	rc := &redefinitionConformanceChecker{
		model:         ctx.Model(),
		seen:          make(map[*symbols.Symbol]bool),
		directionOnly: true,
	}
	rc.walk(rootScope)
	return rc.diags
}

type redefinitionConformanceChecker struct {
	model         *semantics.Model
	seen          map[*symbols.Symbol]bool
	diags         []diag.Diagnostic
	directionOnly bool
}

// walk visits every symbol of the subtree once, including anonymous members.
func (rc *redefinitionConformanceChecker) walk(scope *symbols.Scope) {
	if scope == nil {
		return
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym == nil || rc.seen[sym] {
			return true
		}
		rc.seen[sym] = true
		rc.check(sym)
		rc.walk(sym.Scope)
		return true
	})
}

func (rc *redefinitionConformanceChecker) check(sym *symbols.Symbol) {
	for _, v := range rc.model.ConformanceViolations(sym) {
		if !rc.ownsViolation(v.Kind) {
			continue
		}
		msg, code := conformanceMessage(v.Kind)
		if msg == "" || v.Ref == nil {
			continue
		}
		switch {
		case v.Kind == semantics.ViolationParameterType:
			msg = parameterTypeMessage(v)
		case v.Kind == semantics.ViolationDirection && v.Position > 0:
			msg = positionalDirectionMessage(v)
		}
		rc.diags = append(rc.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     v.Ref.Span(),
			Message:  msg,
			Code:     code,
			Source:   "constraint",
		})
	}
}

func (rc *redefinitionConformanceChecker) ownsViolation(
	kind semantics.ConformanceViolationKind,
) bool {
	typing := kind == semantics.ViolationDirection || kind == semantics.ViolationParameterType
	return typing == rc.directionOnly
}

func conformanceMessage(kind semantics.ConformanceViolationKind) (msg, code string) {
	switch kind {
	case semantics.ViolationDirection:
		return msgDirectionConformance, "redefinition-direction-conformance"
	case semantics.ViolationParameterType:
		return msgParameterTypeConflict, "parameter-redefinition-type-conflict"
	case semantics.ViolationUniqueness:
		return msgUniquenessConformance, "subsetting-uniqueness-conformance"
	case semantics.ViolationConstancy:
		return msgConstancyConformance, "subsetting-constancy-conformance"
	}
	return "", ""
}

// parameterTypeMessage names the two parameters of a type conflict and the types that disagree.
func parameterTypeMessage(v semantics.ConformanceViolation) string {
	types := make([]string, len(v.FeatureTypes))
	for i, t := range v.FeatureTypes {
		types[i] = t.Name
	}
	feature := "the parameter"
	if v.Feature.Named() {
		feature = v.Feature.Name
	}
	return fmt.Sprintf("%s: %s is typed by %s, %s by %s", msgParameterTypeConflict,
		feature, strings.Join(types, ", "), symbols.FQNOf(v.Target), v.TargetType.Name)
}

// positionalDirectionMessage names the parameter a positional redefinition conflicts with,
// which no clause of the reported parameter names, and how to restate or reorder around it.
func positionalDirectionMessage(v semantics.ConformanceViolation) string {
	feature := "this parameter"
	if v.Feature.Name != "" {
		feature = v.Feature.Name
	}
	direction := "undirected"
	if usage, ok := v.Feature.Decl.(*ast.Usage); ok && usage.Direction != ast.DirNone {
		direction = usage.Direction.String()
	}
	target := symbols.FQNOf(v.Target)
	name := source.NameText(v.Target.Name)
	restate := fmt.Sprintf("restate %s before it (`%s :>> %s;`)", name, v.TargetDirection, name)
	if v.Target.Name == "" {
		target = "a parameter"
		if v.Target.OwnerScope != nil && v.Target.OwnerScope.Owner() != nil {
			target += " of " + symbols.FQNOf(v.Target.OwnerScope.Owner())
		}
		restate = fmt.Sprintf("declare an `%s` parameter before it", v.TargetDirection)
	}
	return fmt.Sprintf("%s: %s %s is parameter %d, which redefines %s %s by position; %s, reorder the parameters, or match its direction",
		msgDirectionConformance, direction, feature, v.Position, v.TargetDirection, target, restate)
}
