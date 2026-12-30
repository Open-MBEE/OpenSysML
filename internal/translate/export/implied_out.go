package export

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// modelReflection is the conversion's view of the model's own elements, spelled by the ids the
// conversion mints: what it reads the names (effectiveNames) and the implied relationships (writeImplied) from.
type modelReflection struct {
	res      *resolve.Resolver
	model    *semantics.Model
	encoders []*encoder

	once      sync.Once
	ids       *SymbolIDs
	structure *metamodel.SymbolStructure
}

// ImpliedRecord attributes one included relationship to the semantic constraint that requires it.
type ImpliedRecord struct {
	// Element is the IRI the relationship is written as, and Metaclass its metaclass.
	Element, Metaclass string
	Constraint         semantics.ImpliedConstraint
	// Entailed are the constraints the relationship satisfies beside the one requiring it.
	Entailed []EntailedRecord
	// Constrained is the IRI of the written element the constraint is stated of.
	Constrained string
}

// includeImplied makes the model of the encoders include its implied relationships, each encoder writing its document's.
func includeImplied(model *semantics.Model, encoders []*encoder) {
	model.IncludeImpliedRelationships()
	for _, e := range encoders {
		e.implied = true
	}
}

// reflectModel gives the encoders of one model its reflection, shared among them.
func reflectModel(res *resolve.Resolver, model *semantics.Model, encoders []*encoder) {
	reflection := &modelReflection{res: res, model: model, encoders: encoders}
	for _, e := range encoders {
		e.reflection = reflection
	}
}

// tables are the ids and the reflective structure of the model, built on first need.
func (i *modelReflection) tables() (*SymbolIDs, *metamodel.SymbolStructure) {
	i.once.Do(func() {
		i.ids = NewSymbolIDs(recordedElementIDs(i.res, i.encoders), i.res, i.model)
		i.structure = metamodel.NewSymbolStructure(i.res, i.model)
		i.structure.SetIdentities(i.ids.Of)
	})
	return i.ids, i.structure
}

// includedElement reports an element that exists only where implied relationships are included.
func includedElement(sym *symbols.Symbol) bool {
	return sym.Inclusion != nil || sym.Implicit != nil && sym.Implicit.Implied
}

// impliedWriter writes one document's included elements into its encoder's graph.
type impliedWriter struct {
	e         *encoder
	ids       *SymbolIDs
	structure *metamodel.SymbolStructure
	// subjects is the subject each written element id names in the graph.
	subjects map[string]rdf.Term
	terms    map[*symbols.Symbol]rdf.Term
}

// reflectedSubjects reads the subjects the graph states so far by the model's symbols.
func (e *encoder) reflectedSubjects() *impliedWriter {
	ids, structure := e.reflection.tables()
	w := &impliedWriter{e: e, ids: ids, structure: structure, subjects: map[string]rdf.Term{}, terms: map[*symbols.Symbol]rdf.Term{}}
	for _, subject := range e.graph.Subjects() {
		if id, ok := rdf.SubjectID(subject); ok && e.graph.HasProperty(subject, rdf.RDFType) {
			w.subjects[id] = subject
		}
	}
	return w
}

// writeImplied states the document's implied relationships and the elements held for them as the
// model reflects them, and Element::isImpliedIncluded on every element of the document.
func (e *encoder) writeImplied() {
	if !e.implied {
		return
	}
	w := e.reflectedSubjects()
	ids := w.ids
	root := e.reflection.model.RootNamespace(e.file.Name())
	var included []*symbols.Symbol
	for _, sym := range ids.Reachable() {
		if !includedElement(sym) || w.document(sym) != root || w.ofIdentityAnnotation(sym) {
			continue
		}
		if _, ok := w.term(sym); !ok {
			// An owner states isImpliedIncluded only with every implied relationship it has (KerML 8.3.2.1).
			if e.idErr == nil {
				pos := e.file.Lines().PosAt(sym.DeclSpan.Offset)
				e.idErr = &UnsupportedError{
					What: fmt.Sprintf("an implied relationship, or an element held for one, of the element at %s:%d:%d", e.file.Name(), pos.Line, pos.Col),
					Note: "it, or the element it is implied for, is not written in this output, and writing the others without it would state a partial set as complete",
				}
			}
			return
		}
		included = append(included, sym)
	}
	for _, sym := range included {
		w.element(sym)
	}
	for _, subject := range e.graph.Subjects() {
		if !e.graph.HasProperty(subject, rdf.RDFType) || LibraryReference(e.graph, subject) {
			continue
		}
		if _, ok := rdf.SubjectID(subject); !ok {
			continue
		}
		e.graph.Add(subject, e.sysml(pIsImpliedIncluded), rdf.Bool(true))
		// The mapping's marker beside the flag: the graph is otherwise read as an external writer's (externalElementForm).
		e.graph.Add(subject, rdf.OpenSysMLTerm(xStatedDefaults), rdf.Bool(true))
	}
}

