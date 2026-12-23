package query

import (
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// PropertyReader reads queryable properties from shared model semantics.
type PropertyReader struct {
	index     *symbols.Index
	resolver  *resolve.Resolver
	semantics *semantics.Model
	identity  func(*symbols.Symbol) string
	elementID func(*symbols.Symbol) string
}

// NewPropertyReader constructs a reader over one index and semantic model.
func NewPropertyReader(index *symbols.Index, resolver *resolve.Resolver, model *semantics.Model) *PropertyReader {
	return &PropertyReader{index: index, resolver: resolver, semantics: model}
}

// WithIdentity overrides how element identities are reported by this reader.
func (r *PropertyReader) WithIdentity(identity func(*symbols.Symbol) string) *PropertyReader {
	r.identity = identity
	return r
}

// WithElementID sets how an element's elementId is read: the id a conversion
// of the model writes for it. Without one, elementId is absent.
func (r *PropertyReader) WithElementID(elementID func(*symbols.Symbol) string) *PropertyReader {
	r.elementID = elementID
	return r
}

// Values returns the values of one queryable property.
func (r *PropertyReader) Values(sym *symbols.Symbol, property string) ([]string, bool) {
	if sym == nil || r == nil || r.index == nil {
		return nil, false
	}
	switch property {
	case PropertyID, PropertyQualifiedName, PropertyOwner:
		return r.identityValues(sym, property)
	case PropertyName, PropertyDeclaredName, PropertyShortName, PropertyDeclaredShortName:
		return r.nameValues(sym, property)
	case PropertyDocumentation:
		if r.semantics == nil {
			return nil, false
		}
		bodies := r.semantics.DocumentationOf(sym)
		return bodies, len(bodies) > 0
	case PropertyTextualRepresentation:
		if r.semantics == nil {
			return nil, false
		}
		bodies := r.semantics.TextualRepresentationOf(sym)
		return bodies, len(bodies) > 0
	case PropertyBody:
		if r.semantics == nil {
			return nil, false
		}
		if body, ok := r.semantics.AnnotationBodyOf(sym); ok {
			return []string{body}, true
		}
	case PropertyLocale, PropertyLanguage:
		return presentValues(annotationString(sym, property))
	case PropertyType:
		return presentValues(r.semantics.MetaclassNameOf(sym))
	case PropertyElementType:
		return r.elementType(sym)
	case PropertyGeneral:
		return r.generals(sym)
	case PropertyIsAbstract:
		// Type::isAbstract, as reflection derives it (a variation, an enumeration definition included, is abstract);
		// without a model, the `abstract` keyword of a definition, a feature or the implied conjugated port definition.
		if value, ok := r.reflectiveBoolean(sym, property); ok {
			return value, true
		}
		if sym.DeclaresUsage() || sym.DeclaresDefinition() || sym.IsFeature() || sym.IsConjugatedPortDefinition() {
			return []string{strconv.FormatBool(symbols.IsAbstract(sym))}, true
		}
	case PropertyIsIndividual:
		// OccurrenceDefinition/OccurrenceUsage::isIndividual as reflection derives it (a `state s;` of a state
		// body, a connector's port end included); without a model, the `individual` keyword of a declaration.
		if value, ok := r.reflectiveBoolean(sym, property); ok {
			return value, true
		}
		if sym.DeclaresUsage() || sym.DeclaresDefinition() || sym.IsConjugatedPortDefinition() {
			return []string{strconv.FormatBool(individual(sym))}, true
		}
	case PropertyMultiplicityLower, PropertyMultiplicityUpper:
		return r.multiplicityValues(sym, property)
	case PropertySatisfiedRequirement, PropertySatisfyingFeature:
		return r.satisfyEnd(sym, property)
	case PropertyPayloadArgument, PropertySenderArgument, PropertyReceiverArgument:
		return r.sendArgument(sym, property)
	case PropertyElementID:
		if r.elementID != nil {
			return presentValues(r.elementID(sym))
		}
	case PropertySymbolKind:
		return symbolKind(sym)
	case PropertyText:
		texts, ok := r.semantics.RequirementTextsOf(sym)
		return texts, ok && len(texts) > 0
	case PropertyBoundSubject:
		if r.semantics == nil {
			return nil, false
		}
		if target, ok := r.semantics.BoundSubjectOf(sym); ok {
			return presentValues(r.elementIdentity(target))
		}
	}
	return nil, false
}

// identityValues reads the properties naming an element or its owner, through
// the identity override when one is set.
func (r *PropertyReader) identityValues(sym *symbols.Symbol, property string) ([]string, bool) {
	fqn := r.index.GetFQN(sym)
	switch property {
	case PropertyID:
		if r.identity != nil {
			return presentValues(r.identity(sym))
		}
		return presentValues(fqn)
	case PropertyQualifiedName:
		if semantics.IsImpliedMultiplicity(sym) {
			// Element::qualifiedName is null for an unnamed element (KerML 1.1 §8.3.2.1).
			return nil, false
		}
		if r.identity != nil {
			if identity := r.identity(sym); identity != "" && identity != fqn && naming.Recorded(identity) != fqn {
				return nil, false
			}
		}
		return presentValues(fqn)
	case PropertyOwner:
		owner := sym.OwnerScope.OwningElement()
		if owner == nil {
			return presentValues(ownerName(fqn))
		}
		if r.identity != nil {
			if identity := r.identity(owner); identity != "" {
				return presentValues(identity)
			}
		}
		return presentValues(r.index.GetFQN(owner))
	}
	return nil, false
}

// nameValues reads the name properties, effective ones through the semantics
// when they are available.
func (r *PropertyReader) nameValues(sym *symbols.Symbol, property string) ([]string, bool) {
	switch property {
	case PropertyName:
		if r.semantics != nil {
			return valueIfPresent(r.semantics.EffectiveNamed(sym))
		}
		return valueIfPresent(sym.Name, sym.Named())
	case PropertyDeclaredName:
		// A metadata body's `mission = …` declares no name: the Redefinition it implies names it. Nor does
		// an implied conjugate: `~P` is the name its effectiveName() derives (SysML v2.1 8.3.12.2).
		if sym.EffectiveName() || declaresMemberNames(sym) || sym.IsConjugatedPortDefinition() ||
			(r.semantics != nil && r.semantics.RestatesMetadataBodyFeature(sym)) {
			return nil, false
		}
		return valueIfPresent(sym.Name, sym.Named())
	case PropertyShortName:
		if r.semantics != nil {
			return valueIfPresent(r.semantics.EffectiveShortNamed(sym))
		}
		return valueIfPresent(sym.ShortName, sym.HasShortName())
	case PropertyDeclaredShortName:
		if declaresMemberNames(sym) {
			return nil, false
		}
		return valueIfPresent(sym.ShortName, sym.HasShortName())
	}
	return nil, false
}

// declaresMemberNames reports whether sym is an alias: the names it writes are its
// Membership's memberName and memberShortName, not names of the Membership (KerML 8.3.2.4.3).
func declaresMemberNames(sym *symbols.Symbol) bool {
	return sym.Kind == symbols.SymbolAlias
}

func (r *PropertyReader) multiplicityValues(sym *symbols.Symbol, property string) ([]string, bool) {
	if r.semantics == nil {
		return nil, false
	}
	rng, ok := r.semantics.MultiplicityOf(sym)
	if !ok {
		return nil, false
	}
	if property == PropertyMultiplicityLower {
		return boundValues(rng.Lower)
	}
	return boundValues(rng.Upper)
}

func (r *PropertyReader) satisfyEnd(sym *symbols.Symbol, property string) ([]string, bool) {
	ends, ok := semantics.SatisfyEndsOf(sym)
	if !ok {
		return nil, false
	}
	if property == PropertySatisfiedRequirement {
		if ends.DeclaresRequirement {
			return presentValues(r.elementIdentity(sym))
		}
		if ends.Requirement == nil {
			return nil, false
		}
		return r.resolveTargetIdentity(sym, ends.Requirement)
	}
	if ends.Satisfier != nil {
		return r.resolveTargetIdentity(sym, ends.Satisfier)
	}
	// Without a `by` the subject is bound in the body or to Base::things::that, as reflection derives it.
	if bound, ok := r.semantics.ReflectiveElements(sym, property); ok && len(bound) > 0 {
		return presentValues(r.elementIdentity(bound[0]))
	}
	return nil, false
}

// sendArgument is an argument of the send action sym as written (SysML v2
// §8.3.17.15): absent for an argument the send leaves out and for any other element.
func (r *PropertyReader) sendArgument(sym *symbols.Symbol, property string) ([]string, bool) {
	send := symbols.SendStatementOf(sym.Decl)
	if send == nil || sym.Kind != symbols.SymbolSendActionUsage || r.semantics == nil {
		return nil, false
	}
	var argument ast.Node
	switch property {
	case PropertyPayloadArgument:
		argument = send.Message
	case PropertySenderArgument:
		if send.IsVia {
			argument = send.Target
		}
	case PropertyReceiverArgument:
		argument = send.Receiver
		if !send.IsVia {
			argument = send.Target
		}
	}
	if argument == nil {
		return nil, false
	}
	lookup := r.semantics.SourceText()
	if lookup == nil {
		return presentValues(ast.QualifiedText(argument))
	}
	return presentValues(strings.TrimSpace(lookup(sym.DocName, argument.Span())))
}

func (r *PropertyReader) resolveTargetIdentity(sym *symbols.Symbol, target ast.Node) ([]string, bool) {
	if r.resolver == nil {
		return nil, false
	}
	resolved, ok := r.resolver.ResolveTarget(sym.OwnerScope, target)
	if !ok || resolved == nil {
		return nil, false
	}
	if alias, ok := r.resolver.ResolveAliasTarget(resolved); ok {
		resolved = alias
	}
	return presentValues(r.elementIdentity(resolved))
}

func (r *PropertyReader) elementIdentity(sym *symbols.Symbol) string {
	if r.identity != nil {
		return r.identity(sym)
	}
	return r.index.GetFQN(sym)
}

func (r *PropertyReader) elementType(sym *symbols.Symbol) ([]string, bool) {
	if r.resolver == nil {
		return nil, false
	}
	for _, relationship := range semantics.RelationshipsOf(sym) {
		if relationship.Kind != ast.RelTyping {
			continue
		}
		target := relationship.Target
		if reference, ok := target.(*ast.FeatureReference); ok {
			target = reference.Name
		}
		qn, ok := target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		resolved, ok := r.resolver.ResolveQualified(sym.OwnerScope, qn)
		if !ok || resolved == nil {
			continue
		}
		if alias, ok := r.resolver.ResolveAliasTarget(resolved); ok {
			resolved = alias
		}
		// A conjugated typing's type is the ConjugatedPortDefinition its
		// written target implies (SysML v2 8.3.12.3).
		if relationship.Conjugated && r.semantics != nil {
			if conjugate := r.semantics.ConjugatedPortDefinitionOf(resolved); conjugate != nil {
				resolved = conjugate
			}
		}
		return presentValues(r.index.GetFQN(resolved))
	}
	return nil, false
}

// generals resolves the general types a definition's specializations (`:>`)
// name, in declaration order; a usage's `:>` subsets a feature and is no general.
func (r *PropertyReader) generals(sym *symbols.Symbol) ([]string, bool) {
	if r.resolver == nil {
		return nil, false
	}
	var values []string
	for _, relationship := range semantics.RelationshipsOf(sym) {
		if !generalizes(sym, relationship.Kind) {
			continue
		}
		qn, ok := relationship.Target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		resolved, ok := r.resolver.ResolveQualified(sym.OwnerScope, qn)
		if !ok || resolved == nil {
			continue
		}
		if alias, ok := r.resolver.ResolveAliasTarget(resolved); ok {
			resolved = alias
		}
		if fqn := r.index.GetFQN(resolved); fqn != "" {
			values = append(values, fqn)
		}
	}
	return values, len(values) > 0
}

// reflectiveBoolean reads a boolean metaclass attribute from the semantic model, so the
// reader states what reflection derives; absent a model or a derivation it is not read here.
func (r *PropertyReader) reflectiveBoolean(sym *symbols.Symbol, property string) ([]string, bool) {
	if r.semantics == nil {
		return nil, false
	}
	value, ok := r.semantics.ReflectiveFeatureValue(sym, property)
	if !ok || value.Kind != symbols.FilterValueBool {
		return nil, false
	}
	return []string{strconv.FormatBool(value.Bool)}, true
}

// symbolKind is the kind name SymbolInfo.kind reports for sym, absent for a symbol of no named kind.
func symbolKind(sym *symbols.Symbol) ([]string, bool) {
	if !sym.Kind.Named() {
		return nil, false
	}
	return []string{sym.Kind.String()}, true
}

// individual reports whether sym's declaration carries the `individual` modifier.
func individual(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModIndividual)
	}
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		return decl.IsIndividual
	case *ast.Definition:
		return decl.IsIndividual
	}
	return false
}

