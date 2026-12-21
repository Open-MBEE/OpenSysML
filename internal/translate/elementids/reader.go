package elementids

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Reader evaluates the metamodel over a model's symbols, on a resolver and semantic model of its own.
// The semantic model and the evaluator memoize without locking, so reads take Mu.
type Reader struct {
	Mu        sync.Mutex
	Semantics *semantics.Model
	Evaluator *metamodel.Evaluator
	*Model
}

// ReaderOptions say how a Reader reads its model.
type ReaderOptions struct {
	Library *export.Library
	// IncludeImplied includes the implied relationships (KerML 8.3.2.1) for every element alike.
	IncludeImplied bool
	// SourceText is the notation the documents were written in, which documentation bodies are read from.
	SourceText source.Lookup
	// Fallback names a model element the form holds no id for (Book).
	Fallback func(*symbols.Symbol) string
	// FallbackLock takes the lock Fallback reads under and returns the function releasing it, nil
	// when Fallback needs none. The book's renderer takes it before Mu; a caller that addresses
	// under Mu itself holds it first.
	FallbackLock func() func()
}

// addressLock is the lock the book's renderer addresses under: the fallback's, then the reader's.
type addressLock struct {
	fallback func() func()
	mu       *sync.Mutex
	// release frees the fallback's lock, written and read under mu.
	release func()
}

func (l *addressLock) Lock() {
	release := l.fallback()
	l.mu.Lock()
	l.release = release
}

func (l *addressLock) Unlock() {
	release := l.release
	l.mu.Unlock()
	release()
}

// OpenReader resolves documents over index into a semantic model of the reader's own and opens the
// book and the evaluator over it.
func OpenReader(index *symbols.Index, documents []Document, options ReaderOptions) *Reader {
	resolver := resolve.New(index)
	// References are read through the resolver's record of the documents (referencedSymbol), made
	// with the semantic model attached so what a redefinition masks (KerML 8.3.3.3.6) is not inherited by name.
	sem := semantics.NewModel(resolver)
	if options.IncludeImplied {
		sem.IncludeImpliedRelationships()
	}
	resolver.SetModel(sem)
	for _, doc := range documents {
		if doc.File != nil && doc.Root != nil {
			resolver.ResolveDocument(doc.File.Name(), doc.Root)
		}
	}
	sem.SetSourceText(options.SourceText)
	reader := &Reader{Semantics: sem}
	// The book walks the model's ownership through the semantic model, which memoizes
	// without locking: opened here, before the evaluator shares it.
	var mu sync.Locker = &reader.Mu
	if options.FallbackLock != nil {
		mu = &addressLock{fallback: options.FallbackLock, mu: &reader.Mu}
	}
	reader.Model = open(mu, index, resolver, sem, documents, options.Fallback, options.Library)
	reader.Evaluator = metamodel.New(resolver, sem, metamodel.Options{Structure: reader.Structure})
	excluded := make(map[string]bool, len(reader.Excluded))
	for _, exclusion := range reader.Excluded {
		excluded[exclusion.Document] = true
	}
	reader.Structure.SetUnreadDocuments(func(document string) bool { return excluded[document] })
	return reader
}

// Property is the value of the property an element of metaclass class declares as definition, under
// Mu: the evaluator's rule for it, else what the notation states; false when neither answers.
func (r *Reader) Property(element metamodel.Element, class string, definition ontology.Property) (metamodel.Value, bool) {
	if value, ok := r.Evaluator.PropertyReadOnly(element, RuleDefiningClass(class, definition), definition.Name); ok {
		return value, true
	}
	return r.statedProperty(element, definition)
}

// Read is the value of the named property of sym, and the property as its metaclass declares it;
// false when the metaclass declares none of that name or nothing answers it.
func (r *Reader) Read(sym *symbols.Symbol, name string) (metamodel.Value, bool) {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	element := r.Structure.ElementFor(sym)
	class, known := r.Structure.Metaclass(element)
	if !known {
		return metamodel.Value{}, false
	}
	definition, declared := ontology.PropertyOf(class, name)
	if !declared {
		return metamodel.Value{}, false
	}
	return r.Property(element, class, definition)
}

// SymbolOf is SymbolOfLocked for a caller not holding Mu: filing a library symbol reads the model.
func (r *Reader) SymbolOf(element metamodel.Element) (*symbols.Symbol, metamodel.Element, bool) {
	r.Mu.Lock()
	defer r.Mu.Unlock()
	return r.SymbolOfLocked(element)
}

// SymbolOfLocked is, under Mu, the symbol standing for an element the evaluator answered with, and that
// element: one of this structure's, or a symbol the evaluator named directly (a library feature's handle).
func (r *Reader) SymbolOfLocked(element metamodel.Element) (*symbols.Symbol, metamodel.Element, bool) {
	if sym, ok := r.Structure.SymbolOf(element); ok {
		return sym, element, true
	}
	if element.Symbol == nil {
		return nil, element, false
	}
	sym := element.Symbol
	if element.IsMembership && element.Membership.Symbol != nil {
		sym = element.Membership.Symbol
	}
	return sym, r.Structure.ElementFor(sym), true
}

// RuleDefiningClass is the class the evaluator keys the property's rule by: the most specific
// served rule the metaclass specializes (FeatureChainExpression::operator), else the ontology's.
func RuleDefiningClass(metaclass string, definition ontology.Property) string {
	chosen := definition.DefiningClass
	for _, class := range ruleClassesByProperty()[definition.Name] {
		if class != chosen && ontology.IsAncestorOrSelf(metaclass, class) && ontology.IsAncestorOrSelf(class, chosen) {
			chosen = class
		}
	}
	return chosen
}

// ruleClassesByProperty lists, per property name, the classes the served rules are keyed by.
var ruleClassesByProperty = sync.OnceValue(func() map[string][]string {
	classes := map[string][]string{}
	for _, rule := range metamodel.Rules() {
		classes[rule.Property] = append(classes[rule.Property], rule.DefiningClass)
	}
	return classes
})

// statedProperty reads a property the evaluator has no rule for straight from the notation:
// the element's identity, a stated attribute, or a stated relationship end.
func (r *Reader) statedProperty(element metamodel.Element, definition ontology.Property) (metamodel.Value, bool) {
	if definition.Derived {
		return metamodel.Value{}, false
	}
	if definition.Name == "elementId" {
		id, ok := r.Structure.ElementIdentity(element)
		return metamodel.Value{Kind: metamodel.StringValue, String: id, Success: true}, ok
	}
	if definition.Kind == ontology.ObjectProperty {
		related, ok := r.Structure.StatedRelatedElements(element, definition.Name)
		if !ok {
			return metamodel.Value{}, false
		}
		values := make([]metamodel.Value, 0, len(related))
		for _, el := range related {
			values = append(values, metamodel.Value{Kind: metamodel.ElementValue, Element: el, Success: true})
		}
		return metamodel.Value{Kind: metamodel.SequenceValue, Values: values, Success: true}, true
	}
	return r.Structure.Attribute(element, definition.Name)
}