// writtenOwner is the element that is not an included one which sym is included for.
func writtenOwner(sym *symbols.Symbol) *symbols.Symbol {
	for sym != nil && includedElement(sym) {
		if sym.Inclusion != nil {
			sym = sym.Inclusion.Owner
		} else {
			sym = sym.Implicit.Owner
		}
	}
	return sym
}

// document is the root Namespace of the document sym's written owner is declared in.
func (w *impliedWriter) document(sym *symbols.Symbol) *symbols.Symbol {
	sym = writtenOwner(sym)
	if sym == nil {
		return nil
	}
	return w.e.reflection.model.RootNamespace(sym.DocName)
}

// ofIdentityAnnotation reports an element included for an ElementId or ProjectRef annotation or one
// inside it: the output states the annotation as an id or a scope, so it has no owner to complete.
func (w *impliedWriter) ofIdentityAnnotation(sym *symbols.Symbol) bool {
	for owner := writtenOwner(sym); owner != nil; {
		if w.e.names.Skip(owner.Decl) {
			return true
		}
		if owner.OwnerScope != nil {
			for scope := owner.OwnerScope; scope != nil; scope = scope.Parent() {
				if w.e.names.Skip(scope.Node()) {
					return true
				}
			}
			return false
		}
		owners, _ := w.structure.RelatedElements(w.structure.ElementFor(owner), "owner")
		if len(owners) != 1 {
			return false
		}
		owner, _ = w.structure.SymbolOf(owners[0])
	}
	return false
}

// term is the subject sym is written as: the one the graph already states for its id, a library
// element's, or for an included element its id beside its written owner's subject.
func (w *impliedWriter) term(sym *symbols.Symbol) (rdf.Term, bool) {
	if term, ok := w.terms[sym]; ok {
		return term, term.Value != ""
	}
	term := w.computeTerm(sym)
	w.terms[sym] = term
	return term, term.Value != ""
}

// written is the subject of an element that is not an included one. A library element is named by
// the stub the graph's references complete, as any other reference to it.
func (w *impliedWriter) written(sym *symbols.Symbol) rdf.Term {
	if term := w.e.fixedTerm(sym); term.Value != "" {
		return term
	}
	return w.e.symbolTerm(sym)
}

// qualifier is what the graph's subject ids carry before the id of an element of sym's project
// scope: the scope qualifier where the graph holds more than one scope, and nothing otherwise.
func (w *impliedWriter) qualifier(sym *symbols.Symbol) string {
	for owner := writtenOwner(sym); owner != nil; {
		local, known := w.ids.Of(owner)
		if id, ok := rdf.SubjectID(w.written(owner)); ok && known && strings.HasSuffix(id, local) {
			return strings.TrimSuffix(id, local)
		}
		owners, _ := w.structure.RelatedElements(w.structure.ElementFor(owner), "owner")
		if len(owners) == 0 { // a relationship nothing owns through a membership
			owners, _ = w.structure.RelatedElements(w.structure.ElementFor(owner), "owningRelatedElement")
		}
		if len(owners) != 1 {
			return ""
		}
		owner, _ = w.structure.SymbolOf(owners[0])
	}
	return ""
}

func (w *impliedWriter) computeTerm(sym *symbols.Symbol) rdf.Term {
	id, ok := w.ids.Of(sym)
	if !ok {
		return w.written(sym)
	}
	if subject, ok := w.subjects[w.qualifier(sym)+id]; ok {
		return subject
	}
	// A uuid minted under an element carries no qualifier: its namespace already tells the scopes apart.
	if subject, ok := w.subjects[id]; ok && w.e.ids.form == IDUUID {
		return subject
	}
	// Without the implied relationships the table spells a minted id as written, not as the uuid form does.
	if canonical, minted := w.e.ids.canonicalID(id); minted {
		if subject, ok := w.subjects[canonical]; ok {
			return subject
		}
	}
	if !includedElement(sym) {
		return w.written(sym)
	}
	owner := sym.Implicit
	var parent *symbols.Symbol
	if sym.Inclusion != nil {
		parent = sym.Inclusion.Owner
	} else if owner.Form == symbols.ImplicitMembership {
		parent = owner.Member
	} else {
		parent = owner.Owner
	}
	base, ok := w.term(parent)
	parentID, known := w.ids.Of(parent)
	if !ok || !known || !strings.HasSuffix(base.Value, parentID) {
		return rdf.Term{}
	}
	return rdf.IRI(strings.TrimSuffix(base.Value, parentID) + id)
}