// generalizes reports whether a relationship at sym's declaration names a
// type it specializes: a definition's `:>`, or a usage's typing.
func generalizes(sym *symbols.Symbol, kind ast.RelationshipKind) bool {
	switch {
	case sym.DeclaresDefinition():
		return kind == ast.RelSpecializes
	case sym.DeclaresUsage():
		return kind == ast.RelTyping
	}
	return false
}

// valueIfPresent is the one value of a property that has it, the empty
// unrestricted name included (KerML §8.2.2.3).
func valueIfPresent(value string, present bool) ([]string, bool) {
	if !present {
		return nil, false
	}
	return []string{value}, true
}

func presentValues(value string) ([]string, bool) {
	if value == "" {
		return nil, false
	}
	return []string{value}, true
}

func ownerName(fqn string) string {
	if i := strings.LastIndex(fqn, "::"); i >= 0 {
		return fqn[:i]
	}
	return ""
}

func boundValues(bound semantics.Bound) ([]string, bool) {
	if !bound.Known {
		return nil, false
	}
	if bound.Infinite {
		return []string{"*"}, true
	}
	return []string{strconv.FormatInt(bound.Value, 10)}, true
}

// annotationString is Comment::locale of a comment or documentation or
// TextualRepresentation::language of a rep, "" for anything else or undeclared.
func annotationString(sym *symbols.Symbol, property string) string {
	switch decl := sym.Decl.(type) {
	case *ast.Comment:
		if property == PropertyLocale {
			return source.StringValue(decl.Locale)
		}
	case *ast.Documentation:
		if property == PropertyLocale {
			return source.StringValue(decl.Locale)
		}
	case *ast.TextualRepresentation:
		if property == PropertyLanguage {
			return source.StringValue(decl.Language)
		}
	}
	return ""
}
