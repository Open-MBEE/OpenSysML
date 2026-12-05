package symbolfacts

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// FeatureValue is the value part a feature's declaration writes (KerML 8.3.3.3.5).
type FeatureValue struct {
	IsDefault bool
	IsInitial bool
	// ExpressionId is the id the value expression is read by, "" when none reaches it.
	ExpressionId string
}

// Annotation is one comment, documentation or textual representation an element owns.
type Annotation struct {
	Id       string
	Body     string
	Locale   string
	Language string
}

// writtenFacts fills what sym's declaration states of itself; each is one read of the declaration.
func (sc *Context) writtenFacts(sym *symbols.Symbol, info *Info) {
	info.ShortName, _ = sc.Semantics.EffectiveShortNamed(sym)
	if owners, ok := sc.Semantics.StatedReflectiveElements(sym, "owner"); ok && len(owners) > 0 {
		info.OwnerId = sc.identityOrFQN(owners[0])
	}
	if meta := sc.Semantics.MetaclassOf(sym); meta != nil {
		info.Metaclass = meta.Name
	}
	flags := sc.Semantics.ReflectiveFeatureBooleans(sym, "isIndividual", "isComposite", "isReference", "isEnd")
	info.IsIndividual, info.IsComposite, info.IsReference, info.IsEnd = flags[0], flags[1], flags[2], flags[3]
	info.Value = sc.writtenValue(sym)
	info.Documentation = sc.ownedAnnotations(sym, symbols.SymbolDocumentation)
	info.Comments = sc.ownedAnnotations(sym, symbols.SymbolComment)
	info.TextualRepresentations = sc.ownedAnnotations(sym, symbols.SymbolTextualRepresentation)
	info.AnnotatedElementIds, info.Annotating = sc.annotatedElementIDs(sym)
}

// writtenString reads a String metaclass feature of sym, "" where it has none.
func (sc *Context) writtenString(sym *symbols.Symbol, feature string) string {
	value, ok := sc.Semantics.ReflectiveFeatureValue(sym, feature)
	if !ok || value.Kind != symbols.FilterValueString {
		return ""
	}
	return value.Str
}

// writtenValue is the value part sym's declaration writes, nil when it writes none.
func (sc *Context) writtenValue(sym *symbols.Symbol) *FeatureValue {
	if sym.Recorded() || sym.Decl == nil || sym.Expr != nil {
		return nil
	}
	_, isDefault, isInitial, ok := ast.ValuePartOf(sym.Decl)
	if !ok {
		return nil
	}
	value := &FeatureValue{IsDefault: isDefault, IsInitial: isInitial}
	if expr := sc.Semantics.ValueExpression(sym); expr != nil {
		value.ExpressionId = sc.ownedIdentity(expr)
	}
	return value
}

// ownedAnnotations describes the annotating elements of kind that sym owns and that annotate it.
func (sc *Context) ownedAnnotations(sym *symbols.Symbol, kind symbols.SymbolKind) []*Annotation {
	var out []*Annotation
	for _, element := range sc.Semantics.OwnedAnnotatingElements(sym, kind) {
		body, _ := sc.Semantics.AnnotationBodyOf(element)
		out = append(out, &Annotation{
			Id:       sc.ownedIdentity(element),
			Body:     body,
			Locale:   sc.writtenString(element, "locale"),
			Language: sc.writtenString(element, "language"),
		})
	}
	return out
}

// annotatedElementIDs is AnnotatingElement::annotatedElement of sym by id, and whether sym is an annotating element.
func (sc *Context) annotatedElementIDs(sym *symbols.Symbol) ([]string, bool) {
	switch sym.Kind {
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation, symbols.SymbolMetadataUsage:
	default:
		return nil, false
	}
	annotated, ok := sc.Semantics.ReflectiveElements(sym, "annotatedElement")
	if !ok {
		return nil, false
	}
	var ids []string
	for _, element := range annotated {
		if id := sc.identityOrFQN(element); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, true
}

// allSupertypes is Type::allSupertypes() of sym: every direct and indirect supertype, breadth-first.
func (sc *Context) allSupertypes(sym *symbols.Symbol) []*TypeRef {
	var out []*TypeRef
	for _, super := range sc.Semantics.AllSupertypes(sym) {
		out = append(out, &TypeRef{Id: sc.identityOrFQN(super), Kind: super.Kind.String()})
	}
	return out
}
