// Package query names the queryable properties of a model's elements and
// reads them from shared model semantics. Query surfaces — OSLC text, the API
// Query and document queries — are translated to query plans elsewhere and
// evaluated by internal/doc/queryexec over these readers.
package query

import (
	"sort"
	"strings"
)

const (
	// PropertyID is the element identity property.
	PropertyID = "@id"
	// PropertyType is the metamodel type property.
	PropertyType = "@type"
	// PropertyName is the effective local name property.
	PropertyName = "name"
	// PropertyDeclaredName is the explicitly declared name property.
	PropertyDeclaredName = "declaredName"
	// PropertyShortName is the effective short name property.
	PropertyShortName = "shortName"
	// PropertyDeclaredShortName is the explicitly declared short name property.
	PropertyDeclaredShortName = "declaredShortName"
	// PropertyDocumentation is the body text of each `doc` comment, in order.
	PropertyDocumentation = "documentation"
	// PropertyTextualRepresentation is the body text of each `rep` the element
	// owns, in order (Element::textualRepresentation).
	PropertyTextualRepresentation = "textualRepresentation"
	// PropertyBody is the exact body of a `comment`, `doc` or `rep` element
	// itself (Comment::body, TextualRepresentation::body).
	PropertyBody = "body"
	// PropertyLocale is Comment::locale of a `comment` or `doc` declaring one.
	PropertyLocale = "locale"
	// PropertyLanguage is TextualRepresentation::language of a `rep`.
	PropertyLanguage = "language"
	// PropertyQualifiedName is the fully qualified name property.
	PropertyQualifiedName = "qualifiedName"
	// PropertyOwner is the owning element's qualified name property.
	PropertyOwner = "owner"
	// PropertyElementType is the resolved declared element type property.
	PropertyElementType = "type"
	// PropertyGeneral is the types a definition specializes or a usage is typed by,
	// in declaration order.
	PropertyGeneral = "general"
	// PropertyIsAbstract is the abstractness property.
	PropertyIsAbstract = "isAbstract"
	// PropertyIsIndividual is the `individual` modifier of a definition or usage.
	PropertyIsIndividual = "isIndividual"
	// PropertyMultiplicityLower is the lower multiplicity bound property.
	PropertyMultiplicityLower = "multiplicityLower"
	// PropertyMultiplicityUpper is the upper multiplicity bound property.
	PropertyMultiplicityUpper = "multiplicityUpper"
	// PropertySatisfiedRequirement is the requirement a satisfy usage satisfies.
	PropertySatisfiedRequirement = "satisfiedRequirement"
	// PropertySatisfyingFeature is the feature a satisfy usage is by.
	PropertySatisfyingFeature = "satisfyingFeature"
	// PropertyVerifiedRequirement is the requirement an objective's `verify` verifies.
	PropertyVerifiedRequirement = "verifiedRequirement"
	// PropertyVerifyingCase is the verification case whose objective holds a `verify`.
	PropertyVerifyingCase = "verifyingCase"
	// PropertyPayloadArgument, PropertySenderArgument and PropertyReceiverArgument
	// are the arguments of a send action as written: what it sends, the `via`
	// sender and the `to` receiver (SysML v2 §8.3.17.15 SendActionUsage).
	PropertyPayloadArgument  = "payloadArgument"
	PropertySenderArgument   = "senderArgument"
	PropertyReceiverArgument = "receiverArgument"
	// PropertySymbolKind is the kind of the element's symbol, as SymbolInfo.kind
	// spells it ("partDef", "stateUsage").
	PropertySymbolKind = "symbolKind"
	// PropertyText is RequirementDefinition::text / RequirementUsage::text: the
	// body of each `doc` the requirement owns, in order.
	PropertyText = "text"
	// PropertyIsActive is StateActivity::isActive: whether the state usage is
	// part of an active configuration in the query's runtime session.
	PropertyIsActive = "isActive"
	// PropertyAnnotations is the metadata annotations of a row: the values each
	// annotation binds, read for the whole row set in one pass.
	PropertyAnnotations = "annotations"
	// PropertyIsActiveBuiltin and PropertyAnnotationsBuiltin spell the
	// evaluator's properties unambiguously when a model feature shares the name.
	PropertyIsActiveBuiltin    = "@isActive"
	PropertyAnnotationsBuiltin = "@annotations"
	// PropertyElementID is the elementId a conversion of the model writes for
	// the element, reported only where the reader is given one (WithElementID).
	PropertyElementID = "elementId"
	// PropertyBoundSubject is the qualified name of the declaration a case's
	// subject binds; absent when it binds none.
	PropertyBoundSubject = "boundSubject"
)

// propertyNames is the closed set of properties supported by element queries.
var propertyNames = []string{
	PropertyID, PropertyType, PropertyName, PropertyDeclaredName,
	PropertyShortName, PropertyDeclaredShortName, PropertyDocumentation,
	PropertyTextualRepresentation, PropertyBody, PropertyLocale, PropertyLanguage,
	PropertyQualifiedName, PropertyOwner, PropertyIsAbstract, PropertyIsIndividual, PropertyElementType,
	PropertyGeneral,
	PropertyMultiplicityLower, PropertyMultiplicityUpper,
	PropertySatisfiedRequirement, PropertySatisfyingFeature,
	PropertyVerifiedRequirement, PropertyVerifyingCase,
	PropertyPayloadArgument, PropertySenderArgument, PropertyReceiverArgument,
	PropertyElementID,
	PropertySymbolKind, PropertyText,
	PropertyIsActive, PropertyAnnotations, PropertyBoundSubject,
}

// PropertyNames returns the supported property names in stable order.
func PropertyNames() []string {
	out := append([]string(nil), propertyNames...)
	sort.Strings(out)
	return out
}

// BuiltinProperty names the evaluator property a query spelling reads; both
// the bare name and the "@" spelling name the same property.
func BuiltinProperty(property string) (canonical string, ok bool) {
	switch property {
	case PropertyIsActive, PropertyIsActiveBuiltin:
		return PropertyIsActive, true
	case PropertyAnnotations, PropertyAnnotationsBuiltin:
		return PropertyAnnotations, true
	default:
		return "", false
	}
}

// SplitBuiltinAlias splits a path ending in an unquoted "@" spelling of an evaluator
// property into the path before it, empty for the spelling alone, and that spelling.
func SplitBuiltinAlias(path string) (prefix, alias string, ok bool) {
	for _, alias := range []string{PropertyIsActiveBuiltin, PropertyAnnotationsBuiltin} {
		if path == alias {
			return "", alias, true
		}
		if before, found := strings.CutSuffix(path, "."+alias); found && before != "" {
			return before, alias, true
		}
	}
	return "", "", false
}

// IsBuiltinAlias reports whether property is an unambiguous spelling of an
// evaluator property rather than the bare name a model feature may shadow.
func IsBuiltinAlias(property string) bool {
	switch property {
	case PropertyIsActiveBuiltin, PropertyAnnotationsBuiltin:
		return true
	default:
		return false
	}
}