// impliedLabel names an included element of a metaclass in a claim or an error.
func impliedLabel(metaclass string) string { return "the implied " + metaclass }

// element states one included element: its metaclass, its id and every property the metamodel
// declares of it that the model answers, with the inverse its owner states of an owned relationship.
func (w *impliedWriter) element(sym *symbols.Symbol) {
	e := w.e
	subject, _ := w.term(sym)
	handle := w.structure.ElementFor(sym)
	metaclass, ok := w.structure.Metaclass(handle)
	if !ok {
		return
	}
	if prior, taken := e.claim(subject.Value, impliedLabel(metaclass)+" "+rdf.LocalName(subject.Value)); taken && e.idErr == nil {
		e.idErr = &UnsupportedError{
			What: impliedLabel(metaclass) + " <" + subject.Value + ">",
			Note: "its id lands on the same IRI as " + prior + ", and merging two elements into one subject would be a different model",
		}
		return
	}
	if ontology.IsAncestorOrSelf(metaclass, "Relationship") && !w.record(sym, subject, metaclass) {
		return
	}
	e.typed(subject, metaclass)
	e.graph.Add(subject, e.sysml(pElementID), rdf.String(rdf.LocalName(subject.Value)))
	w.properties(subject, handle, metaclass)
	if owner, ok, _ := w.structure.OwningRelatedElement(handle); ok {
		w.owned(owner, subject, metaclass)
	}
	if owning, ok, _ := w.structure.OwningRelationship(handle); ok {
		if target, ok := w.structure.SymbolOf(owning); ok {
			if term, ok := w.term(target); ok {
				e.graph.Add(term, e.sysml(pOwnedRelatedElement), subject)
			}
		}
	}
}

// properties states every property the metamodel declares of the metaclass that the model answers.
func (w *impliedWriter) properties(subject rdf.Term, handle metamodel.Element, metaclass string) {
	e := w.e
	for _, property := range ontology.Properties() {
		if !ontology.IsAncestorOrSelf(metaclass, property.DefiningClass) || property.Name == pElementID {
			continue
		}
		if declared, ok := ontology.PropertyOf(metaclass, property.Name); !ok || declared.DefiningClass != property.DefiningClass {
			continue
		}
		if property.Kind == ontology.DatatypeProperty {
			w.attribute(subject, handle, property)
			continue
		}
		if property.Derived && !statedDerivedProperty[property.Name] {
			continue
		}
		values, ok := w.structure.RelatedElements(handle, property.Name)
		if !ok {
			continue
		}
		for _, value := range values {
			target, ok := w.structure.SymbolOf(value)
			if !ok {
				continue
			}
			if term, ok := w.term(target); ok {
				e.graph.Add(subject, e.sysml(property.Name), term)
			}
		}
	}
}

// EntailedRecord is a constraint an included relationship also satisfies, with the IRI of the written element it is stated of.
type EntailedRecord struct {
	Constraint  semantics.ImpliedConstraint
	Constrained string
}

// record keeps the constraint requiring an included relationship; one no constraint requires is refused.
func (w *impliedWriter) record(sym *symbols.Symbol, subject rdf.Term, metaclass string) bool {
	e := w.e
	constraint, constrained, ok := e.reflection.model.ImpliedConstraint(sym)
	var target rdf.Term
	if ok {
		target, ok = w.term(writtenOwner(constrained))
	}
	if !ok {
		if e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: impliedLabel(metaclass) + " <" + subject.Value + ">",
				Note: "no semantic constraint or clause of the specifications is known to require it, and its provenance could not say why it is there",
			}
		}
		return false
	}
	var entailed []EntailedRecord
	for _, also := range e.reflection.model.EntailedConstraints(sym) {
		if of, ok := w.term(writtenOwner(also.Constrained)); ok {
			entailed = append(entailed, EntailedRecord{Constraint: also.ImpliedConstraint, Constrained: of.Value})
		}
	}
	e.impliedRecords = append(e.impliedRecords, ImpliedRecord{
		Element: subject.Value, Metaclass: metaclass, Constraint: constraint, Constrained: target.Value, Entailed: entailed,
	})
	return true
}

