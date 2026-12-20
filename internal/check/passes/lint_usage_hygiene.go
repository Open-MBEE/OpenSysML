package passes

import (
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CodeUntypedUsage marks a named usage that states no type, subsetting or redefinition.
const CodeUntypedUsage = "untyped-usage"

// CodeUnusedParameter marks an input parameter of a behavior definition that
// no name written in the definition's body spells.
const CodeUnusedParameter = "unused-parameter"

// typedUsageKeywords are the usages a model is expected to type, by the keyword of
// their kind: the others take their meaning from where they are written.
var typedUsageKeywords = map[string]ast.UsageKind{
	"part": ast.UsagePart, "item": ast.UsageItem, "attribute": ast.UsageAttribute,
	"port": ast.UsagePort, "action": ast.UsageAction, "state": ast.UsageState,
}

// checkTyping reports a named usage declaring nothing that says what it is.
func (c *hygieneLint) checkTyping(scope *symbols.Scope, u *ast.Usage) {
	name, span := calledBy(u.Ident)
	if kind, ok := typedUsageKeywords[u.Keyword]; !ok || kind != u.Kind || name == "" || len(u.Relationships) > 0 || impliesItsType(u) {
		return
	}
	// A user-defined keyword of semantic metadata (`#logical part p;`) specializes its base type.
	if len(u.Prefixes) > 0 {
		if sym := scope.MemberDeclaring(u); sym == nil || len(c.ctx.Model().SemanticMetadataBases(sym)) > 0 {
			return
		}
	}
	c.reportUntyped(u.Keyword, name, span)
}

func (c *hygieneLint) reportUntyped(keyword, name string, span source.Span) {
	c.report(CodeUntypedUsage, span, nil,
		"%s %s states no type, subsetting or redefinition; type it by a definition, or subset or redefine a feature",
		keyword, name)
}

// impliesItsType reports a usage whose place or statement says what it is with
// no clause written: a parameter, a variant, a prefixed or statement action.
func impliesItsType(u *ast.Usage) bool {
	if u.Direction != ast.DirNone || u.IsVariant || u.IsEnd || u.PrefixKeyword != "" || u.IsResult {
		return true
	}
	// `action a accept S;` holds its statement as a member with no body written.
	return u.Kind == ast.UsageAction && (u.Value != nil || u.IsAccept || u.IsActionNode || u.IsTerminate ||
		u.IsBodyParameter || !u.HasBody && len(u.Members) > 0)
}

// parameterizedDefinitions are the definitions of behaviors, whose input
// parameters their bodies are expected to read.
var parameterizedDefinitions = map[ast.DefinitionKind]bool{
	ast.DefAction: true, ast.DefCalc: true, ast.DefConstraint: true, ast.DefRequirement: true,
	ast.DefConcern: true, ast.DefCase: true, ast.DefAnalysisCase: true, ast.DefVerificationCase: true,
	ast.DefUseCase: true,
}

// checkParameters reports the input parameters of a behavior definition no name in its body
// spells; an abstract definition, or one declaring parameters alone, states a signature.
func (c *hygieneLint) checkParameters(def *ast.Definition) {
	if !parameterizedDefinitions[def.Kind] || def.IsAbstract {
		return
	}
	var params []*ast.Usage
	implemented := false
	for _, member := range def.Members {
		switch m := kit.UnwrapMembership(member).(type) {
		case *ast.Usage:
			switch {
			case m.Kind == ast.UsageMetadata, m.Kind == ast.UsageActor, m.Kind == ast.UsageStakeholder:
			case m.Direction == ast.DirNone && !m.IsResult:
				implemented = true
			default:
				if readParameter(m) {
					params = append(params, m)
				}
				// A value given to a parameter or the result is something computed.
				implemented = implemented || m.Value != nil
			}
		case *ast.SubjectMember:
			// The subject is a parameter too: only a value given to it is something computed.
			implemented = implemented || m.BindingExpr != nil
		case *ast.Documentation, *ast.Comment, *ast.TextualRepresentation, *ast.Import, *ast.Alias:
		default:
			implemented = true
		}
	}
	if !implemented {
		return
	}
	for _, param := range params {
		name, span := calledBy(param.Ident)
		if spelled(def, param) {
			continue
		}
		c.report(CodeUnusedParameter, span, nil,
			"%s parameter %s of %s %s is named nowhere in its body; use it or remove it",
			param.Direction, name, definitionNoun(def), definitionLabel(def))
	}
}

// readParameter reports a named `in` or `inout` parameter declared anew: one
// that redefines a parameter keeps a signature it did not choose.
func readParameter(u *ast.Usage) bool {
	if u.Direction != ast.DirIn && u.Direction != ast.DirInOut || u.IsResult {
		return false
	}
	if name, _ := calledBy(u.Ident); name == "" {
		return false
	}
	for _, rel := range u.Relationships {
		if rel != nil && rel.Kind == ast.RelRedefines {
			return false
		}
	}
	return true
}

// definitionLabel is the name a message calls def by, or a stand-in for none.
func definitionLabel(def *ast.Definition) string {
	if name, _ := calledBy(def.Ident); name != "" {
		return name
	}
	return "(unnamed)"
}

// spelled reports whether a name written in def outside param's own declaration
// has a segment spelling param's name or short name.
func spelled(def *ast.Definition, param *ast.Usage) bool {
	found := false
	for _, member := range def.Members {
		if found {
			break
		}
		ast.Inspect(member, func(n ast.Node) bool {
			if found || n == ast.Node(param) {
				return false
			}
			if qn, ok := n.(*ast.QualifiedName); ok {
				for _, part := range qn.Parts {
					if part.Text != "" && (part.Text == param.Ident.Name || part.Text == param.Ident.ShortName) {
						found = true
					}
				}
			}
			return !found
		})
	}
	return found
}
