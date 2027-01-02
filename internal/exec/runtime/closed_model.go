package runtime

import (
	"errors"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ShapeOf is the effective features of element as a closed model states them (lower.Shapes).
func (ctx *Context) ShapeOf(element *symbols.Symbol) []lower.ShapeFeature {
	features := ctx.FeaturesOf(element)
	if len(features) == 0 {
		return nil
	}
	out := make([]lower.ShapeFeature, len(features))
	for i := range features {
		f := &features[i]
		out[i] = lower.ShapeFeature{
			Name:                  f.Name,
			Symbol:                f.Symbol,
			Owner:                 f.OwnerType,
			Type:                  f.Type,
			Multiplicity:          f.Multiplicity,
			MultiplicityDefaulted: f.MultiplicityDefaulted,
			Value:                 f.DefaultValue,
			ValueDecl:             f.DefaultDecl,
			ValueScope:            f.DefaultScope(),
			HoldsSet:              f.HoldsSet,
			Unique:                f.Unique,
			YieldsToBinding:       f.YieldsToBinding,
		}
	}
	return out
}

// RelationsOf is how element, a type or a feature, stands to the model's other elements as
// a closed model states it (lower.Content). It states the member under a name where the
// semantic model's answer is not the first its generals and the feature it references give.
func (c *closedContent) RelationsOf(element *symbols.Symbol) (lower.ElementRelations, bool) {
	if element == nil || !element.Kind.IsDefinition() && !element.Kind.IsFeature() {
		return lower.ElementRelations{}, false
	}
	sem := c.model.semantics
	out := lower.ElementRelations{
		Specializes:     sem.DirectSupertypes(element),
		References:      sem.ReferencedFeature(element),
		Redefines:       sem.DirectRedefinedFeatures(element),
		CompleteMembers: c.memberCycles.cyclic(sem, element),
	}
	sources := out.Specializes
	if out.References != nil {
		sources = append(slices.Clip(sources), out.References)
	}
	if element.OwnerScope != nil {
		if owner := element.OwnerScope.OwningElement(); owner != nil && (owner.Kind.IsDefinition() || owner.Kind.IsFeature()) {
			out.Owner = owner
		}
	}
	// A name it does not inherit from a general that has it is stated as having no member.
	for _, name := range sem.MemberNames(element) {
		found, _ := sem.LookupMember(element, name)
		if out.CompleteMembers {
			if found != nil {
				out.Members = append(out.Members, lower.NamedMember{Name: name, Member: found})
			}
			continue
		}
		var inherited *symbols.Symbol
		for _, source := range sources {
			if inherited, _ = sem.LookupMember(source, name); inherited != nil {
				break
			}
		}
		if found != inherited {
			out.Members = append(out.Members, lower.NamedMember{Name: name, Member: found})
		}
	}
	return out, true
}

// TraitsOf is what a type or a feature is declared or classified as, as a closed model
// states it (lower.Content).
func (ctx *Context) TraitsOf(element *symbols.Symbol) lower.ElementTraits {
	sem := ctx.model.semantics
	out := lower.ElementTraits{
		Abstract:        symbols.IsAbstract(element),
		Enumeration:     semantics.IsEnumeration(element),
		Literals:        sem.EnumeratedValuesOf(element),
		LiteralOf:       semantics.EnumerationOwning(element),
		Variation:       sem.IsVariationFeature(element),
		Variants:        sem.VariantsOf(element),
		VariantOf:       sem.VariationPointOwning(element),
		ConnectorObject: sem.IsConnectorObjectUsage(element),
		Unions:          sem.UnioningTypes(element),
	}
	if out.LiteralOf != nil {
		if out.LiteralValue = semantics.LiteralValue(element); out.LiteralValue != nil {
			out.LiteralScope = DeclScope(element)
		}
	}
	if !element.IsFeature() {
		return out
	}
	out.Direction = sem.EffectiveDirection(element.Owner(), element)
	out.Reference = semantics.IsReferenceUsage(element)
	out.End = semantics.IsEndFeature(element)
	out.Parameter = semantics.IsParameter(element)
	out.OwnedParameter = semantics.IsBehaviorParameter(element)
	out.Result = semantics.IsOutputParameter(element)
	out.Held = semantics.IsShapeFeature(element)
	out.Frame = sem.FrameFeature(element)
	out.Self = sem.IsSelf(element)
	out.Types = sem.FeatureTypes(element)
	return out
}

// MetadataOf is the metadata annotating element, as `.metadata` and the annotation
// objects read it (lower.Content).
func (ctx *Context) MetadataOf(element *symbols.Symbol) []semantics.ElementMetadata {
	return ctx.model.semantics.ElementMetadataOf(element)
}

// EndsOf is the ends an object of a connector usage attaches, read where the usage
// declaring them stands (lower.Content).
func (ctx *Context) EndsOf(element *symbols.Symbol) lower.ConnectorEnds {
	sem := ctx.model.semantics
	origin := sem.ConnectorEndsOrigin(element)
	if origin == nil {
		return lower.ConnectorEnds{}
	}
	return lower.ConnectorEnds{Scope: origin.OwnerScope, Ends: sem.ConnectorObjectEnds(element)}
}

// closedContent is the content of one closed model: the context's answers, with one
// symbol standing for each connector usage of no name, which no scope registers.
type closedContent struct {
	*Context
	anonymous    map[*ast.Usage]*symbols.Symbol
	memberCycles memberCycles
}

func newClosedContent(ctx *Context) *closedContent {
	return &closedContent{Context: ctx, anonymous: map[*ast.Usage]*symbols.Symbol{}}
}

// TraitsOf is the context's, with the connector usages of no name an object of the
// element owns.
func (c *closedContent) TraitsOf(element *symbols.Symbol) lower.ElementTraits {
	out := c.Context.TraitsOf(element)
	out.Connectors = c.anonymousConnectorsAs(element, func(decl *symbols.Symbol, usage *ast.Usage) *symbols.Symbol {
		sym, ok := c.anonymous[usage]
		if !ok {
			sym = anonymousConnectorSymbol(decl, usage)
			c.anonymous[usage] = sym
		}
		return sym
	})
	return out
}

// ClosedModel is every action and state machine declared under the root scopes, an
// element's members in declaration order before those a branch or a loop of it declares,
// in closed form over shared tables, with the shape of every element they name. A behavior that fails to lower is in the model with its error; a declaration
// that is a node, an edge or a vertex of its owner's graph is no behavior of its own.
func (ctx *Context) ClosedModel(roots ...*symbols.Scope) (*bir.Model, error) {
	model, _, err := ctx.closedModel(roots)
	return model, err
}

// closedModel is ClosedModel with the element each record of the element table was written for.
func (ctx *Context) closedModel(roots []*symbols.Scope) (*bir.Model, []*symbols.Symbol, error) {
	return ctx.closeModel(roots, true)
}

func (ctx *Context) closeModel(roots []*symbols.Scope, external bool) (*bir.Model, []*symbols.Symbol, error) {
	// A scope is written with its owner, and checking a document sets the owner of each
	// annotation body; link them all, so the form is the same written before a check.
	if resolver := ctx.model.resolver; resolver != nil {
		resolver.SetModel(ctx.model.semantics)
		if idx := resolver.Index(); idx != nil {
			for _, name := range idx.WorkspaceDocuments() {
				resolver.LinkMetadataBodies(name)
			}
		}
	}
	var behaviors []lower.ModelBehavior
	seen := map[*symbols.Scope]bool{}
	// A scope registers an element once under each of its names.
	listed := map[*symbols.Symbol]bool{}
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil || seen[scope] {
			return
		}
		seen[scope] = true
		for _, sym := range scope.AllMembers() {
			if listed[sym] {
				continue
			}
			listed[sym] = true
			switch {
			case sym.Kind == symbols.SymbolStateDef || sym.Kind == symbols.SymbolStateUsage:
				graph, err := ctx.model.stateGraph(sym)
				if !errors.Is(err, lower.ErrPartOfOwner) {
					behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Machine: graph, Invalid: err, StateMachine: true})
				}
			case sym.Kind.IsAction():
				graph, err := ctx.model.actionGraph(sym)
				if !errors.Is(err, lower.ErrPartOfOwner) {
					behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Action: graph, Invalid: err})
				}
			}
			walk(sym.Scope)
		}
		// The body of a branch or a loop is a scope no element owns.
		for _, child := range scope.Children() {
			walk(child)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	content := newClosedContent(ctx)
	resolver := ctx.model.resolver
	if resolver != nil {
		// Graph lowering may attach a different semantic model to this resolver.
		resolver.SetModel(ctx.model.semantics)
		idx := resolver.Index()
		if external && idx != nil && idx.Base() != nil && !idx.ShadowsLibrary() {
			if lib := ctx.closedLibrary(idx.Base()); lib != nil {
				tainted := lib.tainted(idx, ctx.model.semantics)
				return lower.CloseModelWithLibrary(resolver, behaviors, content, lib.form, func(sym *symbols.Symbol) string {
					if tainted[sym] {
						return ""
					}
					return lib.ids.ID(sym)
				})
			}
		}
	}
	return lower.CloseModel(resolver, behaviors, content)
}