// statedDerivedProperty are the derived element-valued properties this mapping states on the elements
// it mints, as it does on a written relationship's (emitRelationshipAt, emitMembershipCore).
var statedDerivedProperty = map[string]bool{
	pOwner: true, pOwningMembership: true, pOwningNamespace: true, pOwningType: true, pOwningFeature: true,
	"typedFeature": true, "type": true, "subclassifier": true, "superclassifier": true, "owningClassifier": true,
	pSubsettingFeature: true, pSubsettedFeature: true, "redefiningFeature": true, "redefinedFeature": true,
	"referencedFeature": true, "referencingFeature": true, "crossingFeature": true, "crossedFeature": true,
	"featureOfType": true, "featuringType": true, "owningFeatureOfType": true,
	"featureChained": true, pChainingFeature: true, pOwnedMemberElement: true, "ownedMemberFeature": true,
	pMembershipOwningNamespace: true, pRelatedElement: true,
}

// owned states relationship among the owned relationships of the element owning it, under each
// property the metamodel subsets Element::ownedRelationship by that the relationship's metaclass fits.
func (w *impliedWriter) owned(owner metamodel.Element, relationship rdf.Term, metaclass string) {
	sym, ok := w.structure.SymbolOf(owner)
	if !ok {
		return
	}
	subject, ok := w.term(sym)
	if !ok {
		return
	}
	ownerClass := w.e.metaclassOf(subject)
	for _, property := range ownedRelationshipProperties {
		declared, ok := ontology.PropertyOf(ownerClass, property)
		if !ok || !ontology.IsAncestorOrSelf(metaclass, ontology.LocalName(declared.Range)) {
			continue
		}
		w.e.graph.Add(subject, w.e.sysml(property), relationship)
	}
}

// ownedRelationshipProperties are Element::ownedRelationship and the properties subsetting it that
// this mapping states on the owner of a materialized relationship or membership.
var ownedRelationshipProperties = []string{
	pOwnedRelationship, pOwnedSpecialization, "ownedSubclassification", pOwnedSubsetting, "ownedRedefinition",
	"ownedTyping", "ownedReferenceSubsetting", "ownedCrossSubsetting", "ownedTypeFeaturing", "ownedFeatureChaining",
	pOwnedMembership, "ownedFeatureMembership",
}

// attribute states a data-valued property of an included element as the model answers it.
func (w *impliedWriter) attribute(subject rdf.Term, handle metamodel.Element, property ontology.Property) {
	if property.Derived {
		return
	}
	value, ok := w.structure.Attribute(handle, property.Name)
	if !ok {
		return
	}
	if term, ok := attributeTerm(value); ok {
		w.e.graph.Add(subject, w.e.sysml(property.Name), term)
	}
}

// attributeTerm is the literal an answered attribute value is written as.
func attributeTerm(value metamodel.Value) (rdf.Term, bool) {
	switch value.Kind {
	case metamodel.StringValue:
		return rdf.String(value.String), true
	case metamodel.BooleanValue:
		return rdf.Bool(value.Boolean), true
	case metamodel.EnumValue:
		return rdf.String(value.Enum), true
	}
	return rdf.Term{}, false
}

// effectiveNames states the name a feature that declares none takes from its naming feature (KerML 8.3.3.3.4
// Feature::namingFeature) and the memberName of the membership owning it, on the elements written without them.
func (e *encoder) effectiveNames() {
	w := e.reflectedSubjects()
	model := e.reflection.model
	root := model.RootNamespace(e.file.Name())
	for _, sym := range w.ids.Reachable() {
		if sym.Named() || !sym.IsFeature() || includedElement(sym) || w.document(sym) != root {
			continue
		}
		name, named := model.EffectiveNamed(sym)
		if !named {
			continue
		}
		feature, ok := w.subjects[w.idOf(sym)]
		if !ok || e.graph.HasProperty(feature, rdf.SysML+pDeclaredName) {
			continue
		}
		if !e.graph.HasProperty(feature, rdf.SysML+pName) {
			e.graph.Add(feature, e.sysml(pName), rdf.String(name))
		}
		membership, ok := w.subjects[w.idOf(model.OwningMembership(sym))]
		if ok && !e.graph.HasProperty(membership, rdf.SysML+pMemberName) {
			e.graph.Add(membership, e.sysml(pMemberName), rdf.String(name))
		}
	}
}

// idOf is the id of the subject the graph states sym as, "" where it states none.
func (w *impliedWriter) idOf(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	term, ok := w.term(sym)
	if !ok {
		return ""
	}
	id, _ := rdf.SubjectID(term)
	return id
}
