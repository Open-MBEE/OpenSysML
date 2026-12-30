package export

import (
	"context"
	"errors"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Property names in the SysML vocabulary.
const (
	pDeclaredName      = "declaredName"
	pIsLibraryElement  = "isLibraryElement"
	pDeclaredShortName = "declaredShortName"
	pQualifiedName     = "qualifiedName"
	pElementID         = "elementId"
	pOwningNamespace   = "owningNamespace"
	pVisibility        = "visibility"
	// The ownership properties of the abstract syntax: an element's owner and
	// the OwningMembership between them, written from both ends.
	pOwner                       = "owner"
	pOwningRelationship          = "owningRelationship"
	pOwningMembership            = "owningMembership"
	pOwnedRelationship           = "ownedRelationship"
	pOwnedMembership             = "ownedMembership"
	pOwnedMember                 = "ownedMember"
	pMemberElement               = "memberElement"
	pOwnedMemberElement          = "ownedMemberElement"
	pOwnedRelatedElement         = "ownedRelatedElement"
	pOwningRelatedElement        = "owningRelatedElement"
	pMembershipOwningNamespace   = "membershipOwningNamespace"
	pOwnedMemberFeature          = "ownedMemberFeature"
	pOwningType                  = "owningType"
	pOwnedFeature                = "ownedFeature"
	pOwnedFeatureMembership      = "ownedFeatureMembership"
	pOwnedMemberParameter        = "ownedMemberParameter"
	pFeatureWithValue            = "featureWithValue"
	pOwnedReferenceSubsetting    = "ownedReferenceSubsetting"
	pOwnedSubsetting             = "ownedSubsetting"
	pOwnedSpecialization         = "ownedSpecialization"
	pReferencingFeature          = "referencingFeature"
	pSubsettingFeature           = "subsettingFeature"
	pSpecific                    = "specific"
	pReferencedFeature           = "referencedFeature"
	pSubsettedFeature            = "subsettedFeature"
	pGeneral                     = "general"
	pRelatedElement              = "relatedElement"
	pOwningFeature               = "owningFeature"
	pVariant                     = "variant"
	pVariantMembership           = "variantMembership"
	pOwnedVariantUsage           = "ownedVariantUsage"
	pOwnedImport                 = "ownedImport"
	pImportOwningNamespace       = "importOwningNamespace"
	pDirection                   = "direction"
	pIsImplied                   = "isImplied"
	pIsImpliedIncluded           = "isImpliedIncluded"
	pLowerBound                  = "lowerBound"
	pUpperBound                  = "upperBound"
	pValue                       = "value"
	pIsDefault                   = "isDefault"
	pIsInitial                   = "isInitial"
	pIsEnd                       = "isEnd"
	pIsUnique                    = "isUnique"
	pName                        = "name"
	pReferences                  = "references"
	pConnectorEnd                = "connectorEnd"
	pRelatedFeature              = "relatedFeature"
	pChainingFeature             = "chainingFeature"
	pOwnedEndFeature             = "ownedEndFeature"
	pFlowEnd                     = "flowEnd"
	pImportedNamespace           = "importedNamespace"
	pImportedMembership          = "importedMembership"
	pImportedElement             = "importedElement"
	pAliasFor                    = "aliasedElement" // an older mapping's alias target, read only
	pMemberName                  = "memberName"
	pMemberShortName             = "memberShortName"
	pClient                      = "client"
	pSupplier                    = "supplier"
	pBody                        = "body"
	pLanguage                    = "language"
	pLocale                      = "locale"
	pAnnotatedElement            = "annotatedElement"
	pAnnotatingElement           = "annotatingElement"
	pOwnedAnnotation             = "ownedAnnotation"
	pOwnedAnnotatingRelationship = "ownedAnnotatingRelationship"
	pOwningAnnotatingElement     = "owningAnnotatingElement"
	mAnnotation                  = "Annotation"
	mDependency                  = "Dependency"
	pIsImportAll                 = "isImportAll"
	pSourceFeature               = "sourceFeature"
	pTargetFeature               = "targetFeature"
	pSource                      = "source"
	pTarget                      = "target"
	pPortionKind                 = "portionKind"
)

// Property names in the OpenSysML extension namespace: declaration order,
// body presence, and the source text of the constructs whose head this
// mapping keeps verbatim (see the package doc).
const (
	xMemberIndex    = "memberIndex"
	xHasBody        = "hasBody"
	xSourceText     = "sourceText"
	xSourceTail     = "sourceTail"
	xSourceLanguage = "sourceLanguage"
	xLibraryPath    = "libraryPath"
	// xSourceDocument names the document a root element was written in, when
	// several documents are converted as one model.
	xSourceDocument = "sourceDocument"
	// The declaration's range in its document, 1-based lines and columns as a
	// diagnostic's span gives them; layout, which reading the graph ignores.
	xSourceLine      = "sourceLine"
	xSourceColumn    = "sourceColumn"
	xSourceEndLine   = "sourceEndLine"
	xSourceEndColumn = "sourceEndColumn"
	xFilter          = "filter"
	// xIsConstructor is only read: an older graph flags `new` on an InvocationExpression.
	xIsConstructor = "isConstructor"
	// xExpose is only read: an older graph flags an expose on an abstract sysml:Import.
	xExpose          = "isExpose"
	xDeclaredKeyword = "declaredKeyword"
	xDeclaredPrefix  = "declaredPrefix"
	xImplicitKind    = "isKindImplicit"
	xDeclaredPayload = "isPayloadDeclared"
	// xImplicitRedefinition flags a metadata body's `name = …` member: the
	// name is no declared name but the target of an owned Redefinition
	// (SysML.xtext MetadataBodyUsage).
	xImplicitRedefinition = "isRedefinitionImplicit"
	xCondition            = "condition"
	xRelatedFeature       = "relatedFeature"
	xEndIndex             = "endIndex"
	xEndRole              = "endRole"
	xEndName              = "endName"
	// The ReferencesKeyword a named end spells, when it is not `::>`.
	xEndReferencesKeyword = "endReferencesKeyword"
	xEndForm              = "endForm"
	// The expression node an indexed end (`s.y#(1)`) selects one element of its feature with.
	xEndElement                   = "endElement"
	xSourceMultiplicityBeforeThen = "sourceMultiplicityBeforeThen"
	xConjugatedTyping             = "conjugatedTyping"
	xHeadClause                   = "headClause"
	xEndVerb                      = "endVerb"
	xSourceMember                 = "sourceMember"
	xTargetMember                 = "targetMember"
	// The identity properties: whether an element's id came from an explicit
	// ElementId annotation, and the ProjectRef provenance of a scope root.
	xDeclaredID = "declaredId"
	// Whether that annotation was an `about`-form one, stated away from the element.
	xDeclaredIDAbout = "declaredIdAbout"
	xProjectID       = "projectId"
	xBranch          = "branch"
	xOrg             = "org"
)

// The notations a head that binds ends writes its ends in, stated as
// sysx:endForm. See docs/reference/rdf-mapping.md § End-binding heads.
const (
	formTo        = "to"        // connect a to b
	formNary      = "nary"      // connect (a, b, c)
	formEquals    = "equals"    // bind a = b
	formFirstThen = "firstThen" // succession first a then b
	formFromTo    = "fromTo"    // flow of P from a to b
	formFlowTo    = "flowTo"    // flow a to b
	formThen      = "then"      // then b, whose source end is the member before it
	formSatisfy   = "satisfy"   // satisfy R by v, whose requirement is written bare
)

// The two spellings of ReferencesKeyword between a connector end's name and the
// feature it reference-subsets (KerML.xtext:856).
const (
	referencesSymbol = "::>"
	referencesWord   = "references"
)

// dtExpression is the datatype of a relationship target that is not a name but
// an expression, carried as the text it was written as rather than as a name.
const dtExpression = "Expression"

// The metaclasses of the membership elements ownership is materialized as: a
// type owns a feature through a FeatureMembership, a variation its variants
// through a VariantMembership, and every other namespace member is owned
// through an OwningMembership. All three are concrete.
const (
	mOwningMembership          = "OwningMembership"
	mFeatureMembership         = "FeatureMembership"
	mVariantMembership         = "VariantMembership"
	mFeatureValue              = "FeatureValue"
	mFeatureChaining           = "FeatureChaining"
	mParameterMembership       = "ParameterMembership"
	mReturnParameterMembership = "ReturnParameterMembership"
	mFeature                   = "Feature"
	mEndFeatureMembership      = "EndFeatureMembership"
	// The membership a body owns its result expression through, which states
	// the expression as sysml:ownedResultExpression.
	mResultExpressionMembership = "ResultExpressionMembership"
	pOwnedResultExpression      = "ownedResultExpression"
	mDocumentation              = "Documentation"
	// The concrete imports and exposes; sysml:Import and sysml:Expose are
	// abstract, and an older graph's sysml:Import with sysx:isExpose is only read.
	mImport           = "Import"
	mNamespaceImport  = "NamespaceImport"
	mMembershipImport = "MembershipImport"
	mPackage          = "Package"
	mLibraryPackage   = "LibraryPackage"
	pIsStandard       = "isStandard"
	pIsRecursive      = "isRecursive"
	mNamespaceExpose  = "NamespaceExpose"
	mMembershipExpose = "MembershipExpose"
	// The elements a filter package materializes under its import.
	filterPackageSuffix    = "_fp"
	filterImportSuffix     = "_im"
	filterMembershipSuffix = "_efm"
)

// Metaclass names for the constructs that have no SysML metaclass of their own
// in this mapping.
const (
	mAlias             = "Alias"
	mFilter            = "FilterMember"
	mMultiplicity      = "MultiplicityDeclaration"
	mMultiplicityClass = "Multiplicity"
	// The members that state a condition rather than declaring a feature: the
	// conditions of a constraint body and a requirement's assumptions and
	// required conditions.
	mConstraint = "ConstraintMember"
	mAssume     = "AssumeMember"
	mRequire    = "RequireMember"
)

// boolProperty pairs an RDF property name with the AST flag it mirrors. Only
// true values are written, so an absent property reads as false.
type boolProperty struct {
	name  string
	value bool
}

// UnsupportedError reports a construct the conversion cannot represent. It
// names the element so the user can find it, rather than converting a model
// that silently lost part of itself.
type UnsupportedError struct {
	What string
	Note string
	// unparsed marks the refusal of notation that does not parse in the grammar it was read in.
	unparsed bool
	// kermlOnly marks the refusal, in SysML, of a construct KerML has notation for.
	kermlOnly bool
}

func (e *UnsupportedError) Error() string {
	if e.Note == "" {
		return fmt.Sprintf("cannot convert %s", e.What)
	}
	return fmt.Sprintf("cannot convert %s: %s", e.What, e.Note)
}

// ToRDF converts a parsed document into an RDF graph. file must be the source
// the tree was parsed from: every element and expression carries the notation
// it was written as alongside its structural triples, so the conversion needs
// the bytes as well as the tree.
func ToRDF(file *source.SourceFile, root *ast.RootNamespace) (*rdf.Graph, error) {
	return ToRDFWith(file, root, IDQualifiedName)
}

// ToRDFWith is ToRDF with the id form the caller asks for.
func ToRDFWith(file *source.SourceFile, root *ast.RootNamespace, form IDForm) (*rdf.Graph, error) {
	graph, _, err := toRDFRecording(file, root, form, false)
	return graph, err
}

// ToRDFIncludingImplied is ToRDFWith of the model with its implied relationships included (KerML 8.3.2.1):
// each is an element stating isImplied, and every element states isImpliedIncluded.
func ToRDFIncludingImplied(file *source.SourceFile, root *ast.RootNamespace, form IDForm) (*rdf.Graph, []ImpliedRecord, error) {
	return toRDFRecording(file, root, form, true)
}

// toRDFRecording is toRDF with what requires each implied relationship the graph includes.
func toRDFRecording(file *source.SourceFile, root *ast.RootNamespace, form IDForm, implied bool) (*rdf.Graph, []ImpliedRecord, error) {
	return DocumentGraph(file, root, form, true, implied, nil)
}

// ElementGraphWith is ToRDFWith for a graph only the element form is written from: it
// leaves the library members only a completed property references to that writer.
func ElementGraphWith(file *source.SourceFile, root *ast.RootNamespace, form IDForm) (*rdf.Graph, error) {
	graph, _, err := elementGraphRecording(file, root, form, false)
	return graph, err
}

// ElementGraphIncludingImplied is ElementGraphWith of the model with its implied relationships included.
func ElementGraphIncludingImplied(file *source.SourceFile, root *ast.RootNamespace, form IDForm) (*rdf.Graph, []ImpliedRecord, error) {
	return elementGraphRecording(file, root, form, true)
}

// elementGraphRecording is elementGraph with what requires each implied relationship the graph includes.
func elementGraphRecording(file *source.SourceFile, root *ast.RootNamespace, form IDForm, implied bool) (*rdf.Graph, []ImpliedRecord, error) {
	return DocumentGraph(file, root, form, false, implied, nil)
}

// DocumentGraph writes a single document over a library snapshot.
func DocumentGraph(file *source.SourceFile, root *ast.RootNamespace, form IDForm, whole, implied bool, snapshot *Library) (*rdf.Graph, []ImpliedRecord, error) {
	e, err := encodeDocumentOver(file, root, "", form, implied, snapshot)
	if err != nil {
		return nil, nil, err
	}
	if whole && e.ids.model != nil {
		_ = nameInheritedLibraryMembers(context.Background(), e.graph, snapshot)
	} else if e.ids.model != nil {
		addReferencedLibraryStubs(e.graph, nil, snapshot)
	}
	return e.graph, e.impliedRecords, nil
}

// mintedSubject is a subject an encoder minted for a declaration, and where.
type mintedSubject struct{ iri, fqn, at string }

// ModelDocument is one parsed document of a model converted as a whole.
type ModelDocument struct {
	File *source.SourceFile
	Root *ast.RootNamespace
	// Referenced is a document analyzed with the model but not written: a
	// reference into it links the id its element is written under on its own.
	Referenced bool
}

// modelEncoders are the encoders of one model's documents, over one analysis.
type modelEncoders struct {
	// declaring is the encoder of the document that declares each node.
	declaring map[ast.Node]*encoder
}

// declares reports whether node is declared by one of the model's documents.
func (m *modelEncoders) declares(node ast.Node) bool {
	return m != nil && m.declaring[node] != nil
}

// declares reports whether this document, or another of its model, declares node.
func (e *encoder) declares(node ast.Node) bool {
	_, collected := e.names.FQN[node]
	return collected || e.model.declares(node)
}

// siblingElement is the qualified name of an element another document of the
// model declares, as that document's encoder names it, whose identity this
// document then links it by: the same subject that document writes.
func (e *encoder) siblingElement(sym *symbols.Symbol) (string, bool) {
	owner := e.model.declaringEncoder(sym.Decl)
	if owner == nil || owner == e {
		return "", false
	}
	fqn := owner.names.FQN[sym.Decl]
	if name, _ := naming.DeclaredNameAndMembers(sym.Decl); !name.Named && !sym.EffectiveName() {
		return "", false
	}
	if el, ok := owner.ids.byNode[sym.Decl]; ok {
		e.ids.byNode[sym.Decl] = el
	}
	return fqn, true
}

func (m *modelEncoders) declaringEncoder(node ast.Node) *encoder {
	if m == nil {
		return nil
	}
	return m.declaring[node]
}

// ModelToRDFWith converts the documents of one model to a single graph. They are
// analyzed together, as a workspace analyzes them, and a reference from one
// document to an element another declares links the subject that document
// writes for it, as a reference within one document does. Each document's
// root elements name it (sysx:sourceDocument), since one graph no longer keeps
// the documents apart. A Referenced document's elements are left out; its
// declarations' ids are still checked against those the written documents mint.
func ModelToRDFWith(documents []ModelDocument, form IDForm) (*rdf.Graph, error) {
	out, _, _, err := modelToRDF(documents, form, false)
	return out, err
}

// ModelToRDFIncludingImplied is ModelToRDFWith of the model with its implied relationships included.
func ModelToRDFIncludingImplied(documents []ModelDocument, form IDForm) (*rdf.Graph, []ImpliedRecord, error) {
	out, _, encoders, err := modelToRDF(documents, form, true)
	return out, impliedRecordsOf(encoders), err
}

// impliedRecordsOf is what requires each implied relationship the documents wrote, in their order.
func impliedRecordsOf(encoders []*encoder) []ImpliedRecord {
	var out []ImpliedRecord
	for _, e := range encoders {
		out = append(out, e.impliedRecords...)
	}
	return out
}

// ModelElementGraphWith is ModelToRDFWith for a graph only the element form is written
// from: it leaves the library members only a completed property references to that writer.
func ModelElementGraphWith(documents []ModelDocument, form IDForm) (*rdf.Graph, error) {
	graph, _, err := modelElementGraphRecording(documents, form, false)
	return graph, err
}

// ModelElementGraphIncludingImplied is ModelElementGraphWith of the model with its implied relationships included.
func ModelElementGraphIncludingImplied(documents []ModelDocument, form IDForm) (*rdf.Graph, []ImpliedRecord, error) {
	return modelElementGraphRecording(documents, form, true)
}

// modelElementGraphRecording is the element graph of the model with what requires each implied relationship it includes.
func modelElementGraphRecording(documents []ModelDocument, form IDForm, implied bool) (*rdf.Graph, []ImpliedRecord, error) {
	_, encoders, err := modelEncodersIncluding(documents, form, implied)
	if err != nil {
		return nil, nil, err
	}
	out, err := encodeModelDocuments(context.Background(), documents, encoders, addLinkedLibraryStubs, nil)
	return out, impliedRecordsOf(encoders), err
}

// libraryNamer states the library stubs of a written graph; a done ctx is its error.
type libraryNamer func(ctx context.Context, graph *rdf.Graph, library *Library) error

// addLinkedLibraryStubs names the library elements the graph's triples link to.
func addLinkedLibraryStubs(_ context.Context, graph *rdf.Graph, library *Library) error {
	addReferencedLibraryStubs(graph, nil, library)
	return nil
}

// modelToRDF is ModelToRDFWith, also returning the resolver the model was
// analyzed with and each document's encoder, whose identity tables are the
// ones the graph's ids were minted from.
func modelToRDF(documents []ModelDocument, form IDForm, implied bool) (*rdf.Graph, *resolve.Resolver, []*encoder, error) {
	res, encoders, err := modelEncodersIncluding(documents, form, implied)
	if err != nil {
		return nil, nil, nil, err
	}
	out, err := encodeModelDocuments(context.Background(), documents, encoders, nameInheritedLibraryMembers, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	return out, res, encoders, nil
}

// encodeModelDocuments merges the documents' graphs; nameLibrary states the library stubs of the merged one.
// It returns the graph alone, so a caller done with the encoders holds no document's graph beside it.
func encodeModelDocuments(ctx context.Context, documents []ModelDocument, encoders []*encoder, nameLibrary libraryNamer, library *Library) (*rdf.Graph, error) {
	// declaredIn is the document and declaration each subject was minted for:
	// two documents declaring one subject would merge two elements into one.
	declaredIn := map[string]mintedSubject{}
	for i, e := range encoders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var minted []mintedSubject
		if documents[i].Referenced {
			minted = e.declaredSubjects()
		} else {
			if err := e.encodeDocument(documents[i].Root); err != nil {
				return nil, fmt.Errorf("%s: %w", documents[i].File.Name(), err)
			}
			// The document is written: its graph waits for the merge as its triples
			// alone, without the lookup tables the writing built over them.
			e.graph = rdf.NewGraphOf(e.graph.Triples(), e.graph.Prefixes)
			minted = e.minted
		}
		if err := declaredOnce(declaredIn, minted); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := mergeDocumentGraphs(encoders, documents)
	if err := nameLibrary(ctx, out, library); err != nil {
		return nil, err
	}
	// Each document's encoder annotated its collections from its own triples,
	// in their order, and no two documents declare one subject (refused above).
	out.MarkCollectionsSettled()
	return out, nil
}

// modelEncodersOf analyzes the model and makes each document's encoder with
// its identity tables settled: what every id is minted from, before any writing.
func modelEncodersOf(documents []ModelDocument, form IDForm) (*resolve.Resolver, []*encoder, error) {
	return modelEncodersIncluding(documents, form, false)
}

// modelEncodersIncluding is modelEncodersOf, the model including its implied relationships when implied.
func modelEncodersIncluding(documents []ModelDocument, form IDForm, implied bool) (*resolve.Resolver, []*encoder, error) {
	res, model := analyzeModel(documents, nil)
	res, encoders, err := modelEncodersOver(documents, form, res, model)
	if err == nil && implied {
		includeImplied(model, encoders)
	}
	return res, encoders, err
}

func modelEncodersOver(documents []ModelDocument, form IDForm, res *resolve.Resolver, model *semantics.Model) (*resolve.Resolver, []*encoder, error) {
	shared := &modelEncoders{declaring: map[ast.Node]*encoder{}}
	encoders := make([]*encoder, len(documents))
	scopes := map[string]bool{}
	// One library catalog for the model: each document's identity reads the same index.
	catalog := identity.SharedLibraryCatalog(res.Index())
	// Every document of a model of several has roots at the positions `@0`, `@1`, ...,
	// so each names its own under itself; a model of one keeps the bare positions.
	build := naming.Build
	if len(documents) > 1 {
		build = naming.BuildInModel
	}
	for i, doc := range documents {
		e, err := newEncoderNaming(doc.File, doc.Root, form, res, model, catalog, build)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", doc.File.Name(), err)
		}
		e.model = shared
		for node := range e.names.FQN {
			shared.declaring[node] = e
		}
		for key := range e.ids.scopes {
			scopes[key] = true
		}
		encoders[i] = e
	}
	// Ids repeated across identity scopes stay apart when the model, not only
	// one of its documents, declares more than one scope.
	if len(scopes) > 1 {
		for _, e := range encoders {
			e.ids.qualified = true
		}
	}
	reflectModel(res, model, encoders)
	return res, encoders, nil
}

// declaredOnce records minted's subjects in declaredIn, refusing one another
// document already declares: merging two elements into one subject would be a different model.
func declaredOnce(declaredIn map[string]mintedSubject, minted []mintedSubject) error {
	for _, m := range minted {
		if prior, taken := declaredIn[m.iri]; taken {
			return &UnsupportedError{
				What: fmt.Sprintf("the declaration of %s at %s", m.fqn, m.at),
				Note: fmt.Sprintf("its id lands on the same IRI as %s at %s, which another document declares, and merging two elements into one subject would be a different model", prior.fqn, prior.at),
			}
		}
	}
	for _, m := range minted {
		declaredIn[m.iri] = m
	}
	return nil
}

// mergeDocumentGraphs is the written documents' graphs as one (a Referenced
// document's are left out), in document order, each triple once, with each
// document's roots naming it (sysx:sourceDocument).
//
// It is the graph adding every triple in turn would build, without testing every
// triple against a set of all the others: a document's own graph holds each of
// its triples once, so a triple can repeat only across documents, and then only
// about a subject more than one document states (a library element several
// reference). Only those subjects' triples are tested.
func mergeDocumentGraphs(encoders []*encoder, documents []ModelDocument) *rdf.Graph {
	stated := map[rdf.Term]int{} // subject to the number of documents stating it
	total := 0
	for i, e := range encoders {
		if documents[i].Referenced {
			continue
		}
		for _, subject := range e.graph.Subjects() {
			stated[subject]++
		}
		total += e.graph.Len()
	}
	prefixes := map[string]string{}
	triples := make([]rdf.Triple, 0, total+len(encoders))
	seen := map[rdf.Triple]bool{} // the triples of subjects more than one document states
	add := func(t rdf.Triple) {
		if stated[t.Subject] > 1 {
			if seen[t] {
				return
			}
			seen[t] = true
		}
		triples = append(triples, t)
	}
	for i, e := range encoders {
		if documents[i].Referenced {
			continue
		}
		for prefix, ns := range e.graph.Prefixes {
			prefixes[prefix] = ns
		}
		for _, triple := range e.graph.Triples() {
			add(triple)
			if triple.Predicate.Value == rdf.OpenSysML+xSourceLanguage {
				add(rdf.Triple{Subject: triple.Subject, Predicate: rdf.OpenSysMLTerm(xSourceDocument), Object: rdf.String(documents[i].File.Name())})
			}
		}
	}
	return rdf.NewGraphOf(triples, prefixes)
}

// declaredSubjects are the subjects the document mints for its named
// declarations and those carrying an id of their own, read from what collect
// fixed, in source order, without encoding it. Every other subject is derived
// under a named owner's, so another document reaches it only by also declaring
// that owner.
func (e *encoder) declaredSubjects() []mintedSubject {
	nodes := make([]ast.Node, 0, len(e.names.FQN))
	for node := range e.names.FQN {
		el, identified := e.ids.byNode[node]
		if e.names.EffectiveName(node).Named || identified && el.source != identity.SourceDerived {
			nodes = append(nodes, node)
		}
	}
	slices.SortFunc(nodes, func(a, b ast.Node) int { return a.Span().Offset - b.Span().Offset })
	out := make([]mintedSubject, 0, len(nodes))
	for _, node := range nodes {
		fqn := e.names.FQN[node]
		out = append(out, mintedSubject{iri: e.ids.subjectForNode(node, fqn).Value, fqn: fqn, at: e.where(node)})
	}
	return out
}

// encodeDocument converts a parsed document, returning the encoder that holds
// the graph and where in file each element was written; library is as for analyzeDocument.
func encodeDocument(file *source.SourceFile, root *ast.RootNamespace, library string, form IDForm, implied bool) (*encoder, error) {
	return encodeDocumentOver(file, root, library, form, implied, nil)
}

func encodeDocumentOver(file *source.SourceFile, root *ast.RootNamespace, library string, form IDForm, implied bool, snapshot *Library) (*encoder, error) {
	if file == nil || root == nil {
		return nil, &UnsupportedError{What: "an empty document", Note: "nothing to convert"}
	}
	e, err := newEncoderWithLibrary(file, root, library, form, snapshot)
	if err != nil {
		return nil, err
	}
	if implied {
		includeImplied(e.ids.model, []*encoder{e})
	}
	if err := e.encodeDocument(root); err != nil {
		return nil, err
	}
	return e, nil
}

// mintedComposites states Feature::isComposite on the features the mapping
// mints rather than reads from a usage head — expression nodes and parameters,
// connector and message ends, implied parameters: none is written with a prefix,
// so each takes its kind's value (the OMG API JSON shape states the flag on
// every feature). The flag follows the type, where a head states it.
func (e *encoder) mintedComposites() {
	own := graphOwnership(e.graph)
	triples := e.graph.Triples()
	out := make([]rdf.Triple, 0, len(triples))
	for _, t := range triples {
		out = append(out, t)
		if t.Predicate.Value != rdf.RDFType || !ontology.IsAncestorOrSelf(e.metaclassOf(t.Subject), mFeature) ||
			e.graph.HasProperty(t.Subject, rdf.SysML+"isComposite") {
			continue
		}
		composite := usageCompositeByDefault(e.graph, e.metaclassOf, own, t.Subject,
			e.graph.HasProperty(t.Subject, rdf.SysML+pDirection), e.graph.BoolValue(t.Subject, rdf.SysML+"isEnd"))
		out = append(out, rdf.Triple{Subject: t.Subject, Predicate: e.sysml("isComposite"), Object: rdf.Bool(composite)})
	}
	e.graph = rdf.NewGraphOf(out, e.graph.Prefixes)
}

// encodeDocument writes the graph of the document the encoder was made for.
func (e *encoder) encodeDocument(root *ast.RootNamespace) error {
	if err := e.encode(root.Members, "", rdf.Term{}); err != nil {
		return err
	}
	e.importedMemberships()
	e.materializeNormative()
	e.effectiveNames()
	e.writeImplied()
	if e.idErr != nil {
		return e.idErr
	}
	e.mintedComposites()
	e.libraryNames()
	e.sourceText()
	e.notes()
	if err := rdf.AnnotateCollections(e.graph); err != nil {
		return err
	}
	return nil
}

// languageName is the name a document's grammar is recorded under on its roots,
// so the text is read back in the grammar it was written in. A file with no
// model extension is read as neither grammar exactly, so none is recorded.
func languageName(kind source.Kind) string {
	switch kind {
	case source.KindKerML:
		return "kerml"
	case source.KindSysML:
		return "sysml"
	}
	return ""
}

// sourceText gives every element its lines as written, comments included; one
// with members carries the lines before them and, as its tail, those after.
func (e *encoder) sourceText() {
	for _, subject := range e.graph.Subjects() {
		own, ok := e.regions[subject]
		if !ok {
			continue
		}
		members, ok := e.bodies[subject]
		if !ok {
			e.graph.Add(subject, e.sysx(xSourceText), rdf.String(e.src.region(own)))
			continue
		}
		head, tail := e.src.split(own, members)
		e.graph.Add(subject, e.sysx(xSourceText), rdf.String(head))
		e.graph.Add(subject, e.sysx(xSourceTail), rdf.String(tail))
	}
}

// newEncoder resolves a parsed document, builds its identity side table and
// records each member's qualified name, so references can be told from names.
func newEncoder(file *source.SourceFile, root *ast.RootNamespace, library string, form IDForm) (*encoder, error) {
	return newEncoderWithLibrary(file, root, library, form, nil)
}

func newEncoderWithLibrary(file *source.SourceFile, root *ast.RootNamespace, library string, form IDForm, snapshot *Library) (*encoder, error) {
	res, model := analyzeDocument(file, root, library, snapshot)
	return newEncoderOver(file, root, form, res, model, identity.SharedLibraryCatalog(res.Index()))
}

// newEncoderOver is newEncoder over an analysis already made: one document's,
// or a whole model's (analyzeModel).
func newEncoderOver(file *source.SourceFile, root *ast.RootNamespace, form IDForm, res *resolve.Resolver, model *semantics.Model, catalog func() *identity.Catalog) (*encoder, error) {
	return newEncoderNaming(file, root, form, res, model, catalog, naming.Build)
}

// tableBuilder names a document's members: naming.Build, or naming.BuildInModel for one of several.
type tableBuilder func(*source.SourceFile, *ast.RootNamespace, *semantics.Model, *identity.Table) (*naming.Table, error)

// newEncoderNaming is newEncoderOver with the document's members named by build.
func newEncoderNaming(file *source.SourceFile, root *ast.RootNamespace, form IDForm, res *resolve.Resolver, model *semantics.Model, catalog func() *identity.Catalog, build tableBuilder) (*encoder, error) {
	table := identity.BuildOver(catalog, model, res, res.Index().DocumentRoot(file.Name()))
	ids, err := documentIdentity(table, catalog, model, res, form)
	if err != nil {
		return nil, err
	}
	e := &encoder{
		file:               file,
		src:                newAuthoredSource(file, root),
		graph:              rdf.NewGraph(),
		res:                res,
		metadataBodies:     map[string]bool{},
		performed:          map[ast.Node]bool{},
		effects:            map[ast.Node]bool{},
		triggerParams:      map[ast.Node]string{},
		acceptPayloads:     map[ast.Node]rdf.Term{},
		loopBodies:         map[ast.Node]bool{},
		ifBranches:         map[ast.Node]*ast.IfBranchNode{},
		triggerMembers:     map[ast.Node]string{},
		links:              map[*ast.QualifiedName]*symbols.Symbol{},
		statedEvents:       map[*ast.QualifiedName]rdf.Term{},
		ids:                ids,
		subjects:           map[string]string{},
		regions:            map[rdf.Term]region{},
		noteRegions:        map[rdf.Term]region{},
		noteBodies:         map[rdf.Term]region{},
		heads:              map[rdf.Term]*declarationHead{},
		conjugateOriginals: map[string]rdf.Term{},
		bodies:             map[rdf.Term]region{},
		offsets:            map[string]int{},
	}
	for _, ref := range resolve.References(root, res.Index().DocumentRoot(file.Name())) {
		if sym, ok := res.ProbeReference(ref); ok && sym != nil {
			e.links[ref.QN] = sym
		}
	}
	names, err := build(file, root, model, table)
	if err != nil {
		var collision *naming.PayloadCollision
		if errors.As(err, &collision) {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the payload at %s", e.where(collision.Payload)),
				Note: fmt.Sprintf("it is identified as %s, which a body member is named too, and merging two elements into one subject would be a different model", collision.Name),
			}
		}
		return nil, err
	}
	e.names = names
	e.indexTriggerMembers()
	reflectModel(res, model, []*encoder{e})
	return e, nil
}

type encoder struct {
	// implied is set when the conversion includes the model's implied relationships (writeImplied).
	implied bool
	// impliedRecords is what requires each included relationship the document wrote.
	impliedRecords []ImpliedRecord
	// reflection is the model's own elements by the ids this conversion mints, shared by the model's encoders.
	reflection *modelReflection
	// sysmlTerms are the SysML vocabulary terms the document's triples have used, by name.
	sysmlTerms map[string]rdf.Term
	// libraryRefs are the standard library elements the document links to, by
	// subject IRI, so the graph can name the ones it references.
	libraryRefs map[string]libraryRef
	// minted lists the subjects minted for this document's declarations, which a
	// model of several documents checks no other document declares too.
	minted []mintedSubject
	// model, when the document is converted as one of a model's documents,
	// holds the encoder of every document, for the elements the others declare.
	model *modelEncoders
	file  *source.SourceFile
	// src is the text of file as written, which is what sysx:sourceText carries.
	src   *authoredSource
	graph *rdf.Graph
	// res has resolved the document's names, so a reference links to the element
	// the language reaches from where it is written, not to one of the same name.
	res *resolve.Resolver
	// names is the document's qualified-name side table, which the api-json, the
	// query API and the symbol facts derive the same way.
	names *naming.Table
	// holders answers blame's reverse lookups over graph, which is final once encoded.
	holders holderIndex
	// metadataBodies holds the qualified names of the metadata usages and the nested
	// members of their bodies: a keywordless member there is a ReferenceUsage.
	metadataBodies map[string]bool
	// performed holds the action usages a state's entry/do/exit or a transition's
	// effect declares: each is a PerformActionUsage (SysML.xtext PerformedActionUsage).
	performed map[ast.Node]bool
	// effects holds the members of a transition's `do` effect, which a
	// TransitionFeatureMembership of kind effect owns.
	effects map[ast.Node]bool
	// triggerParams holds the parameters of a transition's trigger action: each
	// maps to the AcceptActionUsage property that names it, if any.
	triggerParams map[ast.Node]string
	// acceptPayloads holds the payload parameter of each accept node, mapped
	// to the AcceptActionUsage that owns it as its payloadParameter.
	acceptPayloads map[ast.Node]rdf.Term
	// loopBodies holds the action each loop's body is written as (`loop action a { … }`).
	loopBodies map[ast.Node]bool
	// ifBranches holds the element each branch of `if` is written as, by that element.
	ifBranches     map[ast.Node]*ast.IfBranchNode
	triggerMembers map[ast.Node]string
	// links is what each written reference resolves to, read with the rule of
	// its position (a redefinition among the generals, an edge end as a vertex).
	links map[*ast.QualifiedName]*symbols.Symbol
	// statedEvents is the event of a general message each redefinition of it names (linkStatedMessageEvents).
	statedEvents map[*ast.QualifiedName]rdf.Term
	// ids is the document's identity side table: effective ids, declaredness,
	// scopes, and the annotation nodes consumed into it.
	ids *identityFacts
	// subjects maps each minted IRI — element or membership — to what it
	// stands for, so two ids landing on one IRI are refused rather than merged.
	subjects map[string]string
	// idErr holds a collision found where no error can propagate directly.
	idErr error
	// regions holds each element's lines, bodies the lines its members tile.
	regions map[rdf.Term]region
	bodies  map[rdf.Term]region
	// noteRegions and noteBodies are the same, bounded by tokens rather than
	// lines where members share a line, for the notes of each (see notes).
	noteRegions map[rdf.Term]region
	noteBodies  map[rdf.Term]region
	// offsets holds where in file each element's declaration starts.
	offsets map[string]int
	// heads records each declaration head's clauses in the order the notation
	// spelled them, for the order its relationship elements are owned in.
	heads map[rdf.Term]*declarationHead
	// conjugateOriginals is the port definition each ConjugatedPortDefinition a
	// `: ~P` typing names here is the conjugate of, by the conjugate's IRI.
	conjugateOriginals map[string]rdf.Term
	// membershipImports are the membership imports, whose imported membership
	// is written once every membership is minted.
	membershipImports []membershipImport
}

func (e *encoder) indexTriggerMembers() {
	for node, fqn := range e.names.FQN {
		// A named send or assignment node is the statement it is written as,
		// so a name the statement writes is written from the node.
		if usage, ok := node.(*ast.Usage); ok {
			if statement := naming.NodeStatement(usage); statement != nil {
				e.triggerMembers[statement] = fqn
			}
			continue
		}
		transition, ok := node.(*ast.TransitionMember)
		if !ok || transition.Trigger == nil {
			continue
		}
		e.triggerMembers[transition.Trigger] = fqn
		if event, ok := transition.Trigger.(*ast.AcceptEvent); ok && event.Payload != nil {
			e.triggerMembers[event.Payload] = fqn
		}
	}
}

// membershipImport is a membership import's subject and the name it imports.
type membershipImport struct {
	subject rdf.Term
	name    *ast.QualifiedName
}

// importedMemberships writes each membership import's sysml:importedMembership:
// an alias written through, else the member's minted membership, else the name.
func (e *encoder) importedMemberships() {
	for _, imp := range e.membershipImports {
		membership := e.importedMembership(imp.name)
		e.graph.Add(imp.subject, e.sysml(pImportedMembership), membership)
		if membership.IsIRI() {
			e.graph.Add(imp.subject, e.sysml(pTarget), membership)
		}
	}
}

// importMetaclass is the concrete class of an import, or of an expose.
func importMetaclass(imported, exposed string, expose bool) string {
	if expose {
		return exposed
	}
	return imported
}

// filterMembershipSuffixAt is the suffix of a filter package's ElementFilterMembership for
// the bracket at index: the plain one for the first, numbered from the second on.
func filterMembershipSuffixAt(index int) string {
	if index == 0 {
		return filterMembershipSuffix
	}
	return filterMembershipSuffix + strconv.Itoa(index)
}

// importTarget types the import subject by what it imports and states the
// target: a namespace directly, a membership once the walk has minted it.
func (e *encoder) importTarget(subject, owner rdf.Term, head func(rdf.Term), n *ast.Import) {
	// An Import's source is its importOwningNamespace, its target what it imports (KerML 8.3.2.4.2).
	if owner.IsIRI() && owner.Value != "" {
		e.graph.Add(subject, e.sysml(pSource), owner)
	}
	if n.Kind == ast.ImportNamespace {
		head(rdf.SysMLTerm(importMetaclass(mNamespaceImport, mNamespaceExpose, n.IsExpose)))
		imported := e.reference(n.Imported)
		e.graph.Add(subject, e.sysml(pImportedNamespace), imported)
		if imported.IsIRI() {
			e.graph.Add(subject, e.sysml(pTarget), imported)
		}
		return
	}
	head(rdf.SysMLTerm(importMetaclass(mMembershipImport, mMembershipExpose, n.IsExpose)))
	e.membershipImports = append(e.membershipImports, membershipImport{subject, n.Imported})
}

// filterPackage materializes the filter package `import X::*[c]` stands for
// (SysML.xtext FilterPackage): the import imports an unnamed Package it owns,
// which imports X and owns a private ElementFilterMembership whose condition is
// c. The collapsed sysx:filter on the import still names the condition.
func (e *encoder) filterPackage(subject, owner rdf.Term, within string, n *ast.Import) error {
	pkg := e.ids.minted(rdf.RelationshipIRI(subject, filterPackageSuffix), subject, filterPackageSuffix)
	inner := e.ids.minted(rdf.RelationshipIRI(pkg, filterImportSuffix), pkg, filterImportSuffix)
	outerClass := e.metaclassOf(subject)

	e.typed(pkg, mPackage)
	e.graph.Add(pkg, e.sysml(pElementID), rdf.String(rdf.LocalName(pkg.Value)))
	e.graph.Add(subject, e.sysml(pImportedNamespace), pkg)
	if owner.IsIRI() && owner.Value != "" {
		e.graph.Add(subject, e.sysml(pSource), owner)
	}
	e.graph.Add(subject, e.sysml(pTarget), pkg)
	e.relationshipOwnership(pkg, subject, outerClass, mPackage)

	e.graph.Add(inner, e.sysml(pSource), pkg)
	if n.Kind == ast.ImportNamespace {
		e.typed(inner, mNamespaceImport)
		imported := e.reference(n.Imported)
		e.graph.Add(inner, e.sysml(pImportedNamespace), imported)
		if imported.IsIRI() {
			e.graph.Add(inner, e.sysml(pTarget), imported)
		}
	} else {
		e.typed(inner, mMembershipImport)
		e.membershipImports = append(e.membershipImports, membershipImport{inner, n.Imported})
	}
	e.graph.Add(inner, e.sysml(pElementID), rdf.String(rdf.LocalName(inner.Value)))
	e.graph.Add(inner, e.sysml(pImportOwningNamespace), pkg)
	e.flags(inner, []boolProperty{{pIsRecursive, n.IsRecursive}})
	e.relationshipOwnership(inner, pkg, mPackage, mNamespaceImport)
	e.graph.Add(pkg, e.sysml(pOwnedImport), inner)

	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	conditions := n.FilterConditions()
	for i, written := range conditions {
		suffix, slot := filterMembershipSuffixAt(i), semantics.FilterConditionSlot(i)
		membership := e.ids.minted(rdf.RelationshipIRI(pkg, suffix), pkg, suffix)
		condition := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		if len(conditions) == 1 {
			e.graph.Add(subject, e.sysx(xFilter), condition)
		} else {
			// One membership per bracket (KerML 8.2.3.4.2), in the order written.
			e.graph.Add(membership, e.sysx(xMemberIndex), rdf.Int(i))
		}
		if err := e.expressionNode(condition, within, written); err != nil {
			return err
		}
		e.emitMembershipCore(membership, condition, pkg, mElementFilterMembership, true)
		e.graph.Add(membership, e.sysml(pVisibility), rdf.String("private"))
		e.graph.Add(membership, e.sysml(pCondition), condition)
		e.graph.Add(pkg, e.sysml(pOwnedRelationship), membership)
		e.graph.Add(pkg, e.sysml(pOwnedMembership), membership)
	}
	return nil
}

// importedMembership is the membership a membership import names: the one
// owning the alias written, else the one owning the member the name resolves
// to; the name itself where neither is an element of the graph.
func (e *encoder) importedMembership(name *ast.QualifiedName) rdf.Term {
	if qualifiedText(name) == "" {
		return rdf.String("")
	}
	alias, aliased := e.res.PartAlias(name, len(name.Parts)-1)
	decl, fqn, ok := e.linked(alias, aliased)
	if !ok && aliased {
		// A library alias is the Membership imported too (KerML 8.2.3.5), under its minted id.
		if membership, minted := e.ids.libraryAliasMembership(alias); minted {
			return membership
		}
	}
	if !ok {
		decl, fqn, ok = e.referent(name)
	}
	if ok {
		// An alias is itself the Membership an import of it imports.
		if _, isAlias := decl.(*ast.Alias); isAlias {
			return e.ids.subjectForNode(decl, fqn)
		}
		membership := e.ids.owningMembershipOf(decl, e.ids.subjectForNode(decl, fqn))
		// A membership minted here, a library element's normative one, or one
		// this document or another of the model writes for what it declares.
		if _, minted := e.subjects[membership.Value]; minted || e.ids.normativeMembership(decl) || e.declares(decl) {
			return membership
		}
	}
	return rdf.String(qualifiedText(name))
}

// libraryRef is a standard library element the document links to: its
// declaration, qualified name and normative subject, and the subject of its
// owning membership where the norm fixes one.
type libraryRef struct {
	node                ast.Node
	kerml               bool
	fqn                 string
	subject, membership rdf.Term
}

// libraryNames states, for each standard library element the graph references,
// what the graph cannot otherwise say about it: its metaclass and qualified
// name, marked isLibraryElement (KerML Element::isLibraryElement), so a reader
// without the library can name what a normative id stands for. The library
// itself is not exported: the element's members, relationships and owner stay
// in the library. A library membership the graph references (an import of a
// library member) is stated as the OwningMembership of that element.
func (e *encoder) libraryNames() {
	if len(e.libraryRefs) == 0 {
		return
	}
	referenced := map[string]bool{}
	for _, t := range e.graph.Triples() {
		if t.Object.IsIRI() {
			referenced[t.Object.Value] = true
		}
	}
	subjects := make([]string, 0, len(e.libraryRefs))
	for iri := range e.libraryRefs {
		subjects = append(subjects, iri)
	}
	slices.Sort(subjects)
	named := map[string]bool{}
	for _, iri := range subjects {
		ref := e.libraryRefs[iri]
		if referenced[iri] {
			e.nameLibraryRef(ref, named)
		}
		if ref.membership.Value != "" && referenced[ref.membership.Value] && e.nameLibraryRef(ref, named) {
			e.nameLibraryMembership(ref, mOwningMembership)
		}
	}
}

// nameLibraryRef states ref's element, reporting whether it is named in the graph.
func (e *encoder) nameLibraryRef(ref libraryRef, named map[string]bool) bool {
	if done, seen := named[ref.subject.Value]; seen {
		return done
	}
	named[ref.subject.Value] = false
	metaclass := declaredMetaclass(ref.node, ref.kerml)
	switch n := ref.node.(type) {
	case *ast.Package:
		// `standard library package` (KerML 1.0 § 8.3.4.13.3 LibraryPackage).
		metaclass = mPackage
		if n.IsLibrary {
			metaclass = mLibraryPackage
		}
	case *ast.Alias:
		// An alias is a Membership, which the graph names by the membership
		// it is rather than as an element.
		return false
	}
	if metaclass == "" {
		return false
	}
	named[ref.subject.Value] = true
	e.graph.Add(ref.subject, rdf.IRI(rdf.RDFType), e.sysml(metaclass))
	e.graph.Add(ref.subject, e.sysml(pElementID), rdf.String(rdf.LocalName(ref.subject.Value)))
	stateAddress(e.graph.Add, ref.subject, ref.fqn)
	if declared, _ := naming.DeclaredNameAndMembers(ref.node); declared.Named {
		e.graph.Add(ref.subject, e.sysml(pDeclaredName), rdf.String(declared.Text))
	}
	e.graph.Add(ref.subject, e.sysml(pIsLibraryElement), rdf.Bool(true))
	return true
}

// nameLibraryMembership states ref's owning membership, a library OwningMembership of ref's element.
func (e *encoder) nameLibraryMembership(ref libraryRef, metaclass string) {
	e.graph.Add(ref.membership, rdf.IRI(rdf.RDFType), e.sysml(metaclass))
	e.graph.Add(ref.membership, e.sysml(pElementID), rdf.String(rdf.LocalName(ref.membership.Value)))
	e.graph.Add(ref.membership, e.sysml(pMemberElement), ref.subject)
	e.graph.Add(ref.membership, e.sysml(pIsLibraryElement), rdf.Bool(true))
}

// nameInheritedLibraryMembers names library elements referenced by the graph or completed properties.
func nameInheritedLibraryMembers(ctx context.Context, graph *rdf.Graph, library *Library) error {
	// The completed properties are evaluated, not written: their ids name every stub.
	ids, err := apiJSONMembershipReferenceIDs(ctx, graph, library)
	if err != nil {
		// A graph the evaluator cannot read names no inherited member; a caller gone is an error.
		return ctx.Err()
	}
	addReferencedLibraryStubs(graph, ids, library)
	return nil
}

// owningMembershipClaim, after an element's name, says what a claimed membership IRI stands for.
const owningMembershipClaim = "'s owning membership"

// claimLibrary reserves the IRIs of a library element the document links to,
// and of its owning membership, so no element declared here lands on them.
func (e *encoder) claimLibrary(sym *symbols.Symbol, fqn string) {
	node := sym.Decl
	subject := e.ids.subjectForNode(node, fqn)
	claims := []struct{ iri, standsFor string }{{subject.Value, fqn}}
	if e.ids.normativeMembership(node) {
		claims = append(claims, struct{ iri, standsFor string }{
			e.ids.owningMembershipOf(node, subject).Value, fqn + owningMembershipClaim,
		})
	}
	if e.libraryRefs == nil {
		e.libraryRefs = map[string]libraryRef{}
	}
	ref := libraryRef{node: node, kerml: kermlSymbol(sym), fqn: fqn, subject: subject}
	if e.ids.normativeMembership(node) {
		ref.membership = e.ids.owningMembershipOf(node, subject)
	}
	e.libraryRefs[subject.Value] = ref
	for _, c := range claims {
		if prior, taken := e.claim(c.iri, c.standsFor); taken && e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: fmt.Sprintf("the reference to %s", fqn),
				Note: fmt.Sprintf("the id the norm fixes for it lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
}

// claim reserves an IRI for what it stands for, returning the holder it
// collides with, if any.
func (e *encoder) claim(iri, standsFor string) (string, bool) {
	if prior, taken := e.subjects[iri]; taken && prior != standsFor {
		return prior, true
	}
	e.subjects[iri] = standsFor
	return "", false
}

// declaredKeyword records the kind keyword as written when it is a synonym of
// the canonical one, so the notation comes back as the author spelled it rather
// than rewritten. A synonym written in a shape the decoder cannot rebuild is
// refused instead: returning the canonical keyword would be a different model.
// referenced states whether the declaration names an existing feature, the
// shape a keyword with no name of its own is rebuilt from.
func (e *encoder) declaredKeyword(subject rdf.Term, node ast.Node, written, canonical, named string, referenced bool) error {
	if written == "" || written == canonical {
		return nil
	}
	if named == "" {
		// A shorter spelling of a multi-word kind keyword (`verification` for
		// `verification case`) states the same kind, so it needs no name.
		for _, word := range strings.Fields(canonical) {
			if written == word {
				return nil
			}
		}
		// `perform a` takes the feature it names in place of a name; with
		// neither, the keyword has nothing the decoder could write it before.
		if referenceMemberKeyword(written) && !referenced {
			return &UnsupportedError{
				What: fmt.Sprintf("the `%s` declaration at %s", written, e.where(node)),
				Note: fmt.Sprintf("it neither declares a name nor names the feature it refers to, the two shapes `%s` is written in, so the notation cannot be rebuilt from the graph and would come back as `%s`, a different declaration", written, canonical),
			}
		}
	}
	e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(written))
	return nil
}

// provenance emits the ProjectRef binding of a scope root as sysx: triples,
// so a graph carries the project its ids are stable within.
func (e *encoder) provenance(subject rdf.Term, node ast.Node) {
	scope := e.ids.provenance[node]
	if scope == nil {
		return
	}
	if scope.ProjectID != "" {
		e.graph.Add(subject, e.sysx(xProjectID), rdf.String(scope.ProjectID))
	}
	if scope.Branch != "" {
		e.graph.Add(subject, e.sysx(xBranch), rdf.String(scope.Branch))
	}
	if scope.Org != "" {
		e.graph.Add(subject, e.sysx(xOrg), rdf.String(scope.Org))
	}
}

// encode walks the members of one namespace, emitting the triples for each.
func (e *encoder) encode(members []ast.Node, owner string, ownerTerm rdf.Term) error {
	return e.encodeAt(members, 0, owner, ownerTerm)
}

// encodeAt is encode with the member indexes continuing an earlier member
// group's: a send's body members index after its argument parameters.
func (e *encoder) encodeAt(members []ast.Node, indexOffset int, owner string, ownerTerm rdf.Term) error {
	kept := e.names.Kept(members)
	spans := make([]source.Span, len(kept))
	for i, member := range kept {
		spans[i] = member.Span()
	}
	regions := e.src.tile(spans)
	// Members written on their owner's own lines, such as an accept's payload,
	// are part of its text: the owner is written whole or rebuilt whole.
	inline := !e.src.wholeLines(regions)
	if ownerTerm.Value == "" && len(regions) > 0 {
		// The document has no subject: roots sharing a line each keep their
		// slice of it, and what follows the last root is that root's.
		inline = false
		e.src.shareLines(regions, spans)
		regions[len(regions)-1].end = len(e.src.text)
	}
	if !inline && len(regions) > 0 && ownerTerm.Value != "" {
		body := region{regions[0].start, regions[len(regions)-1].end}
		if prior, ok := e.bodies[ownerTerm]; ok {
			body = region{min(prior.start, body.start), max(prior.end, body.end)}
		}
		e.bodies[ownerTerm] = body
	}
	noteRegions := e.src.tokenBounded(regions, spans)
	if len(regions) > 0 && ownerTerm.Value != "" {
		body := region{noteRegions[0].start, noteRegions[len(noteRegions)-1].end}
		if prior, ok := e.noteBodies[ownerTerm]; ok {
			body = region{min(prior.start, body.start), max(prior.end, body.end)}
		}
		e.noteBodies[ownerTerm] = body
	}
	return e.encodeMembers(kept, regions, noteRegions, inline, owner, ownerTerm, indexOffset)
}

// encodeInline walks members whose lines interleave with their owner's own
// notation, so the owner is written whole or rebuilt whole.
func (e *encoder) encodeInline(members []ast.Node, owner string, ownerTerm rdf.Term) error {
	return e.encodeInlineAt(members, 0, owner, ownerTerm)
}

// encodeInlineAt is encodeInline with the member indexes continuing an earlier
// member group's: a transition's body members index after its effect's.
func (e *encoder) encodeInlineAt(members []ast.Node, indexOffset int, owner string, ownerTerm rdf.Term) error {
	kept := e.names.Kept(members)
	return e.encodeMembers(kept, make([]region, len(kept)), make([]region, len(kept)), true, owner, ownerTerm, indexOffset)
}

func (e *encoder) encodeMembers(kept []ast.Node, regions, noteRegions []region, inline bool, owner string, ownerTerm rdf.Term, indexOffset int) error {
	for i, member := range kept {
		node, visibility := naming.UnwrapMember(member)
		if node == nil {
			continue
		}
		// The FinalNode a member-attached `then` introduces is its edge's
		// target end, not a member of its own: `then done;` is one
		// SuccessionAsUsage reaching the library's done feature. The edge
		// carries the node's lines, the text `then done;` was written as.
		encodes := !e.names.Absorbed[node]
		if !encodes {
			regions[i+1] = regions[i]
			noteRegions[i+1] = noteRegions[i]
		}
		if encodes {
			h := memberHead{node: node, visibility: visibility, owner: ownerTerm, index: i + indexOffset,
				lines: regions[i], noteLines: noteRegions[i], inline: inline, typeFeature: isTypeFeatureMember(member), last: i == len(kept)-1}
			if err := e.encodeMember(h, owner); err != nil {
				return err
			}
		}
	}
	return nil
}

// mint reserves the subject IRI of the element node declares as fqn.
func (e *encoder) mint(node ast.Node, fqn string) (rdf.Term, error) {
	subject := e.ids.subjectForNode(node, fqn)
	if prior, taken := e.claim(subject.Value, fqn); taken {
		return rdf.Term{}, &UnsupportedError{
			What: fmt.Sprintf("the declaration of %s at %s", fqn, e.where(node)),
			Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
		}
	}
	e.minted = append(e.minted, mintedSubject{iri: subject.Value, fqn: fqn, at: e.where(node)})
	return subject, nil
}

// writtenDeclarations are the declarations the writer writes, in document order:
// every collected node but an absorbed final node (encodeMembers) and the
// statement a named send or assignment is written as (indexTriggerMembers).
func (e *encoder) writtenDeclarations() []ast.Node {
	statements := map[ast.Node]bool{}
	for node := range e.names.FQN {
		if usage, ok := node.(*ast.Usage); ok {
			if statement := naming.NodeStatement(usage); statement != nil {
				statements[statement] = true
			}
		}
	}
	nodes := make([]ast.Node, 0, len(e.names.FQN))
	for node := range e.names.FQN {
		if !e.names.Absorbed[node] && !statements[node] {
			nodes = append(nodes, node)
		}
	}
	slices.SortFunc(nodes, func(a, b ast.Node) int { return a.Span().Offset - b.Span().Offset })
	return nodes
}

// parentDeclarations maps each written declaration to the declaration its qualified
// name is nested in, nil for a root.
func (e *encoder) parentDeclarations() map[ast.Node]ast.Node {
	byFQN := make(map[string]ast.Node, len(e.names.FQN))
	for node, fqn := range e.names.FQN {
		byFQN[fqn] = node
	}
	out := make(map[ast.Node]ast.Node, len(e.names.FQN))
	for node, fqn := range e.names.FQN {
		if i := strings.LastIndex(fqn, "::"); i >= 0 {
			out[node] = byFQN[fqn[:i]]
		}
	}
	return out
}

// writtenOwningMembership is the subject written as the owning membership of the
// declaration at node, as the walk writes it: none for a root, for a relationship or
// node its owner writes directly (imports, entry/exit/do members, filters, a one-ended `first`,
// a dependency's prefix metadata); the owning entry/exit/do member itself for the action it
// performs; else a membership minted beside the member.
func (e *encoder) writtenOwningMembership(node, parent ast.Node, fqn string) (rdf.Term, bool) {
	if !strings.Contains(fqn, "::") {
		return rdf.Term{}, false
	}
	switch n := node.(type) {
	case *ast.EntryMember, *ast.ExitMember, *ast.DoMember:
		if bareSubactionKind(n) == "" {
			return rdf.Term{}, false
		}
	case *ast.Import, *ast.FilterMember:
		return rdf.Term{}, false
	case *ast.PrefixMetadata:
		if _, dependency := parent.(*ast.Dependency); dependency {
			return rdf.Term{}, false
		}
	case *ast.InitialNode:
		if n.Successor == nil { // `first X;` marks the start; `first X then Y` is a succession member
			return rdf.Term{}, false
		}
	case *ast.Usage:
		switch parent.(type) {
		case *ast.EntryMember, *ast.ExitMember, *ast.DoMember:
			return e.ids.subjectForNode(parent, e.names.FQN[parent]), true
		}
	}
	return e.ids.owningMembershipOf(node, e.ids.subjectForNode(node, fqn)), true
}

// mintDeclarations makes the claims writing the declarations would — each subject
// (mint) and a member's owning membership (head) — so colliding ids refuse the model.
func (e *encoder) mintDeclarations() error {
	parents := e.parentDeclarations()
	for _, node := range e.writtenDeclarations() {
		fqn := e.names.FQN[node]
		if _, err := e.mint(node, fqn); err != nil {
			return err
		}
		membership, ok := e.writtenOwningMembership(node, parents[node], fqn)
		if !ok || membership == e.ids.subjectForNode(parents[node], e.names.FQN[parents[node]]) {
			continue // no membership of its own to claim
		}
		if prior, taken := e.claim(membership.Value, fqn+owningMembershipClaim); taken {
			return &UnsupportedError{
				What: fmt.Sprintf("the owning membership of %s", fqn),
				Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
	return nil
}

// head types an element and states its identity, position and membership in
// its owner; a metaclass this mapping invents is typed in the OpenSysML namespace.
// lines is the text of the member, wrapper and all, unless inline: one written
// on its owner's own lines is part of the owner's text.
type memberHead struct {
	node       ast.Node
	visibility ast.Visibility
	fqn        string
	owner      rdf.Term
	index      int
	metaclass  rdf.Term
	lines      region
	noteLines  region
	inline     bool
	// typeFeature marks a KerML `member` (TypeFeatureMember): a feature its type
	// owns through a plain OwningMembership rather than a FeatureMembership.
	typeFeature bool
	// last marks the body's closing member, which a constraint body writes back
	// bare as its result expression.
	last bool
	// membershipClass, when set, is the metaclass the minted membership is
	// typed with instead of FeatureMembership — the SubjectMembership of a
	// `subject` member or the RequirementConstraintMembership of a `require`
	// member — and membershipExtra adds the metaclass's own ends to it.
	membershipClass string
	membershipExtra func(rdf.Term)
	// local is the subject of a declaration inside an expression body, which has
	// no qualified name and no owning namespace: the body positions it.
	local rdf.Term
}

// sourceRange states where subject's declaration is written: its first and
// last position, 1-based, as a diagnostic's span locates what it reports.
func (e *encoder) sourceRange(subject rdf.Term, span source.Span) {
	if span.Len <= 0 {
		return
	}
	// A declaration's span runs to the next token; its range ends where its
	// last token does, before any whitespace, note or comment that follows.
	last := e.src.declarationEnd(span)
	if last <= span.Offset {
		return
	}
	lines := e.file.Lines()
	start, end := lines.PosAt(span.Offset), lines.PosAt(last)
	e.graph.Add(subject, e.sysx(xSourceLine), rdf.Int(start.Line))
	e.graph.Add(subject, e.sysx(xSourceColumn), rdf.Int(start.Col))
	e.graph.Add(subject, e.sysx(xSourceEndLine), rdf.Int(end.Line))
	e.graph.Add(subject, e.sysx(xSourceEndColumn), rdf.Int(end.Col))
}

func (e *encoder) head(subject rdf.Term, h memberHead) {
	node, visibility, fqn, ownerTerm, index, metaclass, lines, inline :=
		h.node, h.visibility, h.fqn, h.owner, h.index, h.metaclass, h.lines, h.inline
	e.graph.Add(subject, rdf.IRI(rdf.RDFType), metaclass)
	if h.local.Value == "" {
		stateAddress(e.graph.Add, subject, fqn)
		e.offsets[subject.Value] = node.Span().Offset
		e.sourceRange(subject, node.Span())
	}
	// The id an API reader addresses the element by, which is the id its own
	// IRI ends in, so the two cannot disagree.
	e.graph.Add(subject, e.sysml(pElementID), rdf.String(rdf.LocalName(subject.Value)))
	e.graph.Add(subject, e.sysx(xMemberIndex), rdf.Int(index))
	if !inline {
		e.regions[subject] = lines
	}
	if h.noteLines != (region{}) {
		e.noteRegions[subject] = h.noteLines
	}
	if language := languageName(e.file.Kind()); ownerTerm.Value == "" && h.local.Value == "" && language != "" {
		e.graph.Add(subject, e.sysx(xSourceLanguage), rdf.String(language))
	}
	if e.ids.declaredIDAt(node) {
		e.graph.Add(subject, e.sysx(xDeclaredID), rdf.Bool(true))
	}
	if e.ids.declaredAboutAt(node) {
		e.graph.Add(subject, e.sysx(xDeclaredIDAbout), rdf.Bool(true))
	}
	e.provenance(subject, node)
	membership := rdf.Term{}
	if ownerTerm.Value != "" {
		// Only a namespace is an owningNamespace; a relationship owner is
		// stated by sysml:owner and the ownership owningMembership wires.
		if !isRelationship(e.metaclassOf(ownerTerm)) {
			e.graph.Add(subject, e.sysml(pOwningNamespace), ownerTerm)
		}
		_, crossing := node.(*ast.CrossFeatureMember)
		role := membershipRole{
			result:  ast.IsExpression(node),
			variant: e.variantMember(node, ownerTerm),
			plain:   crossing || h.typeFeature,
		}
		membership = e.owningMembership(node, subject, ownerTerm, fqn, role, h.membershipClass, h.membershipExtra)
	}
	if keyword := visibilityKeyword(visibility); keyword != "" {
		// The membership states the visibility a member is declared with; a
		// relationship, such as an import, states its own.
		visible := subject
		if membership.Value != "" {
			visible = membership
		}
		e.graph.Add(visible, e.sysml(pVisibility), rdf.String(keyword))
	}
}

// encodeMember maps one member: h.node is the declaration inside its membership
// wrapper and h.lines the text of the member, wrapper and all, unless inline;
// owner is the qualified name of the namespace the member is declared in, or of
// the member whose expression body declares it when h.local names it.
func (e *encoder) encodeMember(h memberHead, owner string) error {
	node, ownerTerm, index := h.node, h.owner, h.index
	// collect has already fixed this member's qualified name: a name a
	// sibling of the same owner declared first is addressed by position there.
	fqn, collected := e.names.FQN[node]
	if !collected {
		fqn = naming.Qualify(owner, e.names.EffectiveName(node), index)
	}
	subject := h.local
	local := subject.Value != ""
	// within is the member the expressions written here are part of.
	within := fqn
	if local {
		if err := e.localShape(node); err != nil {
			return err
		}
		fqn, within = "", owner
	} else {
		var err error
		if subject, err = e.mint(node, fqn); err != nil {
			return err
		}
		e.derivedName(subject, node, e.metadataBodies[owner])
	}
	if kind := bareSubactionKind(node); kind != "" {
		h.membershipClass = mSubaction
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pKind), rdf.String(kind))
			e.graph.Add(membership, e.sysx(xSubactionKind), rdf.String(kind))
		}
	}
	if e.effects[node] {
		h.membershipClass = mTransitionFeatureMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pKind), rdf.String("effect"))
			e.graph.Add(membership, e.sysml(pTransitionFeature), subject)
			e.graph.Add(ownerTerm, e.sysml(pEffectAction), subject)
		}
	}
	if accepter, ok := e.acceptPayloads[node]; ok {
		// An accept node's payload is its payloadParameter, owned as a
		// parameter (SysML.xtext AcceptNodeDeclaration, PayloadParameterMember).
		h.membershipClass = mParameterMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pOwnedMemberParameter), subject)
			e.graph.Add(accepter, e.sysml(pParameter), subject)
			e.graph.Add(accepter, e.sysml(pInput), subject)
			e.graph.Add(accepter, e.sysml(pPayloadParameter), subject)
		}
	}
	if property, ok := e.triggerParams[node]; ok {
		h.membershipClass = mParameterMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pOwnedMemberParameter), subject)
			e.graph.Add(ownerTerm, e.sysml(pParameter), subject)
			e.graph.Add(ownerTerm, e.sysml(pInput), subject)
			if property != "" {
				e.graph.Add(ownerTerm, e.sysml(property), subject)
			}
		}
	}
	// A bare expression among a body's members is the result the body computes.
	result := ast.IsExpression(node)
	head := func(metaclass rdf.Term) {
		h.fqn, h.metaclass = fqn, metaclass
		e.head(subject, h)
	}
	// A body's members are those of the namespace the member declares; a local
	// member's body declares into the expression body it lies in.
	members := func(members []ast.Node) error {
		if local {
			return e.bodyDeclarations(subject, subject, within, nil, nil, members)
		}
		return e.encode(members, fqn, subject)
	}

	switch n := node.(type) {
	case *ast.Package:
		// `library package` is a LibraryPackage (KerML 1.0 § 8.3.4.13.3), `standard` its isStandard.
		if n.IsLibrary {
			head(rdf.SysMLTerm(mLibraryPackage))
		} else {
			head(rdf.SysMLTerm(mPackage))
		}
		e.ident(subject, n.Ident)
		e.flags(subject, []boolProperty{{pIsStandard, n.IsStandard}})
		if err := e.prefixes(subject, fqn, n.Prefixes, len(e.names.Kept(n.Members))); err != nil {
			return err
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Members)

	case *ast.Namespace:
		head(rdf.SysMLTerm("Namespace"))
		e.ident(subject, n.Ident)
		if err := e.prefixes(subject, fqn, n.Prefixes, len(e.names.Kept(n.Members))); err != nil {
			return err
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Members)

	case *ast.Definition:
		metaclass, ok := definitionMetaclassOf(n)
		if !ok {
			return &UnsupportedError{What: fmt.Sprintf("definition kind %q at %s", n.Kind, e.where(n))}
		}
		head(rdf.SysMLTerm(metaclass))
		e.ident(subject, n.Ident)
		// An individual definition owns its empty Multiplicity first, before its prefix
		// metadata and its head's clauses (SysML.xtext OccurrenceDefinitionPrefix).
		e.defaultMultiplicity(subject, n, nil)
		if written := defFormKeyword(n, metaclass); written != "" {
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(written))
		} else if err := e.declaredKeyword(subject, n, n.Keyword, metaclassDefinitionKeyword(n.Kind), n.Ident.Name, false); err != nil {
			return err
		}
		e.flags(subject, []boolProperty{
			{"isAbstract", n.IsAbstract || n.IsVariation || n.Kind == ast.DefEnumeration},
			{"isVariation", n.IsVariation || n.Kind == ast.DefEnumeration},
			{"isAll", n.IsAll},
			// A ConnectionDefinition is sufficient though no keyword notates it (SysML v2.1 §8.3.13.3).
			{"isSufficient", ontology.IsAncestorOrSelf(metaclass, "ConnectionDefinition")},
			{"isConstant", n.IsConstant},
			{"isEvent", n.IsEvent},
			{"isIndividual", n.IsIndividual},
			{"isParallel", n.IsParallel},
		})
		if err := e.prefixes(subject, fqn, n.Prefixes, len(e.names.Kept(n.Members))); err != nil {
			return err
		}
		e.relationships(subject, owner, n.Relationships)
		if ontology.IsAncestorOrSelf(metaclass, "Association") {
			e.associationRelatedTypes(subject, n)
		}
		if n.Kind == ast.DefPort {
			// Every port definition owns its conjugate (SysML.xtext
			// ConjugatedPortDefinitionMember), which the `~P` typing of a
			// conjugated port usage resolves to.
			e.conjugatedPortDefinition(subject, fqn, n)
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Members)

	case *ast.Usage:
		inBody := !local && e.metadataBodies[owner]
		metaclass, ok := usageMetaclassOf(n, inBody, e.file.Kind() == source.KindKerML)
		if e.performed[n] {
			metaclass = mPerform
		}
		if metaclass == mSuccessionFlowUsage && e.file.Kind() == source.KindKerML {
			// A KerML flow is written as the FlowUsage its reader takes; so is a succession flow.
			metaclass = mFlowUsage
		}
		if metaclass == mAcceptAction {
			e.acceptPayloads[acceptPayload(n)] = subject
		}
		payload := e.names.PayloadFeatures[n]
		if payload {
			// A flow owns its payload through a FeatureMembership
			// (SysML-textual-bnf FlowPayloadFeatureMember, :845-846).
			metaclass, ok = mPayloadFeature, true
			if !n.Ident.Declared() && e.declaredPayload(n) {
				e.graph.Add(subject, e.sysx(xDeclaredPayload), rdf.Bool(true))
			}
			h.membershipClass = mFeatureMembership
			h.membershipExtra = func(membership rdf.Term) {
				e.graph.Add(membership, e.sysml(pOwnedMemberFeature), subject)
				e.graph.Add(membership, e.sysml(pOwningType), ownerTerm)
				e.graph.Add(ownerTerm, e.sysml(pOwnedFeature), subject)
				e.graph.Add(ownerTerm, e.sysml(pOwnedFeatureMembership), membership)
			}
		}
		if !ok {
			return &UnsupportedError{What: fmt.Sprintf("usage kind %q at %s", n.Kind, e.where(n))}
		}
		// An actor or stakeholder member is a parameter its membership owns (SysML.xtext
		// ActorMember & co.): the membership's metaclass is the parameter kind, the parameter a usage.
		parameterClass, parameterEnd := parameterMembership(n.Kind)
		if n.IsResult {
			// A `return` member is the result parameter its ReturnParameterMembership
			// owns (SysML.xtext ReturnParameterMember).
			parameterClass, parameterEnd = mReturnParameterMembership, pOwnedMemberParameter
		}
		if e.loopBodies[n] || e.ifBranches[n] != nil {
			// A loop's written body, or a conditional's branch, is the parameter it owns
			// (SysML.xtext ActionBodyParameterMember).
			parameterClass, parameterEnd = mParameterMembership, pOwnedMemberParameter
		}
		if parameterClass != "" {
			h.membershipClass = parameterClass
			h.membershipExtra = func(membership rdf.Term) {
				e.graph.Add(membership, e.sysml(parameterEnd), subject)
				e.graph.Add(membership, e.sysml(pOwnedMemberParameter), subject)
			}
		}
		// A `render`/`frame` member likewise is a RenderingUsage/ConcernUsage its
		// membership owns (SysML.xtext ViewRenderingMember, FramedConcernMember).
		if class, end, kind := memberOwnedUsage(n.Kind); class != "" {
			h.membershipClass = class
			h.membershipExtra = func(membership rdf.Term) {
				e.graph.Add(membership, e.sysml(end), subject)
				if kind != "" {
					e.graph.Add(membership, e.sysml(pKind), rdf.String(kind))
					e.graph.Add(membership, e.sysml(pOwnedConstraint), subject)
				}
			}
		}
		if n.IsVerifiedRequirement() {
			// A requirement body's `verify r;` is the RequirementUsage its
			// RequirementVerificationMembership owns, not a satisfy
			// (SysML-textual-bnf RequirementVerificationMember).
			metaclass = usageMetaclass[ast.UsageRequirement]
			h.membershipClass = mRequirementVerificationMembership
			h.membershipExtra = func(membership rdf.Term) {
				e.graph.Add(membership, e.sysml(pKind), rdf.String("requirement"))
				e.graph.Add(membership, e.sysml(pOwnedRequirement), subject)
				e.graph.Add(membership, e.sysml(pOwnedConstraint), subject)
			}
		}
		implicitTarget := e.implicitMetadataBodyTarget(inBody, n)
		variantTarget := e.variantReferenceTarget(n)
		// The syntax makes a VariantReference, whether or not its name resolves.
		variantReference := n.IsVariantReference()
		if variantReference {
			// A bare `variant x;` is a VariantReference (SysML-textual-bnf
			// :343-345): a ReferenceUsage subsetting the feature x names, which
			// names it, rather than a new usage declaring x.
			metaclass = mReferenceUsage
		}
		head(rdf.SysMLTerm(metaclass))
		_, trigger := e.triggerParams[n]
		directed := trigger || directionKeyword(n.Direction) != "" || parameterClass != ""
		if ontology.IsAncestorOrSelf(metaclass, mFeature) {
			// Feature::isComposite is authored, not derived, so it is stated true or
			// false alike (the OMG API JSON shape); a SysML usage takes its kind's value unless `ref`.
			composite := n.IsComposite || e.file.Kind() != source.KindKerML && !n.IsReference &&
				usageCompositeByDefault(e.graph, e.metaclassOf, graphOwnership(e.graph), subject, directed, n.IsEnd)
			e.graph.Add(subject, e.sysml("isComposite"), rdf.Bool(composite))
		}
		if !naming.ShorthandRelationship(n) {
			if implicitTarget.Value != "" || variantReference {
				// A metadata body's `name = …` redefines the metadata
				// definition's feature of that name, and a `variant x;`
				// references x; neither declares a name.
				if n.Ident.HasShortName() {
					e.graph.Add(subject, e.sysml(pDeclaredShortName), rdf.String(n.Ident.ShortName))
				}
			} else {
				e.ident(subject, n.Ident)
			}
		}
		switch {
		case payload:
			// A payload is written after `of` with no kind keyword of its own.
		case n.DeclaredMessage():
			// `message` and `abstract flow` state one FlowUsage (SysML v2 8.2.2.16
			// Message), so only the keyword tells a message with no events apart.
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(n.Keyword))
		case verbatimUsage(n):
			// A verbatim head is reproduced as written, so its keyword needs no
			// reconstructing and never has to be refused.
		case bareAcceptNode(n, e.text(n)):
			// The `action` of an accept node is optional and the parser records it
			// either way, so what the author wrote is read from the source.
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("accept"))
		case n.PerformKeywordImplied(), n.Keyword == "" && !e.wroteKindKeyword(n):
			// A feature written with no kind keyword (`in x : Real;`) takes its kind
			// from its owner; writing that kind's keyword back would declare more.
			e.graph.Add(subject, e.sysx(xImplicitKind), rdf.Bool(true))
		default:
			if err := e.declaredKeyword(subject, n, n.Keyword, metaclassUsageKeyword(n.Kind), n.Ident.Name, referencesFeature(n)); err != nil {
				return err
			}
		}
		// The prefix a kind keyword was qualified with (`assume constraint c`) is
		// part of the declaration; `assert` is the AssertConstraintUsage metaclass.
		if n.PrefixKeyword != "" && !assertedConstraint(n) && !prefixCarriedByGraph(n, metaclass) {
			e.graph.Add(subject, e.sysx(xDeclaredPrefix), rdf.String(n.PrefixKeyword))
		}
		// A trigger's parameters declare nothing of their own: their owning type
		// is the AcceptActionUsage the trigger implies, an action.
		_, triggerParam := e.triggerParams[n]
		triggerVaries := triggerParam && e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction)
		// So does a loop's written body, a parameter of the loop.
		if branch := e.ifBranches[n]; branch != nil {
			e.graph.Add(subject, e.sysx(xBranchKind), rdf.String(branch.Kind.String()))
		}
		bodyVaries := (e.loopBodies[n] || e.ifBranches[n] != nil) && e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction)
		// portionKind is a property of OccurrenceUsage alone: `snapshot attribute` states none (SysML 8.3.9).
		var portion string
		if ontology.IsAncestorOrSelf(metaclass, "OccurrenceUsage") {
			portion = portionKeyword(n.Portion)
		}
		e.flags(subject, []boolProperty{
			{"isAbstract", n.IsAbstract || n.IsVariation || n.DeclaredMessage()},
			{"isVariation", n.IsVariation},
			{"isVariant", e.variantMember(n, ownerTerm)},
			{"isNegated", n.IsNegated},
			{"isReference", n.IsReference},
			{"isAll", n.IsAll},
			{"isEnd", n.IsEnd},
			{"isChain", n.IsChain},
			// A declared end that varies in time is constant though `constant` is not notated (SysML v2.1 §8.2.2.6.1).
			{"isConstant", n.IsConstant || (n.IsEnd && ontology.IsAncestorOrSelf(metaclass, "Usage") && e.usageMayTimeVary(n))},
			// A payload is a PayloadFeature, a KerML Feature with no `var` keyword.
			{"isVariable", !payload && (e.usageIsVariable(n) || triggerVaries || bodyVaries)},
			{"mayTimeVary", ontology.IsAncestorOrSelf(metaclass, "Usage") && (e.usageMayTimeVary(n) || triggerVaries || bodyVaries)},
			{"isEvent", n.IsEvent && metaclass != mEventOccurrenceUsage},
			{"isIndividual", n.IsIndividual},
			// A snapshot or timeslice is a portion by its kind (OccurrenceUsage::portionKind).
			{"isPortion", n.IsPortion || portion != ""},
			{"isDerived", n.IsDerived},
			{"isOrdered", n.IsOrdered},
			{"isAccept", n.IsAccept},
			{"isResult", n.IsResult},
			{"isParallel", n.IsParallel},
		})
		e.nonunique(subject, n.IsNonunique)
		// `: ~P` types the port by P's conjugate; the usage owns no Conjugation
		// of its own, so Type::isConjugated stays false on it.
		if n.HasConjugatedTyping() {
			e.graph.Add(subject, e.sysx(xConjugatedTyping), rdf.Bool(true))
		}
		if err := e.prefixes(subject, fqn, n.Prefixes, e.names.PrefixIndex(n)); err != nil {
			return err
		}
		if n.IsAccept || e.triggerParams[n] == pPayloadParameter {
			// An accept's payload is inout, as the payload of Actions::AcceptAction it redefines is (SysML 8.4.13.6).
			e.graph.Add(subject, e.sysml(pDirection), rdf.String(directionKeyword(ast.DirInOut)))
		} else if trigger {
			// An accept's receiver is an input (SysML.xtext NodeParameterMember).
			e.graph.Add(subject, e.sysml(pDirection), rdf.String("in"))
		} else if keyword := directionKeyword(n.Direction); keyword != "" {
			e.graph.Add(subject, e.sysml(pDirection), rdf.String(keyword))
		} else if parameterClass != "" {
			// A parameter member is read `in` when it states no direction of its own.
			e.graph.Add(subject, e.sysml(pDirection), rdf.String("in"))
		}
		if portion != "" {
			e.graph.Add(subject, e.sysml(pPortionKind), rdf.String(portion))
		}
		if n.IsEnd {
			relationships := make([]*ast.Relationship, 0, len(n.Relationships))
			for _, rel := range nodeRelationships(n, metaclass) {
				if rel != nil && rel.Kind == ast.RelReferences && rel.Target != nil {
					if _, err := e.endReferences(subject, rel.Target); err != nil {
						return err
					}
					continue
				}
				relationships = append(relationships, rel)
			}
			e.relationships(subject, owner, relationships)
		} else {
			e.linkStatedMessageEvents(n)
			e.relationships(subject, owner, nodeRelationships(n, metaclass))
		}
		if err := e.multiplicity(subject, within, n.Multiplicity); err != nil {
			return err
		}
		if err := e.crossFeature(subject, fqn, n); err != nil {
			return err
		}
		if implicitTarget.Value != "" {
			e.headRelationship(subject, ast.RelRedefines, implicitTarget, nil)
			e.graph.Add(subject, e.sysx(xImplicitRedefinition), rdf.Bool(true))
		}
		if variantTarget.Value != "" {
			e.headRelationship(subject, ast.RelReferences, variantTarget, nil)
		}
		if err := e.featureValue(subject, within, n.Value, n.ValueIsDefault, n.ValueIsInitial); err != nil {
			return err
		}
		// A `satisfy R by s` head states its subject through a SubjectMembership
		// holding an unnamed reference to s (SysML.xtext SatisfyRequirementUsage).
		if err := e.subjectParameters(subject, within, e.ids.declSym[n], n.Relationships); err != nil {
			return err
		}
		// A declaration head that binds ends (connect/bind/flow/succession),
		// a transition, an accept action or a satisfy usage states its ends
		// and form structurally, since the properties above do not.
		// A flow owns its payload ahead of its ends, as the pilot orders them (SysML.xtext FlowDeclaration).
		if payload := e.names.PayloadOf(n); payload != nil {
			h := memberHead{node: payload, owner: subject, index: e.names.CrossFeatureIndex(n), inline: true}
			if err := e.encodeMember(h, fqn); err != nil {
				return err
			}
		}
		if verbatimUsage(n) {
			if err := e.bindingEnds(subject, within, n); err != nil {
				return err
			}
			e.endForm(subject, n)
		}
		if statement := naming.NodeStatement(n); statement != nil {
			// The node is the statement it is written as: its parts are the
			// node's own, not a member's.
			discard := func(rdf.Term) {
				// The statement is the node itself, so its term is already subject.
			}
			_, err := e.encodeBehavior(statement, discard, subject, fqn, within, 0)
			return err
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		if n.Terminates != nil {
			// `action stop terminate process;` names the occurrence it terminates after its head.
			if err := e.expression(subject, e.sysx(xExpression), xExpression, within, n.Terminates.Target); err != nil {
				return err
			}
		}
		if !local && (inBody || n.Kind == ast.UsageMetadata) {
			e.metadataBodies[fqn] = true
		}
		if err := members(naming.BodyMembers(n)); err != nil {
			return err
		}
		e.defaultMultiplicity(subject, n, n.Multiplicity)
		if metaclass == mAcceptAction {
			// After the payload: the receiver is the action's second parameter
			// (AcceptActionUsage::receiverArgument).
			return e.acceptReceiver(n, subject, fqn)
		}
		return nil

	case *ast.Import:
		if n.FilterExpr != nil {
			// `import X::*[c]` is a NamespaceImport of a filter package it owns
			// (SysML.xtext FilterPackage): the package imports X and filters it.
			head(rdf.SysMLTerm(importMetaclass(mNamespaceImport, mNamespaceExpose, n.IsExpose)))
			e.flags(subject, []boolProperty{{pIsImportAll, n.IsAll}})
			if err := e.filterPackage(subject, ownerTerm, within, n); err != nil {
				return err
			}
		} else {
			// A membership import names a membership, minted once the walk reaches
			// the member, so it is written after the walk.
			e.importTarget(subject, ownerTerm, head, n)
			e.flags(subject, []boolProperty{
				{pIsImportAll, n.IsAll},
				{pIsRecursive, n.IsRecursive},
			})
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Body)

	case *ast.Alias:
		// An alias is a Membership naming its member (KerML 1.0 § 8.3.2.4.3, KerML.xtext AliasMember).
		head(rdf.SysMLTerm(mMembership))
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("alias"))
		if n.Ident.HasName() {
			e.graph.Add(subject, e.sysml(pMemberName), rdf.String(n.Ident.Name))
		}
		if n.Ident.HasShortName() {
			e.graph.Add(subject, e.sysml(pMemberShortName), rdf.String(n.Ident.ShortName))
		}
		target := e.reference(n.For)
		e.graph.Add(subject, e.sysml(pMemberElement), target)
		if target.IsIRI() {
			e.membershipEnds(subject, ownerTerm, target)
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Body)

	case *ast.RelationshipMember:
		form, ok := relationshipElementForm[n.Kind]
		if n.Conjugated {
			form, ok = conjugationForm, true
		}
		if !ok {
			return &UnsupportedError{What: fmt.Sprintf("the %s relationship at %s", n.Keyword, e.where(n))}
		}
		head(rdf.SysMLTerm(form.metaclass))
		e.ident(subject, n.Ident)
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(n.Keyword))
		if n.PrefixKeyword != "" {
			e.graph.Add(subject, e.sysx(xDeclaredPrefix), rdf.String(n.PrefixKeyword))
		}
		e.relationshipEnd(subject, owner, form.source, n.Source)
		e.relationshipEnd(subject, owner, form.target, n.Target)
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Members)

	case *ast.Dependency:
		head(rdf.SysMLTerm("Dependency"))
		e.ident(subject, n.Ident)
		for _, client := range n.Clients {
			e.graph.Add(subject, e.sysml(pClient), e.reference(client))
		}
		for _, supplier := range n.Suppliers {
			e.graph.Add(subject, e.sysml(pSupplier), e.reference(supplier))
		}
		if err := e.prefixes(subject, fqn, n.Prefixes, len(e.names.Kept(n.Body))); err != nil {
			return err
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Body)

	case *ast.Comment:
		head(rdf.SysMLTerm("Comment"))
		e.ident(subject, n.Ident)
		for _, about := range n.About {
			e.headRelationship(subject, ast.RelAnnotates, e.reference(about), about)
		}
		if n.Locale != "" {
			e.graph.Add(subject, e.sysml(pLocale), rdf.String(source.StringValue(n.Locale)))
		}
		e.graph.Add(subject, e.sysml(pBody), rdf.String(source.CommentBody(e.src.slice(n.BodySpan))))
		return nil

	case *ast.Documentation:
		head(rdf.SysMLTerm(mDocumentation))
		e.documentation(subject, n)
		return nil

	case *ast.TextualRepresentation:
		head(rdf.SysMLTerm("TextualRepresentation"))
		e.ident(subject, n.Ident)
		e.graph.Add(subject, e.sysml(pLanguage), rdf.String(source.StringValue(n.Language)))
		e.graph.Add(subject, e.sysml(pBody), rdf.String(source.CommentBody(e.src.slice(n.BodySpan))))
		return nil

	case *ast.MultiplicityDecl:
		// The declaration is the Multiplicity itself: a MultiplicityRange when it
		// states bounds, a plain Multiplicity when it only subsets another.
		if n.Range != nil {
			head(rdf.SysMLTerm(mMultiplicityRange))
		} else {
			head(rdf.SysMLTerm(mMultiplicityClass))
		}
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("multiplicity"))
		e.ident(subject, n.Ident)
		if err := e.multiplicityBounds(subject, subject, within, n.Range); err != nil {
			return err
		}
		// A MultiplicitySubset states its bounds by subsetting, not as a range.
		if n.Subsets != nil {
			e.graph.Add(subject, e.sysml(relationshipProperty[ast.RelSubsets]),
				e.reference(n.Subsets))
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return members(n.Members)

	case *ast.ConstraintMember:
		// A bare condition is an expression element of its own; the one closing
		// the body is the result the constraint evaluates (SysML.xtext
		// ownedResultExpression), owned through a ResultExpressionMembership.
		if n.Keyword == "" && n.Name == "" && n.Body == nil {
			if h.last {
				h.membershipClass = mResultExpressionMembership
			}
			head(rdf.SysMLTerm(expressionMetaclass(n.Expression)))
			e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
			if err := e.expressionStructure(subject, within, n.Expression); err != nil {
				return err
			}
			if h.last {
				if membership, ok := e.graph.Object(subject, rdf.SysML+pOwningMembership); ok {
					e.graph.Add(membership, e.sysml(pOwnedResultExpression), subject)
				}
			}
			return nil
		}
		// A keyworded condition is an AssertConstraintUsage: `assert R` states
		// the constraint it references, `assert constraint c { … }` declares a
		// nested one. `assume` has no metaclass of its own and keeps the keyword.
		head(rdf.SysMLTerm(mAssertConstraintUsage))
		if n.Name != "" {
			e.graph.Add(subject, e.sysml(pDeclaredName), rdf.String(n.Name))
		}
		if n.Keyword == "assume" {
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("assume"))
		}
		e.flags(subject, []boolProperty{{"isNegated", n.IsNegated}})
		return e.condition(subject, fqn, within, n.Expression, nil, n.Body != nil, n.Body)

	case *ast.AssumeMember:
		// An `assume` member owns its constraint usage through a
		// RequirementConstraintMembership whose kind is an assumption.
		h.membershipClass = mRequirementConstraintMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pKind), rdf.String("assumption"))
			e.graph.Add(membership, e.sysml(pOwnedConstraint), subject)
		}
		head(rdf.SysMLTerm(mConstraintUsage))
		e.constraintBodyVariability(subject, n)
		return e.requirementCondition(subject, fqn, within, requirementConditionDecl{
			prefixes: n.Prefixes, ident: n.Ident, relationships: n.Relationships, multiplicity: n.Multiplicity,
			value: n.Value, isDefault: n.ValueIsDefault, isInitial: n.ValueIsInitial,
			expression: n.Expression, reference: n.Reference, hasBody: n.HasBody, body: n.Body,
		})

	case *ast.RequireMember:
		h.membershipClass = mRequirementConstraintMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pKind), rdf.String("requirement"))
			e.graph.Add(membership, e.sysml(pOwnedConstraint), subject)
		}
		head(rdf.SysMLTerm(mConstraintUsage))
		e.constraintBodyVariability(subject, n)
		return e.requirementCondition(subject, fqn, within, requirementConditionDecl{
			prefixes: n.Prefixes, ident: n.Ident, relationships: n.Relationships, multiplicity: n.Multiplicity,
			value: n.Value, isDefault: n.ValueIsDefault, isInitial: n.ValueIsInitial,
			expression: n.Expression, reference: n.Reference, hasBody: n.HasBody, body: n.Body,
		})

	case *ast.PrefixMetadata:
		// `@M { … }` written as a member annotates its owner, or what its
		// `about` names (SysML v2 MetadataUsage).
		head(rdf.SysMLTerm(usageMetaclass[ast.UsageMetadata]))
		return e.metadataUsage(subject, fqn, owner, n, "@")

	case *ast.SubjectMember:
		// A subject parameter is the ReferenceUsage its SubjectMembership owns
		// (SysML v2 8.2.2.16 SysML.xtext SubjectMember), read in by default.
		h.membershipClass = mSubjectMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pOwnedSubjectParameter), subject)
			e.graph.Add(membership, e.sysml(pOwnedMemberParameter), subject)
		}
		head(rdf.SysMLTerm(mReferenceUsage))
		e.ident(subject, n.Ident)
		e.graph.Add(subject, e.sysml(pDirection), rdf.String("in"))
		// A usage: its isVariable is the derived Usage::mayTimeVary.
		if sym := e.ids.declSym[n]; sym != nil {
			e.flags(subject, []boolProperty{
				{"isVariable", e.ids.model.FeatureIsVariable(sym)},
				{"mayTimeVary", e.ids.model.UsageMayTimeVary(sym)},
			})
		}
		if err := e.prefixes(subject, fqn, n.Prefixes, len(e.names.Kept(n.Body))); err != nil {
			return err
		}
		if n.TypeRef != nil {
			e.headRelationship(subject, ast.RelTyping, e.reference(n.TypeRef), n.TypeRef)
		}
		e.relationships(subject, owner, n.Relationships)
		if err := e.multiplicity(subject, within, n.Multiplicity); err != nil {
			return err
		}
		if err := e.featureValue(subject, within, n.BindingExpr, n.ValueIsDefault, n.ValueIsInitial); err != nil {
			return err
		}
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		e.defaultMultiplicity(subject, n, n.Multiplicity)
		return e.encode(n.Body, fqn, subject)

	case *ast.FilterMember:
		// A `filter <cond>` member is an ElementFilterMembership owning the
		// condition expression (KerML ElementFilterMembership::condition).
		head(rdf.SysMLTerm(mElementFilterMembership))
		if err := e.expression(subject, e.sysml(pCondition), "filter", within, n.Condition); err != nil {
			return err
		}
		if condition, ok := e.graph.Object(subject, rdf.SysML+pCondition); ok {
			e.membershipEnds(subject, ownerTerm, condition)
		}
		return nil

	case *ast.ErrorNode:
		return &UnsupportedError{
			What: fmt.Sprintf("the malformed declaration at %s", e.where(n)),
			Note: "fix the syntax error before converting",
		}
	}
	// The result is the Expression element itself, owned through its
	// ResultExpressionMembership as the abstract syntax has it.
	if result {
		head(rdf.SysMLTerm(expressionMetaclass(node)))
		e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
		if err := e.expressionStructure(subject, within, node); err != nil {
			return err
		}
		if membership, ok := e.graph.Object(subject, rdf.SysML+pOwningMembership); ok {
			e.graph.Add(membership, e.sysml(pOwnedResultExpression), subject)
		}
		return nil
	}
	// A branch of `if` is an ActionUsage parameter the conditional owns through a
	// ParameterMembership (SysML.xtext ActionBodyParameterMember).
	_, isBranch := node.(*ast.IfBranchNode)
	if branch := e.ifBranches[node]; branch != nil {
		e.graph.Add(subject, e.sysx(xBranchKind), rdf.String(branch.Kind.String()))
		if _, isBranch = node.(*ast.IfActionNode); isBranch {
			// The `if` after `else` is a parameter like any other (SysML v2 § 8.2.2.17.7 IfNodeParameterMember).
			e.graph.Add(subject, e.sysml(pDirection), rdf.String("in"))
			// Held by reference in an action, it varies in time as a written branch does.
			varies := e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction)
			e.flags(subject, []boolProperty{{"isVariable", varies}, {"mayTimeVary", varies}})
		}
	}
	if isBranch {
		h.membershipClass = mParameterMembership
		h.membershipExtra = func(membership rdf.Term) {
			e.graph.Add(membership, e.sysml(pOwnedMemberParameter), subject)
		}
	}
	// A behavioral node — a control node, statement, loop, conditional, state or
	// transition — is mapped by the behavior half of this encoder.
	if handled, err := e.encodeBehavior(node, head, subject, fqn, within, index); handled {
		if err != nil {
			return err
		}
		// `#M fork f;`, `#M send x;`: an action node owns its user keywords as any member does.
		return e.prefixes(subject, fqn, ast.ActionNodePrefixes(node), e.names.PrefixIndex(node))
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the %s at %s", nodeDescription(node), e.where(node)),
		Note: rdfLimitationsNote,
	}
}

// localShape refuses a declaration an expression body cannot hold: one whose parts
// (a prefix, a cross feature, an annotation) need a qualified name to be minted under.
func (e *encoder) localShape(node ast.Node) error {
	unsupported := func(note string) error {
		return &UnsupportedError{
			What: fmt.Sprintf("the %s at %s", nodeDescription(node), e.where(node)),
			Note: note + " inside an expression body; " + rdfLimitationsNote,
		}
	}
	if len(naming.DeclaredPrefixes(node)) > 0 {
		return unsupported("a `#M` prefix annotation has no qualified name to be minted under")
	}
	switch n := node.(type) {
	case *ast.Usage:
		if n.CrossFeature != nil {
			return unsupported("an end's cross feature has no qualified name to be minted under")
		}
		return nil
	case *ast.PrefixMetadata:
		return unsupported("a `@M` annotation has no qualified name to be minted under")
	case *ast.Package, *ast.Namespace, *ast.Definition, *ast.Import, *ast.Alias,
		*ast.RelationshipMember, *ast.Dependency, *ast.Comment, *ast.Documentation,
		*ast.TextualRepresentation, *ast.MultiplicityDecl, *ast.ErrorNode:
		return nil
	}
	return unsupported("only a namespace, type, feature, relationship or annotation declaration is mapped")
}

// membershipRole marks what a member is to its owner when that decides the
// membership: result a body's result expression, which a
// ResultExpressionMembership owns; variant a usage a VariantMembership owns;
// plain a feature its type owns through a plain OwningMembership rather than a
// FeatureMembership: an end's cross feature, or a KerML `member` feature.
type membershipRole struct {
	result, variant, plain bool
}

// owningMembership wires a member to its owner the way the abstract syntax does,
// returning the membership minted between them, or the empty term when no
// membership stands between the two. The API's payloads reach a member through
// its membership, so a compact owner triple alone leaves a client walking down
// from a root with nothing to follow.
func (e *encoder) owningMembership(node ast.Node, member, owner rdf.Term, memberFQN string, role membershipRole, membershipClass string, membershipExtra func(rdf.Term)) rdf.Term {
	result, variant, plain := role.result, role.variant, role.plain
	ownerClass, memberClass := e.metaclassOf(owner), e.metaclassOf(member)
	// A metadata usage annotates its owner through an OwningMembership whatever
	// the owner is, a relationship included (SysML.xtext PrefixMetadataMember).
	metadata := memberClass == "MetadataUsage"
	switch {
	case isRelationship(ownerClass) && !metadata:
		// A relationship owns its related element itself, as a state's entry
		// membership owns the action it states.
		e.relationshipOwnership(member, owner, ownerClass, memberClass)
		return rdf.Term{}
	case isRelationship(memberClass) &&
		(ontology.IsAncestorOrSelf(memberClass, "Import") || ontology.IsAncestorOrSelf(memberClass, "Membership")):
		// A namespace owns an import or a membership-family member — an alias —
		// as an owned relationship, with no membership between; every other
		// declared relationship is a member, owned through an OwningMembership.
		e.graph.Add(member, e.sysml(pOwningRelatedElement), owner)
		e.graph.Add(owner, e.sysml(pOwnedRelationship), member)
		if ontology.IsAncestorOrSelf(memberClass, "Import") {
			e.graph.Add(member, e.sysml(pImportOwningNamespace), owner)
			e.graph.Add(owner, e.sysml(pOwnedImport), member)
		} else {
			e.graph.Add(member, e.sysml(pMembershipOwningNamespace), owner)
			e.graph.Add(owner, e.sysml(pOwnedMembership), member)
		}
		return rdf.Term{}
	}
	// A type owns a feature through a FeatureMembership, which is the membership
	// the API's payloads carry for it; anything else, a metadata usage included,
	// through an OwningMembership.
	feature := ontology.IsAncestorOrSelf(memberClass, mFeature) && isType(ownerClass) && !metadata
	// A dependency's prefix metadata is the annotating element of an Annotation
	// the dependency owns, not a member of it (SysML-textual-bnf Dependency,
	// PrefixMetadataAnnotation).
	if metadata && ownerClass == mDependency {
		annotation := e.ids.minted(rdf.RelationshipIRI(member, AnnotationSuffix), member, AnnotationSuffix)
		return e.prefixAnnotation(annotation, member, owner, memberFQN)
	}
	membership := e.ids.owningMembershipOf(node, member)
	// The membership shares the element namespace, so its IRI is reserved too.
	if prior, taken := e.claim(membership.Value, memberFQN+owningMembershipClaim); taken && e.idErr == nil {
		e.idErr = &UnsupportedError{
			What: fmt.Sprintf("the owning membership of %s", memberFQN),
			Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
		}
	}
	// A variant is a member of its variation, not a feature of it: the metamodel
	// owns it through a VariantMembership, which is an OwningMembership. An end's
	// cross feature (KerML.xtext OwnedCrossingFeatureMember) and a `member`
	// feature (KerML.xtext TypeFeatureMember) are owned the same way.
	if variant || plain {
		feature = false
	}
	metaclass := mOwningMembership
	switch {
	case membershipClass != "":
		metaclass = membershipClass
	case result:
		metaclass = mResultExpressionMembership
	case variant:
		metaclass = mVariantMembership
	case feature:
		metaclass = mFeatureMembership
	}
	e.emitMembershipCore(membership, member, owner, metaclass, !isRelationship(ownerClass))
	e.memberNames(membership, node)
	if membershipExtra != nil {
		membershipExtra(membership)
	}
	// Only a namespace has members; a relationship owner just owns the membership.
	if !isRelationship(ownerClass) {
		e.graph.Add(owner, e.sysml(pOwnedMember), member)
		e.graph.Add(owner, e.sysml(pOwnedMembership), membership)
	}
	e.graph.Add(owner, e.sysml(pOwnedRelationship), membership)
	if feature {
		e.graph.Add(membership, e.sysml(pOwnedMemberFeature), member)
		e.graph.Add(membership, e.sysml(pOwningType), owner)
		e.graph.Add(owner, e.sysml(pOwnedFeature), member)
		e.graph.Add(owner, e.sysml(pOwnedFeatureMembership), membership)
	}
	if variant {
		e.graph.Add(membership, e.sysml(pOwnedVariantUsage), member)
		// Only a definition or usage derives its variants; a package that
		// declares one still owns it through the membership the grammar states.
		if ontology.IsAncestorOrSelf(ownerClass, "Definition") || ontology.IsAncestorOrSelf(ownerClass, "Usage") {
			e.graph.Add(owner, e.sysml(pVariant), member)
			e.graph.Add(owner, e.sysml(pVariantMembership), membership)
		}
	}
	return membership
}

// AnnotationSuffix names the Annotation by which a dependency owns a prefix
// metadata usage, after the usage it owns, as `_om` names a membership.
const AnnotationSuffix = "_an"

// prefixAnnotation writes the Annotation by which owner, a relationship, owns
// the metadata usage member that annotates it.
func (e *encoder) prefixAnnotation(annotation, member, owner rdf.Term, memberFQN string) rdf.Term {
	if prior, taken := e.claim(annotation.Value, memberFQN+"'s annotation"); taken && e.idErr == nil {
		e.idErr = &UnsupportedError{
			What: fmt.Sprintf("the annotation of %s", memberFQN),
			Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
		}
	}
	e.graph.Add(annotation, rdf.IRI(rdf.RDFType), e.sysml(mAnnotation))
	e.graph.Add(annotation, e.sysml(pElementID), rdf.String(rdf.LocalName(annotation.Value)))
	e.graph.Add(annotation, e.sysml(pOwningRelatedElement), owner)
	e.graph.Add(annotation, e.sysml(pOwnedRelatedElement), member)
	e.graph.Add(annotation, e.sysml(pAnnotatingElement), member)
	e.graph.Add(annotation, e.sysml(pAnnotatedElement), owner)
	e.graph.Add(owner, e.sysml(pOwnedRelationship), annotation)
	e.graph.Add(owner, e.sysml(pOwnedAnnotation), annotation)
	e.graph.Add(member, e.sysml(pOwner), owner)
	e.graph.Add(member, e.sysml(pOwningRelationship), annotation)
	return annotation
}

// membershipEnds states a Membership's source as its owning namespace and target as its member
// (KerML 8.3.2.4.3); relatedElement is source then target (8.3.2.1.3).
func (e *encoder) membershipEnds(membership, owner, member rdf.Term) {
	e.graph.Add(membership, e.sysml(pSource), owner)
	e.graph.Add(membership, e.sysml(pTarget), member)
	e.graph.Add(membership, e.sysml(pRelatedElement), owner)
	e.graph.Add(membership, e.sysml(pRelatedElement), member)
}

// emitMembershipCore writes the shared ownership triples for a membership.
func (e *encoder) emitMembershipCore(membership, member, owner rdf.Term, metaclass string, namespace bool) {
	e.graph.Add(member, e.sysml(pOwner), owner)
	e.graph.Add(member, e.sysml(pOwningRelationship), membership)
	e.graph.Add(member, e.sysml(pOwningMembership), membership)
	e.graph.Add(membership, rdf.IRI(rdf.RDFType), e.sysml(metaclass))
	e.graph.Add(membership, e.sysml(pElementID), rdf.String(rdf.LocalName(membership.Value)))
	e.graph.Add(membership, e.sysml(pMemberElement), member)
	e.graph.Add(membership, e.sysml(pOwnedMemberElement), member)
	e.graph.Add(membership, e.sysml(pOwnedRelatedElement), member)
	e.graph.Add(membership, e.sysml(pOwningRelatedElement), owner)
	if namespace {
		e.graph.Add(membership, e.sysml(pMembershipOwningNamespace), owner)
	}
	e.membershipEnds(membership, owner, member)
}

// memberNames states Membership::memberName — the declared name, else the written naming feature's as
// sysml:name spells it, else the effective name the model derives — and memberShortName (KerML 8.3.2.4.3, 8.3.3.3.4).
func (e *encoder) memberNames(membership rdf.Term, node ast.Node) {
	name := e.names.EffectiveName(node)
	sym := e.ids.declSym[node]
	// The membership names its member by the model's effective name whatever the
	// member's identity: `require q.k;` is `k` here, positional in its id.
	if !name.Named && sym != nil && !e.ids.model.NamedByNodeParameterRole(sym) {
		name.Text, name.Named = e.ids.model.EffectiveNamed(sym)
	}
	if name.Named {
		e.graph.Add(membership, e.sysml(pMemberName), rdf.String(name.Text))
	}
	if sym == nil {
		return
	}
	if short, has := e.ids.model.EffectiveShortNamed(sym); has {
		e.graph.Add(membership, e.sysml(pMemberShortName), rdf.String(short))
	}
}

// variantMember reports whether node is a variant of its owner: a usage declared
// `variant`, or an enumerated value, which its enumeration definition owns as one.
func (e *encoder) variantMember(node ast.Node, ownerTerm rdf.Term) bool {
	usage, ok := node.(*ast.Usage)
	if !ok {
		return false
	}
	return usage.IsVariant || enumeratedValue(usage, e.metaclassOf(ownerTerm))
}

// usageIsVariable derives Feature::isVariable for a usage as the semantic model
// does: a `var` declaration, or for a SysML usage its derived mayTimeVary
// (Usage::mayTimeVary redefines isVariable, SysML v2 §8.3.6.4).
func (e *encoder) usageIsVariable(n *ast.Usage) bool {
	sym := e.ids.declSym[n]
	return sym != nil && e.ids.model.FeatureIsVariable(sym)
}

// constraintBodyVariability writes isVariable and mayTimeVary for a `require`/`assume`
// body constraint as the model derives them: a feature of an Occurrence varies (deriveUsageMayTimeVary).
func (e *encoder) constraintBodyVariability(subject rdf.Term, member ast.Node) {
	sym := e.ids.declSym[member]
	if sym == nil {
		return
	}
	e.flags(subject, []boolProperty{
		{"isVariable", e.ids.model.FeatureIsVariable(sym)},
		{"mayTimeVary", e.ids.model.UsageMayTimeVary(sym)},
	})
}

// usageMayTimeVary derives Usage::mayTimeVary (deriveUsageMayTimeVary); a KerML
// feature has no such property.
func (e *encoder) usageMayTimeVary(n *ast.Usage) bool {
	sym := e.ids.declSym[n]
	return sym != nil && !e.ids.model.IsKerMLFeature(sym) && e.ids.model.UsageMayTimeVary(sym)
}

// enumeratedValue reports whether usage is an enumerated value: an enumeration
// usage that an enumeration definition owns (SysML.xtext EnumerationUsageMember).
func enumeratedValue(usage *ast.Usage, ownerClass string) bool {
	return usage.Kind == ast.UsageEnumeration && ownerClass == definitionMetaclass[ast.DefEnumeration]
}

// relationshipOwnership wires a member owned by a relationship rather than by a
// namespace, such as a state's entry action. A relationship owns its related
// element itself, so no membership is minted between them.
func (e *encoder) relationshipOwnership(member, owner rdf.Term, ownerClass, memberClass string) {
	if isRelationship(memberClass) {
		// A relationship states the element that owns it, not an owning
		// relationship of its own, so it has no owner (KerML deriveElementOwner).
		if isRelationship(ownerClass) {
			e.graph.Add(owner, e.sysml(pOwnedRelatedElement), member)
		}
		e.graph.Add(member, e.sysml(pOwningRelatedElement), owner)
		e.graph.Add(owner, e.sysml(pOwnedRelationship), member)
		return
	}
	if through, ok := e.ownerThrough(owner, ownerClass); ok {
		e.graph.Add(member, e.sysml(pOwner), through)
	}
	e.graph.Add(owner, e.sysml(pOwnedRelatedElement), member)
	e.graph.Add(member, e.sysml(pOwningRelationship), owner)
	// Only an OwningMembership owns its member; a plain Membership (an alias,
	// a `first`) names one elsewhere and owns just its body's annotations.
	if ontology.IsAncestorOrSelf(ownerClass, "OwningMembership") {
		e.graph.Add(member, e.sysml(pOwningMembership), owner)
		e.graph.Add(owner, e.sysml(pMemberElement), member)
		e.graph.Add(owner, e.sysml(pOwnedMemberElement), member)
	}
	if ontology.IsAncestorOrSelf(ownerClass, mFeatureMembership) && ontology.IsAncestorOrSelf(memberClass, mFeature) {
		e.graph.Add(owner, e.sysml(pOwnedMemberFeature), member)
	}
}

// ownerThrough is the owner KerML derives for a member a relationship owns: the relationship's own owning
// element (Element::owner), the relationship itself while it is a membership, and none while no element
// owns the relationship, as a document's top-level import.
func (e *encoder) ownerThrough(owner rdf.Term, ownerClass string) (rdf.Term, bool) {
	if !isRelationship(ownerClass) || ontology.IsAncestorOrSelf(ownerClass, mMembership) {
		return owner, true
	}
	through := firstIRI(e.graph, owner, pOwningRelatedElement, pOwner)
	return through, through.Value != ""
}

// metaclassOf is the ontology name of the metaclass a subject is typed with,
// which is empty for a metaclass this mapping invents.
func (e *encoder) metaclassOf(subject rdf.Term) string {
	return ontology.LocalName(e.graph.Type(subject))
}

// isRelationship reports whether a metaclass relates elements rather than
// containing them, which decides whether ownership needs a membership.
func isRelationship(metaclass string) bool {
	return ontology.IsAncestorOrSelf(metaclass, "Relationship") && !ontology.IsAncestorOrSelf(metaclass, "Namespace")
}

// condition emits the three forms a condition member is written in: an inline
// expression, a reference to the constraint it states (`require R { … }`), or a
// nested constraint stating its conditions in a body.
func (e *encoder) condition(subject rdf.Term, fqn, owner string, expr ast.Node, ref *ast.QualifiedName, hasBody bool, body []ast.Node) error {
	// A bare name or feature chain (`require c;`, `assume q.k;`) is the
	// reference form: the constraint usage owns a ReferenceSubsetting to the
	// feature it names (RequirementConstraintUsage, AssertConstraintUsage).
	if target := conditionReference(expr); target != nil {
		e.relationships(subject, owner, []*ast.Relationship{{Kind: ast.RelReferences, Target: target}})
		expr = nil
	}
	if expr != nil {
		return e.expression(subject, e.sysx(xCondition), xCondition, owner, expr)
	}
	if ref != nil {
		e.graph.Add(subject, e.sysml(relationshipProperty[ast.RelReferences]), e.reference(ref))
	}
	e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(hasBody))
	return e.encode(body, fqn, subject)
}

// conditionReference is the feature a bare condition names, as a relationship
// target: a qualified name or a chain of them; nil for any other expression.
func conditionReference(expr ast.Node) ast.Node {
	switch x := expr.(type) {
	case *ast.QualifiedName:
		return x
	case *ast.FeatureReference:
		return conditionReference(x.Name)
	case *ast.FeatureChainExpr:
		if x.Member != nil && conditionReference(x.Operand) != nil {
			return x
		}
	}
	return nil
}

// requirementConditionDecl is the head an `assume`/`require` member declares
// for the constraint usage it owns, besides the condition itself.
type requirementConditionDecl struct {
	prefixes      []*ast.PrefixMetadata
	ident         ast.Identification
	relationships []*ast.Relationship
	multiplicity  *ast.Multiplicity
	value         ast.Node
	isDefault     bool
	isInitial     bool
	expression    ast.Node
	reference     *ast.QualifiedName
	hasBody       bool
	body          []ast.Node
}

// requirementCondition emits an `assume`/`require` member together with its
// constraint usage's declaration (`require #goal constraint c : C [1] = true`).
func (e *encoder) requirementCondition(subject rdf.Term, fqn, owner string, n requirementConditionDecl) error {
	e.ident(subject, n.ident)
	// The declaration form is keyed by its keyword: its `references C` is a
	// specialization, where the reference form's `require C` is the head.
	if n.expression == nil && n.reference == nil {
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("constraint"))
	}
	if err := e.prefixes(subject, fqn, n.prefixes, len(e.names.Kept(n.body))); err != nil {
		return err
	}
	e.relationships(subject, owner, n.relationships)
	if err := e.multiplicity(subject, owner, n.multiplicity); err != nil {
		return err
	}
	if err := e.featureValue(subject, owner, n.value, n.isDefault, n.isInitial); err != nil {
		return err
	}
	return e.condition(subject, fqn, owner, n.expression, n.reference, n.hasBody, n.body)
}

// verbatimUsage reports whether a usage's declaration head has to be carried as
// source text rather than rebuilt from properties.
//
// An accept parameter is not verbatim: it is a synthetic member of the accept
// shorthand, fully described by its direction, type and isAccept flag, and the
// printer rebuilds the shorthand from those.
func verbatimUsage(n *ast.Usage) bool {
	if n.IsAccept {
		return false
	}
	if len(n.ConnectorEnds) > 0 || n.FlowEnds != nil {
		return true
	}
	switch n.Kind {
	case ast.UsageConnector, ast.UsageSuccession, ast.UsageBinding, ast.UsageFlow,
		ast.UsageTransition, ast.UsageSatisfy:
		return true
	}
	return false
}

// bindingEnds states the features a binding head relates as structure beside the
// text it is kept as, so a consumer reads the ends without reading notation.
func (e *encoder) bindingEnds(subject rdf.Term, owner string, n *ast.Usage) error {
	var references []rdf.Term
	for i, end := range n.ConnectorEnds {
		if end == nil {
			references = append(references, rdf.Term{})
			continue
		}
		slot := rdf.ConnectorEndPosition(i)
		name := ""
		keyword := ""
		declared, named := end.DeclaredName()
		if named {
			name = declared.Name
			keyword = e.referencesKeyword(end)
		}
		memberName, memberNamed := e.endMemberName(e.ids.declSym[n], i)
		reference, err := e.connectorEnd(subject, connectorEndSpec{owner: owner, ownerSym: e.ids.declSym[n], slot: slot, index: i, decl: end, memberName: memberName, memberNamed: memberNamed, named: named, target: end.AttachedTarget(), element: end.AttachedIndex(), mult: end.Multiplicity, name: name, keyword: keyword, port: n.Kind == ast.UsageInterface})
		if err != nil {
			return err
		}
		references = append(references, reference)
	}
	if n.FlowEnds == nil {
		e.connectorRelated(subject, references)
		return nil
	}
	// A `message` is a FlowUsage whose ends are the events it relates
	// (SysML.xtext MessageDeclaration): an EventOccurrenceUsage held through a
	// ParameterMembership, not the connector-end features a `flow` owns.
	message := n.DeclaredMessage()
	for i, target := range []ast.Node{n.FlowEnds.From, n.FlowEnds.To} {
		if target == nil {
			continue
		}
		if message {
			reference, err := e.messageEnd(subject, i, target)
			if err != nil {
				return err
			}
			references = append(references, reference)
			continue
		}
		feature, element := ast.EndSelection(target)
		memberName, memberNamed := e.endMemberName(e.ids.declSym[n], i)
		reference, err := e.connectorEnd(subject, connectorEndSpec{owner: owner, ownerSym: e.ids.declSym[n], slot: rdf.ConnectorEndPosition(i), index: i, memberName: memberName, memberNamed: memberNamed, target: feature, element: element, flow: true})
		if err != nil {
			return err
		}
		references = append(references, reference)
	}
	e.connectorRelated(subject, references)
	return nil
}

// messageEnd emits one end of a `message` (SysML.xtext MessageEventMember) and answers the feature a
// plain-named end relates the message to; a chain relates none, as no end owns it.
func (e *encoder) messageEnd(subject rdf.Term, index int, target ast.Node) (rdf.Term, error) {
	slot := rdf.ConnectorEndPosition(index)
	feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	e.typed(feature, mEventOccurrenceUsage)
	e.graph.Add(feature, e.sysml(pElementID), rdf.String(rdf.LocalName(feature.Value)))
	// An event is a parameter of the message, so its direction is in (KerML 8.3.4.6.4 parameterDirection).
	e.graph.Add(feature, e.sysml(pDirection), rdf.String(directionKeyword(ast.DirIn)))
	// Held by reference in the message, an occurrence, it varies in time (SysML v2 §8.3.6.4 deriveUsageMayTimeVary).
	varies := e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageFlow)
	e.flags(feature, []boolProperty{{"isVariable", varies}, {"mayTimeVary", varies}})
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeature), feature)
	e.graph.Add(subject, e.sysml(pParameter), feature)
	e.emitMembershipCore(membership, feature, subject, mParameterMembership, true)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), feature)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), feature)
	e.graph.Add(feature, e.sysx(xSourceText), rdf.String(e.text(target)))
	reference, err := e.endReferences(feature, target)
	if err != nil {
		return rdf.Term{}, err
	}
	if name, ok := target.(*ast.QualifiedName); ok && !qualifiedNameHasChain(name) {
		return reference, nil
	}
	return rdf.Term{}, nil
}

// associationRelatedTypes states an Association's Relationship::relatedElement, source and target as the
// relatedType, sourceType and targetType that redefine them (KerML 8.3.4.4.2), as the semantic model derives them.
func (e *encoder) associationRelatedTypes(subject rdf.Term, n *ast.Definition) {
	sym := e.ids.declSym[n]
	if sym == nil {
		return
	}
	for _, property := range []string{pRelatedElement, pSource, pTarget} {
		for _, typ := range e.ids.model.AssociationRelatedTypes(sym, property) {
			if term := e.typeTerm(typ); term.Value != "" {
				e.graph.Add(subject, e.sysml(property), term)
			}
		}
	}
}

// typeTerm is the term of a type a feature is typed by: the ConjugatedPortDefinition minted beside
// P for a `~P` typing (SysML v2 8.3.12.3), which declares nothing of its own, else the element's.
func (e *encoder) typeTerm(typ *symbols.Symbol) rdf.Term {
	if typ != nil && typ.IsConjugatedPortDefinition() {
		original := e.symbolTerm(semantics.OriginalPortDefinitionOf(typ))
		if !original.IsIRI() || original.Value == "" {
			return rdf.Term{}
		}
		return e.conjugateReference(original)
	}
	term := e.symbolTerm(typ)
	if !term.IsIRI() {
		return rdf.Term{}
	}
	return term
}

// connectorRelated states the features the ends reference as relatedFeature, the first end's as the sourceFeature and a later end's
// as the targetFeature (KerML 8.3.4.5.3), with what they redefine; an end naming nothing leaves the others at their position.
func (e *encoder) connectorRelated(subject rdf.Term, references []rdf.Term) {
	for i, reference := range references {
		if reference.Value == "" || !reference.IsIRI() {
			continue
		}
		// A connector of more than two ends states no sourceFeature or targetFeature, as its n-ary form reads back.
		e.connectorRelatedAt(subject, reference, i, len(references) <= 2)
	}
}

// connectorRelatedAt states reference as the related feature at position of a connector: its source at the
// first and its target after it, with the sourceFeature or targetFeature when binary.
func (e *encoder) connectorRelatedAt(subject, reference rdf.Term, position int, binary bool) {
	properties := []string{pRelatedFeature, pRelatedElement}
	switch {
	case !binary && position == 0:
		properties = append(properties, pSource)
	case !binary:
		properties = append(properties, pTarget)
	case position == 0:
		properties = append(properties, pSourceFeature, pSource)
	default:
		properties = append(properties, pTargetFeature, pTarget)
	}
	for _, property := range properties {
		e.graph.Add(subject, e.sysml(property), reference)
	}
}

// connectorEndSpec is one connector end to emit: which end it is, its target,
// its multiplicity and the name and `references` keyword it was written with.
type connectorEndSpec struct {
	owner, slot string
	// ownerSym is the connector usage the end is owned by, when declared: its
	// owning type for Usage::mayTimeVary. A minted succession's ends have none.
	ownerSym *symbols.Symbol
	index    int
	target   ast.Node
	// targetTerm is a resolved member IRI the end references, for an end
	// whose target the notation reaches by position rather than by name.
	targetTerm rdf.Term
	// element is the expression an indexed end selects one element of target with.
	element ast.Node
	mult    *ast.Multiplicity
	// decl is the end's own node when the notation declares it (ast.ConnectorEnd): the
	// symbol it keys states the end's default multiplicity.
	decl          ast.Node
	name, keyword string
	// port types the end a PortUsage rather than a ReferenceUsage: an
	// interface usage's ends are ports (SysML.xtext InterfaceEnd).
	port bool
	// empty mints the end even when it names nothing: a `then` succession's
	// implied source end is an end feature that refers to nothing.
	empty bool
	// flow makes a flow's end a FlowEnd when its target is a name or a chain
	// (SysML.xtext FlowEnd), rather than a ReferenceUsage.
	flow bool
	// memberName is the end's effective name, which its EndFeatureMembership states.
	memberName string
	// named and memberNamed tell the empty unrestricted name from no name.
	named, memberNamed bool
}

func (end connectorEndSpec) hasName() bool       { return end.name != "" || end.named }
func (end connectorEndSpec) hasMemberName() bool { return end.memberName != "" || end.memberNamed }

// endMemberName is the effective name of the end at position i of a connector object usage
// (ConnectorEndAttachment.Name): declared, redefined, or the binary library's source/target.
func (e *encoder) endMemberName(sym *symbols.Symbol, i int) (string, bool) {
	if sym == nil {
		return "", false
	}
	ends := e.ids.model.ConnectorObjectEnds(sym)
	if i < len(ends) && ends[i].Named {
		return ends[i].Name, true
	}
	// A declared succession is no connector object: its ends are named by its type's or its kind's base's.
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageSuccession {
		name := e.ids.model.DeclaredSuccessionEndName(sym, i)
		return name, name != ""
	}
	return "", false
}

// connectorEnd emits a standard ConnectorEnd feature and its EndFeatureMembership, and answers the
// feature the end references (a chained end's chain Feature); the zero term for an end referencing none.
func (e *encoder) connectorEnd(subject rdf.Term, end connectorEndSpec) (rdf.Term, error) {
	var reference rdf.Term
	if end.target == nil && end.targetTerm.Value == "" && !end.empty {
		return reference, nil
	}
	feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, end.slot), subject, end.slot)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	metaclass := crossFeatureMetaclass(false)
	if end.port {
		metaclass = mPortUsage
	}
	flowSegments := e.flowEndSegments(end)
	if len(flowSegments) > 0 {
		metaclass = mFlowEnd
	}
	e.typed(feature, metaclass)
	e.graph.Add(feature, e.sysml(pElementID), rdf.String(rdf.LocalName(feature.Value)))
	e.graph.Add(feature, e.sysml(pIsEnd), rdf.Bool(true))
	// A declared connector's end is a referential usage owned by it (a FlowEnd is a KerML Feature);
	// it varies in time when the connector is an Occurrence, and is then constant (SysML v2.1 §8.2.2.6.1).
	if ontology.IsAncestorOrSelf(metaclass, "Usage") && e.ids.model.UsageMayTimeVaryUnder(end.ownerSym) {
		e.flags(feature, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}, {"isConstant", true}})
	}
	e.graph.Add(subject, e.sysml(pConnectorEnd), feature)
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedMember), feature)
	e.graph.Add(subject, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeature), feature)
	e.graph.Add(subject, e.sysml(pOwnedEndFeature), feature)
	e.emitMembershipCore(membership, feature, subject, mEndFeatureMembership, true)
	if end.hasMemberName() {
		e.graph.Add(membership, e.sysml(pMemberName), rdf.String(end.memberName))
	}
	if end.target != nil {
		written := e.text(end.target)
		if end.element != nil {
			written += "#(" + e.text(end.element) + ")"
			if err := e.expressionAs(feature, e.sysx(xEndElement), "element", end.owner, end.element, mOwningMembership); err != nil {
				return reference, err
			}
		}
		e.graph.Add(feature, e.sysx(xSourceText), rdf.String(written))
	}
	// An end is named as its EndFeatureMembership names it: the name it declares, else the one of
	// the end it implicitly redefines (KerML 1.1 §8.3.3.3) — derived, so stated by sysml:name alone.
	if end.hasName() {
		e.graph.Add(feature, e.sysml(pDeclaredName), rdf.String(end.name))
		if end.keyword != "" && end.keyword != referencesSymbol {
			e.graph.Add(feature, e.sysx(xEndReferencesKeyword), rdf.String(end.keyword))
		}
		e.graph.Add(feature, e.sysml(pName), rdf.String(end.name))
	} else if end.hasMemberName() {
		// Its name alone: an end is positional in this mapping, the name no address of its own.
		e.graph.Add(feature, e.sysml(pName), rdf.String(end.memberName))
	}
	if end.target != nil || end.targetTerm.Value != "" {
		switch {
		case len(flowSegments) > 0:
			reference = e.flowEndReferences(
				feature, flowSegments, e.flowEndFeatureName(end), e.flowFeatureDirection(end))
		case end.targetTerm.Value != "":
			e.referenceSubsetting(feature, end.targetTerm)
			reference = end.targetTerm
		default:
			var err error
			if reference, err = e.endReferences(feature, end.target); err != nil {
				return reference, err
			}
		}
	}
	if err := e.multiplicity(feature, end.owner, end.mult); err != nil {
		return reference, err
	}
	e.defaultMultiplicity(feature, end.decl, end.mult)
	return reference, nil
}

// flowEndSegments is the name or chain a flow end names, one term per segment,
// or nil when the end is no flow end or names something else.
func (e *encoder) flowEndSegments(end connectorEndSpec) []rdf.Term {
	if !end.flow {
		return nil
	}
	switch target := end.target.(type) {
	case *ast.QualifiedName:
		if qualifiedNameHasChain(target) {
			return e.qualifiedChainReferences(target)
		}
		return []rdf.Term{e.reference(target)}
	case *ast.FeatureChainExpr:
		var segments []rdf.Term
		for _, segment := range featureChainSegments(target) {
			segments = append(segments, e.reference(segment))
		}
		return segments
	}
	return nil
}

// flowEndReferences states a FlowEnd's target as the grammar does
// (SysML.xtext FlowEnd): a ReferenceSubsetting of all but the last segment —
// the feature itself for one, a FeatureChainPrefix for more — and a
// FlowFeature, a ReferenceUsage the end owns, redefining the last segment.
// `a.p.fuel` subsets the chain a.p and redefines fuel; a lone `a` only redefines a.
// It returns the feature the end's ReferenceSubsetting references, none for a lone name.
func (e *encoder) flowEndReferences(
	feature rdf.Term,
	segments []rdf.Term,
	name string,
	direction ast.FeatureDirection,
) rdf.Term {
	prefix, last := segments[:len(segments)-1], segments[len(segments)-1]
	var reference rdf.Term
	switch len(prefix) {
	case 0:
	case 1:
		reference = prefix[0]
		e.referenceSubsetting(feature, reference)
	default:
		reference = e.chainFeature(feature, prefix)
	}
	flowFeature := e.ids.mintedNode(rdf.ExpressionIRI(feature, "ff"), feature, "ff")
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(flowFeature), flowFeature, rdf.OwningMembershipSuffix)
	e.typed(flowFeature, mReferenceUsage)
	e.graph.Add(flowFeature, e.sysml(pElementID), rdf.String(rdf.LocalName(flowFeature.Value)))
	e.graph.Add(feature, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(feature, e.sysml(pOwnedMembership), membership)
	e.graph.Add(feature, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(feature, e.sysml(pOwnedFeature), flowFeature)
	e.emitMembershipCore(membership, flowFeature, feature, mFeatureMembership, true)
	// The nameless usage is named by the feature it redefines (KerML 1.1 §8.3.3.3.4
	// Feature::namingFeature): derived, so stated by sysml:name alone.
	if name != "" {
		e.graph.Add(flowFeature, e.sysml(pName), rdf.String(name))
		e.graph.Add(membership, e.sysml(pMemberName), rdf.String(name))
	}
	// Its owning type is the FlowEnd, which redefines Flows::Flow::source or
	// target, an Occurrence-typed feature (SysML v2.1 §8.3.16.6).
	if e.file.Kind() != source.KindKerML && e.ids.model.UsageMayTimeVaryUnderLibraryFeature("Flows::Flow::source") {
		e.flags(flowFeature, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}})
	}
	e.graph.Add(flowFeature, e.sysml(relationshipProperty[ast.RelRedefines]), last)
	if keyword := directionKeyword(direction); keyword != "" {
		e.graph.Add(flowFeature, e.sysml(pDirection), rdf.String(keyword))
	}
	return reference
}

// flowFeatureDirection is the direction of a flow end's FlowFeature: that of the feature it redefines
// as the end inherits it (KerML.xtext FlowFeature, note 1: owningType.directionOf(redefinedFeature)).
func (e *encoder) flowFeatureDirection(end connectorEndSpec) ast.FeatureDirection {
	var owner, redefined *symbols.Symbol
	switch target := end.target.(type) {
	case *ast.QualifiedName:
		last := len(target.Parts) - 1
		redefined, _ = e.res.PartSymbol(target, last)
		for i := last; i > 0 && owner == nil; i-- {
			if target.Parts[i].Chained {
				owner, _ = e.res.PartSymbol(target, i-1)
			}
		}
	case *ast.FeatureChainExpr:
		segments := featureChainSegments(target)
		if len(segments) < 2 {
			return ast.DirNone
		}
		symbolOf := func(name *ast.QualifiedName) *symbols.Symbol {
			if sym, ok := e.links[name]; ok {
				return sym
			}
			sym, _ := e.res.PartSymbol(name, len(name.Parts)-1)
			return sym
		}
		owner, redefined = symbolOf(segments[len(segments)-2]), symbolOf(segments[len(segments)-1])
	}
	if owner == nil || redefined == nil {
		return ast.DirNone
	}
	return e.ids.model.EffectiveDirection(owner, redefined)
}

// flowEndFeatureName is the effective name of the ReferenceUsage the flow end at end.index owns, the
// name of the feature it redefines as the semantic model derives it; empty when it resolves to nothing.
func (e *encoder) flowEndFeatureName(end connectorEndSpec) string {
	ends := e.ids.model.FlowEndMembers(end.ownerSym)
	if end.index >= len(ends) {
		return ""
	}
	return e.ids.model.EffectiveNameOf(e.ids.model.FlowEndFeatureMember(ends[end.index]))
}

// endReferences writes a simple reference, structural chain, or expression target and
// returns the term the end's ReferenceSubsetting references (the chain Feature for a chain).
func (e *encoder) endReferences(feature rdf.Term, target ast.Node) (rdf.Term, error) {
	switch target := target.(type) {
	case *ast.QualifiedName:
		if qualifiedNameHasChain(target) {
			return e.endChainReferences(feature, target), nil
		}
		reference := e.reference(target)
		e.referenceSubsetting(feature, reference)
		return reference, nil
	case *ast.FeatureChainExpr:
		segments := make([]rdf.Term, 0, len(featureChainSegments(target)))
		for _, segment := range featureChainSegments(target) {
			segments = append(segments, e.reference(segment))
		}
		return e.chainFeature(feature, segments), nil
	default:
		literal := rdf.TypedLiteral(e.text(target), rdf.OpenSysML+dtExpression)
		e.referenceSubsetting(feature, literal)
		return literal, nil
	}
}

// referenceSubsetting writes the standard relationship that connects an end
// feature to the feature or expression it references.
func (e *encoder) referenceSubsetting(feature, target rdf.Term) rdf.Term {
	subsetting := e.ids.mintedNode(rdf.ExpressionIRI(feature, "rs"), feature, "rs")
	e.typed(subsetting, mReferenceSubsetting)
	e.graph.Add(subsetting, e.sysml(pElementID), rdf.String(rdf.LocalName(subsetting.Value)))
	for _, property := range []string{pReferencingFeature, pSubsettingFeature, pSpecific, pSource, pOwningFeature, pOwningType} {
		e.graph.Add(subsetting, e.sysml(property), feature)
	}
	for _, property := range []string{pReferencedFeature, pSubsettedFeature, pGeneral, pTarget} {
		e.graph.Add(subsetting, e.sysml(property), target)
	}
	e.graph.Add(subsetting, e.sysml(pRelatedElement), feature)
	e.graph.Add(subsetting, e.sysml(pRelatedElement), target)
	e.graph.Add(feature, e.sysml(pOwnedReferenceSubsetting), subsetting)
	e.graph.Add(feature, e.sysml(pOwnedSubsetting), subsetting)
	e.graph.Add(feature, e.sysml(pOwnedSpecialization), subsetting)
	e.relationshipOwnership(subsetting, feature, crossFeatureMetaclass(false), mReferenceSubsetting)
	return subsetting
}

// chainFeature mints the chain Feature an end's reference subsetting owns
// (OwnedReferenceSubsetting's OwnedFeatureChain): it is related to the end
// through the ReferenceSubsetting, whose ownedRelatedElement it is.
func (e *encoder) chainFeature(feature rdf.Term, segments []rdf.Term) rdf.Term {
	chain := e.ids.mintedNode(rdf.ExpressionIRI(feature, "chain"), feature, "chain")
	e.typed(chain, mFeature)
	e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
	e.featureChainings(chain, segments)
	subsetting := e.referenceSubsetting(feature, chain)
	e.graph.Add(subsetting, e.sysml(pOwnedRelatedElement), chain)
	e.graph.Add(chain, e.sysml(pOwningRelationship), subsetting)
	e.graph.Add(chain, e.sysml(pOwner), feature)
	return chain
}

func (e *encoder) endChainReferences(feature rdf.Term, target *ast.QualifiedName) rdf.Term {
	segments := append([]rdf.Term(nil), e.qualifiedChainReferences(target)...)
	return e.chainFeature(feature, segments)
}

// qualifiedNameHasChain reports whether a qualified name contains a chained segment.
func qualifiedNameHasChain(name *ast.QualifiedName) bool {
	for _, part := range name.Parts {
		if part.Chained {
			return true
		}
	}
	return false
}

// qualifiedChainReferences resolves each linked segment of a qualified chain.
func (e *encoder) qualifiedChainReferences(name *ast.QualifiedName) []rdf.Term {
	var terms []rdf.Term
	start := 0
	for i := 1; i < len(name.Parts); i++ {
		if name.Parts[i].Chained {
			terms = append(terms, e.qualifiedNamePartReference(name, start, i))
			start = i
		}
	}
	if start < len(name.Parts) {
		terms = append(terms, e.qualifiedNamePartReference(name, start, len(name.Parts)))
	}
	return terms
}

// qualifiedNamePartReference resolves one contiguous qualified-name chain segment.
func (e *encoder) qualifiedNamePartReference(name *ast.QualifiedName, start, end int) rdf.Term {
	part := &ast.QualifiedName{Parts: append([]ast.NameSegment(nil), name.Parts[start:end]...)}
	sym, ok := e.res.PartSymbol(name, end-1)
	return e.linkOrText(part, sym, ok)
}

// featureChainSegments returns the ordered qualified-name segments of a feature chain.
func featureChainSegments(node *ast.FeatureChainExpr) []*ast.QualifiedName {
	var segments []*ast.QualifiedName
	var walk func(ast.Node)
	walk = func(node ast.Node) {
		switch node := node.(type) {
		case *ast.QualifiedName:
			segments = append(segments, node)
		case *ast.FeatureReference:
			segments = append(segments, node.Name)
		case *ast.FeatureChainExpr:
			walk(node.Operand)
			segments = append(segments, node.Member)
		}
	}
	walk(node)
	return segments
}

//go:noinline
func (e *encoder) sysml(name string) rdf.Term {
	// The term of a name in the SysML vocabulary, made once per name; kept out of
	// line, as its several hundred call sites would each carry the lookup.
	term, ok := e.sysmlTerms[name]
	if !ok {
		if e.sysmlTerms == nil {
			e.sysmlTerms = map[string]rdf.Term{}
		}
		term = rdf.SysMLTerm(name)
		e.sysmlTerms[name] = term
	}
	return term
}

func (e *encoder) sysx(name string) rdf.Term { return rdf.OpenSysMLTerm(name) }

// documentation emits what a `doc` states: its identification, locale and body.
func (e *encoder) documentation(subject rdf.Term, n *ast.Documentation) {
	e.ident(subject, n.Ident)
	if n.Locale != "" {
		e.graph.Add(subject, e.sysml(pLocale), rdf.String(source.StringValue(n.Locale)))
	}
	e.graph.Add(subject, e.sysml(pBody), rdf.String(source.CommentBody(e.src.slice(n.BodySpan))))
}

// implicitMetadataBodyTarget is the term of the feature a metadata body's bare
// `name = …` member implicitly redefines (SysML.xtext MetadataBodyUsage: the
// name is no declared name but the target of an owned Redefinition), or the
// zero term when the member states a redefinition of its own or the name is no
// feature of the metadata type.
func (e *encoder) implicitMetadataBodyTarget(inBody bool, n *ast.Usage) rdf.Term {
	if !inBody {
		return rdf.Term{}
	}
	for _, rel := range n.Relationships {
		if rel != nil && rel.Kind == ast.RelRedefines {
			return rdf.Term{}
		}
	}
	sym := e.ids.declSym[n]
	if sym == nil {
		return rdf.Term{}
	}
	owner := e.res.MetadataBodyOwner(sym.OwnerScope)
	target := symbols.MetadataBodyTarget(e.ids.model, owner, n.Ident)
	if target == nil || target == sym {
		return rdf.Term{}
	}
	return e.symbolTerm(target)
}

// variantReferenceTarget is the term of the feature a bare `variant x;` names:
// the like-named feature visible outside the variation, else the name x in
// the segment form an unresolved reference is kept in (`'a::b'` stays one name); the zero term when n is no
// such reference or states its reference itself (`variant P::x;`, `variant a.b;`).
func (e *encoder) variantReferenceTarget(n *ast.Usage) rdf.Term {
	if !n.IsVariantReference() || referencesFeature(n) {
		return rdf.Term{}
	}
	if sym := e.ids.declSym[n]; sym != nil {
		if target := e.ids.model.ReferencedFeature(sym); target != nil && target != sym {
			if term := e.symbolTerm(target); term.Value != "" {
				return term
			}
		}
	}
	return rdf.String(naming.Segment(n.Ident.Name))
}

// symbolTerm is the term of the element a resolved symbol declares, or the zero
// term when it has none the graph can name.
func (e *encoder) symbolTerm(target *symbols.Symbol) rdf.Term {
	if decl, fqn, ok := e.linked(target, true); ok {
		return e.ids.subjectForNode(decl, fqn)
	}
	// The member's own identity already claims a library target's qualified
	// name, which linked refuses to repeat; name its IRI as a reference does.
	return e.fixedTerm(target)
}

// fixedTerm is the subject of an element whose id its library's scheme fixes, or the zero term.
func (e *encoder) fixedTerm(target *symbols.Symbol) rdf.Term {
	info, ok := identity.OfOver(e.ids.catalog, e.ids.model, e.res, target)
	if !ok || !info.Fixed() {
		return rdf.Term{}
	}
	el := elementIdentity{id: info.EffectiveID, source: info.Source, membership: info.OwningMembershipID()}
	return e.ids.subjectOf(el, info.FQN)
}

// normativeFQN is the qualified name a symbol carries in its library's fixed
// scheme, or "" for any other element: linked hides a library element whose
// qualified name the element stating it already claimed, which this answers anyway.
func (e *encoder) normativeFQN(sym *symbols.Symbol) string {
	info, ok := identity.OfOver(e.ids.catalog, e.ids.model, e.res, sym)
	if !ok || !info.Fixed() {
		return ""
	}
	return info.FQN
}

func (e *encoder) ident(subject rdf.Term, ident ast.Identification) {
	if ident.HasName() {
		e.graph.Add(subject, e.sysml(pDeclaredName), rdf.String(ident.Name))
	}
	if ident.HasShortName() {
		e.graph.Add(subject, e.sysml(pDeclaredShortName), rdf.String(ident.ShortName))
	}
}

// featureValue emits a feature's value with the `default` and `:=` of its
// operator (FeatureValue::isDefault, isInitial), so the operator converts back.
func (e *encoder) featureValue(subject rdf.Term, owner string, value ast.Node, isDefault, isInitial bool) error {
	if value == nil {
		return nil
	}
	e.flags(subject, []boolProperty{
		{pIsDefault, isDefault},
		{pIsInitial, isInitial},
	})
	if err := e.expression(subject, e.sysml(pValue), pValue, owner, value); err != nil {
		return err
	}
	return nil
}

func (e *encoder) flags(subject rdf.Term, flags []boolProperty) {
	for _, flag := range flags {
		if !flag.value {
			continue
		}
		e.graph.Add(subject, e.sysml(flag.name), rdf.Bool(true))
	}
}

// nonunique states `nonunique` as Feature::isUnique false, the metamodel's one
// uniqueness property.
func (e *encoder) nonunique(subject rdf.Term, nonunique bool) {
	if nonunique {
		e.graph.Add(subject, e.sysml(pIsUnique), rdf.Bool(false))
	}
}

// prefixes maps the `#M` annotations ahead of a declaration as metadata usages
// it owns after its body members (PrefixMetadataMember), keyed `#` for the writer.
func (e *encoder) prefixes(subject rdf.Term, fqn string, prefixes []*ast.PrefixMetadata, index int) error {
	for _, prefix := range prefixes {
		if prefix == nil || e.names.Skip(prefix) {
			continue
		}
		prefixFQN := e.names.FQN[prefix]
		prefixSubject, err := e.mint(prefix, prefixFQN)
		if err != nil {
			return err
		}
		// A prefix is written in its owner's head, so its text is the owner's.
		e.head(prefixSubject, memberHead{node: prefix, visibility: ast.VisibilityDefault, fqn: prefixFQN,
			owner: subject, index: index, metaclass: rdf.SysMLTerm(usageMetaclass[ast.UsageMetadata]), inline: true})
		if err := e.metadataUsage(prefixSubject, prefixFQN, fqn, prefix, "#"); err != nil {
			return err
		}
		index++
	}
	return nil
}

// crossFeature maps the cross feature an end declares ahead of itself as a feature
// it owns through an OwningMembership (KerML.xtext OwnedCrossingFeature).
func (e *encoder) crossFeature(subject rdf.Term, fqn string, n *ast.Usage) error {
	cross := n.CrossFeature
	if cross == nil {
		return nil
	}
	crossFQN := e.names.FQN[cross]
	crossSubject, err := e.mint(cross, crossFQN)
	if err != nil {
		return err
	}
	metaclass := crossFeatureMetaclass(e.file.Kind() == source.KindKerML)
	// The cross feature is written in the end's head, so its text is the end's.
	e.head(crossSubject, memberHead{node: cross, visibility: ast.VisibilityDefault, fqn: crossFQN,
		owner: subject, index: e.names.CrossFeatureIndex(n), metaclass: rdf.SysMLTerm(metaclass), inline: true})
	e.ident(crossSubject, cross.Ident)
	// The prefix between `end` and the cross feature is the cross feature's own,
	// stated as an end's would be (KerML.xtext OwnedCrossingFeature BasicFeaturePrefix).
	if cross.IsVariable {
		e.graph.Add(crossSubject, e.sysx(xDeclaredPrefix), rdf.String("var"))
	}
	e.flags(crossSubject, []boolProperty{
		{"isAbstract", cross.IsAbstract},
		{"isVariation", cross.IsVariation},
		{"isReference", cross.IsReference},
		{"isConstant", cross.IsConstant},
		{"isPortion", cross.IsPortion},
		{"isDerived", cross.IsDerived},
		{"isOrdered", cross.IsOrdered},
	})
	// An authored flag, stated whether true or false (the OMG API JSON shape).
	e.graph.Add(crossSubject, e.sysml("isComposite"), rdf.Bool(cross.IsComposite))
	e.nonunique(crossSubject, cross.IsNonunique)
	if keyword := directionKeyword(cross.Direction); keyword != "" {
		e.graph.Add(crossSubject, e.sysml(pDirection), rdf.String(keyword))
	}
	e.relationships(crossSubject, fqn, cross.Relationships)
	return e.multiplicity(crossSubject, crossFQN, cross.Multiplicity)
}

// metadataUsage states an annotation's definition, the elements it is about and
// its body; the sigil it was written with is its declared keyword.
func (e *encoder) metadataUsage(subject rdf.Term, fqn, owner string, n *ast.PrefixMetadata, sigil string) error {
	if n.Type == nil {
		return &UnsupportedError{
			What: fmt.Sprintf("the metadata annotation at %s", e.where(n)),
			Note: "it names no metadata definition, and an annotation of nothing would be a different model",
		}
	}
	e.ident(subject, n.Ident)
	e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(sigil))
	// The typing and the `about` annotations are the head, owned ahead of the body.
	e.headRelationship(subject, ast.RelTyping, e.reference(n.Type), n.Type)
	for _, about := range n.About {
		e.headRelationship(subject, ast.RelAnnotates, e.reference(about), about)
	}
	e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
	e.metadataBodies[fqn] = true
	return e.encode(n.Body, fqn, subject)
}

// wroteKindKeyword reports whether the declaration spells its kind keyword out.
// A directed usage (`in attribute speed`) does not record the keyword it wrote,
// so the words ahead of the name are read from the source.
func (e *encoder) wroteKindKeyword(n *ast.Usage) bool {
	keyword := usageKeyword(n.Kind)
	if keyword == "" {
		return false
	}
	start, head := n.Span().Offset, n.Span().End()
	if name := n.Ident.NameSpan; name.Len > 0 && name.Offset < head {
		head = name.Offset
	}
	if short := n.Ident.ShortNameSpan; short.Len > 0 && short.Offset < head {
		head = short.Offset
	}
	if head <= start {
		return false
	}
	// A keyword inside a comment is trivia the declaration does not state, so the
	// comments are dropped before the words are read.
	text := naming.WithoutComments(e.file.Text(source.Span{Offset: start, Len: head - start}))
	// An unnamed declaration's keyword, if it wrote one, is ahead of everything
	// its head can state.
	if cut := strings.IndexAny(text, ":=;[{"); cut >= 0 {
		text = text[:cut]
	}
	written := strings.Fields(text)
	for _, word := range strings.Fields(keyword) {
		if !slices.Contains(written, word) {
			return false
		}
	}
	return true
}

// relationships writes a head's clauses in relationshipOrder, not the order the
// notation spelled them in, so the collapsed Turtle is the same for every
// spelling; the order spelled is kept for the relationship elements
// materializeRelationships emits, as ownedRelationship is ordered.
func (e *encoder) relationships(subject rdf.Term, owner string, rels []*ast.Relationship) {
	chains := chainTargets(rels)
	var declared []rdf.Term
	var clauses []int
	for _, kind := range relationshipOrder {
		for _, rel := range rels {
			if rel == nil || rel.Target == nil || rel.Kind != kind {
				continue
			}
			if kind == ast.RelChains {
				declared = append(declared, e.chainLinks(rel.Target)...)
				clauses = append(clauses, len(declared))
			}
			// A name is a reference; a feature chain is the chain Feature the
			// materialized relationship owns, other expressions written text.
			if k, chained := chains[rel]; chained {
				e.headRelationship(subject, kind, e.headChain(subject, rel.Target, k), rel)
				continue
			}
			if name, ok := rel.Target.(*ast.QualifiedName); ok {
				object := e.reference(name)
				if kind == ast.RelTyping && rel.Conjugated {
					object = e.conjugateReference(object)
				}
				e.headRelationship(subject, kind, object, rel)
				continue
			}
			e.headRelationship(subject, kind, rdf.TypedLiteral(e.text(rel.Target), rdf.OpenSysML+dtExpression), rel)
		}
		if kind == ast.RelChains {
			// A `chains a.b` clause makes the feature itself the chain (KerML 8.3.3.3.6), so
			// it owns the FeatureChainings the element form states the clause by.
			chainings := e.declaredChainings(subject, declared)
			for i, end := range clauses {
				start := 0
				if i > 0 {
					start = clauses[i-1]
				}
				e.headOf(subject).chainings = append(e.headOf(subject).chainings, chainings[start:end])
			}
		}
	}
}

// linkStatedMessageEvents links a redefinition n writes of a general message's event to the event that
// message states, which bears no declared name for the written name to bind to.
func (e *encoder) linkStatedMessageEvents(n *ast.Usage) {
	sym := e.ids.declSym[n]
	if sym == nil {
		return
	}
	for _, rel := range n.Relationships {
		if rel == nil || rel.Kind != ast.RelRedefines {
			continue
		}
		name, ok := rel.Target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		event := e.ids.model.RelationshipTarget(sym, rel)
		index, ok := semantics.MessageEventIndex(event)
		if !ok {
			continue
		}
		if message := e.symbolTerm(event.OwnerScope.Owner()); message.IsIRI() {
			slot := rdf.ConnectorEndPosition(index)
			e.statedEvents[name] = e.ids.mintedNode(rdf.ExpressionIRI(message, slot), message, slot)
		}
	}
}

// conjugateReference is the type a `: ~P` typing names: the ConjugatedPortDefinition minted
// beside an element P here (SysML v2 8.3.12.3), that conjugate itself unchanged, else P as written.
func (e *encoder) conjugateReference(target rdf.Term) rdf.Term {
	if !target.IsIRI() {
		return target
	}
	if _, isConjugate := e.conjugateOriginals[target.Value]; isConjugate {
		return target
	}
	conjugate := e.ids.minted(rdf.RelationshipIRI(target, "_conjugated"), target, "_conjugated")
	e.conjugateOriginals[conjugate.Value] = target
	return conjugate
}

// headRelationship states one clause of subject's declaration head as the
// collapsed property of its kind and records where the notation spelled it;
// a clause no notation spelled (an implicit redefinition) passes a nil node.
func (e *encoder) headRelationship(subject rdf.Term, kind ast.RelationshipKind, object rdf.Term, clause ast.Node) {
	e.graph.Add(subject, e.sysml(relationshipProperty[kind]), object)
	e.headOf(subject).items = append(e.headOf(subject).items, headItem{kind: kind, element: object, offset: clauseOffset(clause)})
}

// headOf is the record of subject's declaration head, opened where its
// ownedRelationship stands when the head's first clause is stated: what is
// owned ahead of that (prefix metadata) stays ahead of the head.
func (e *encoder) headOf(subject rdf.Term) *declarationHead {
	head := e.heads[subject]
	if head == nil {
		head = &declarationHead{anchor: len(e.graph.Objects(subject, rdf.SysML+pOwnedRelationship))}
		e.heads[subject] = head
	}
	return head
}

// clauseOffset is where the notation spelled a head clause, read from the
// clause's span or, for a relationship parsed without one, its target's; -1
// for a clause nothing spelled.
func clauseOffset(clause ast.Node) int {
	if clause == nil {
		return -1
	}
	if span := clause.Span(); span.Len > 0 {
		return span.Offset
	}
	if rel, ok := clause.(*ast.Relationship); ok && rel.Target != nil {
		if span := rel.Target.Span(); span.Len > 0 {
			return span.Offset
		}
	}
	return -1
}

// chainTargets indexes the qualified-name relationship targets written as a
// feature chain (`:>> a.b`), for the kinds a relationship element owns it for.
func chainTargets(rels []*ast.Relationship) map[*ast.Relationship]int {
	chained := map[ast.RelationshipKind]bool{
		ast.RelSpecializes: true, ast.RelSubsets: true,
		ast.RelRedefines: true, ast.RelReferences: true,
		ast.RelCrosses: true, ast.RelUnions: true, ast.RelIntersects: true, ast.RelDifferences: true,
		ast.RelDisjoint: true, ast.RelInverseOf: true, ast.RelFeaturedBy: true,
	}
	chains := map[*ast.Relationship]int{}
	for _, rel := range rels {
		if rel == nil || rel.Target == nil || !chained[rel.Kind] {
			continue
		}
		switch target := rel.Target.(type) {
		case *ast.QualifiedName:
			if qualifiedNameHasChain(target) {
				chains[rel] = len(chains)
			}
		case *ast.FeatureChainExpr:
			chains[rel] = len(chains)
		}
	}
	return chains
}

// headChain mints the chain Feature a head relationship's chain target stands
// for (`:>> a.b`), which the materialized relationship owns.
func (e *encoder) headChain(subject rdf.Term, target ast.Node, k int) rdf.Term {
	slot := fmt.Sprintf("chain%d", k)
	chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	e.typed(chain, mFeature)
	e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
	e.featureChainings(chain, e.chainLinks(target))
	return chain
}

// chainLinks are the features a chain target (`a.b`) names, in order.
func (e *encoder) chainLinks(target ast.Node) []rdf.Term {
	var links []rdf.Term
	switch target := target.(type) {
	case *ast.QualifiedName:
		links = e.qualifiedChainReferences(target)
	case *ast.FeatureChainExpr:
		for _, segment := range featureChainSegments(target) {
			links = append(links, e.reference(segment))
		}
	}
	return links
}

// relationshipEnd writes one end of a keyword-first relationship, as a link
// when it names an element of this graph and as its written text otherwise.
func (e *encoder) relationshipEnd(subject rdf.Term, owner, property string, end ast.Node) {
	if end == nil {
		return
	}
	if name, ok := end.(*ast.QualifiedName); ok {
		e.graph.Add(subject, e.sysml(property), e.reference(name))
		return
	}
	e.graph.Add(subject, e.sysml(property), rdf.TypedLiteral(e.text(end), rdf.OpenSysML+dtExpression))
}

// multiplicity emits the MultiplicityRange a declared multiplicity is
// (SysML.xtext OwnedMultiplicityRangeMember): the bounds are owned by the
// range, which the head's collapsed bounds still state beside it.
func (e *encoder) multiplicity(subject rdf.Term, owner string, mult *ast.Multiplicity) error {
	if mult == nil {
		return nil
	}
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	rangeNode, membership := e.ids.multiplicityRange(subject)
	for _, c := range []struct{ iri, standsFor string }{
		{rangeNode.Value, "the multiplicity range of " + rdf.LocalName(subject.Value)},
		{membership.Value, "the owning membership of the multiplicity range"},
	} {
		if prior, taken := e.claim(c.iri, c.standsFor); taken && e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: c.standsFor,
				Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
	e.typed(rangeNode, mMultiplicityRange)
	e.graph.Add(rangeNode, e.sysml(pElementID), rdf.String(rdf.LocalName(rangeNode.Value)))
	e.graph.Add(subject, e.sysml(pMultiplicity), rangeNode)
	e.emitMembershipCore(membership, rangeNode, subject, mOwningMembership, true)
	head := e.headOf(subject)
	head.items = append(head.items, headItem{element: membership, offset: clauseOffset(mult), multiplicity: true})
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedMember), rangeNode)
	return e.multiplicityBounds(subject, rangeNode, owner, mult)
}

// defaultMultiplicity emits the Multiplicity a usage's implicit [1..1] (SysML v2 §7.6.3) or an
// individual definition (§8.3.9.3; semantics.ImpliesDefaultMultiplicity) is parsed with: one with
// no bounds, owned last among a usage's memberships and first among a definition's, as the pilot states it.
func (e *encoder) defaultMultiplicity(subject rdf.Term, node ast.Node, mult *ast.Multiplicity) {
	sym := e.ids.declSym[node]
	if mult != nil || sym == nil || !e.ids.model.ImpliesDefaultMultiplicity(sym) {
		return
	}
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	multiplicity := e.ids.mintedNode(rdf.ExpressionIRI(subject, pMultiplicity), subject, pMultiplicity)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(multiplicity), multiplicity, rdf.OwningMembershipSuffix)
	for _, c := range []struct{ iri, standsFor string }{
		{multiplicity.Value, "the implied multiplicity of " + rdf.LocalName(subject.Value)},
		{membership.Value, "the owning membership of the implied multiplicity"},
	} {
		if prior, taken := e.claim(c.iri, c.standsFor); taken && e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: c.standsFor,
				Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
	e.typed(multiplicity, mMultiplicityClass)
	e.graph.Add(multiplicity, e.sysml(pElementID), rdf.String(rdf.LocalName(multiplicity.Value)))
	e.graph.Add(subject, e.sysml(pMultiplicity), multiplicity)
	e.emitMembershipCore(membership, multiplicity, subject, mOwningMembership, true)
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedMember), multiplicity)
}

// multiplicityBounds emits the bounds of mult, owned by rangeNode and
// collapsed on subject.
func (e *encoder) multiplicityBounds(subject, rangeNode rdf.Term, owner string, mult *ast.Multiplicity) error {
	if mult == nil {
		return nil
	}
	// The parser puts the single bound of `[n]` in Lower; the language reads
	// that as lower and upper both being n, so it is written as the upper bound
	// alone and the printer renders it back as `[n]`.
	lower, upper := mult.Lower, mult.Upper
	if !mult.IsRange {
		lower, upper = nil, mult.Lower
	}
	for _, bound := range []struct {
		property string
		node     ast.Node
	}{
		{pLowerBound, lower},
		{pUpperBound, upper},
	} {
		if err := e.multiplicityBound(subject, rangeNode, owner, bound.property, bound.node); err != nil {
			return err
		}
	}
	return nil
}

// multiplicityBound emits one bound of a multiplicity range: the literal the
// head states collapsed and the range owns through its own membership.
func (e *encoder) multiplicityBound(subject, rangeNode rdf.Term, owner, property string, node ast.Node) error {
	if node == nil {
		return nil
	}
	bound := e.ids.mintedNode(rdf.ExpressionIRI(subject, property), subject, property)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(bound), bound, rdf.OwningMembershipSuffix)
	e.graph.Add(subject, e.sysml(property), bound)
	e.graph.Add(rangeNode, e.sysml(property), bound)
	if err := e.expressionNode(bound, owner, node); err != nil {
		return err
	}
	e.emitMembershipCore(membership, bound, rangeNode, mOwningMembership, true)
	e.graph.Add(rangeNode, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(rangeNode, e.sysml(pOwnedMembership), membership)
	return nil
}

// parameterMembership is the membership metaclass and its parameter end for
// the member kinds whose declaration is a usage the membership owns, or ""
// for a member that is not a parameter.
func parameterMembership(kind ast.UsageKind) (class, end string) {
	switch kind {
	case ast.UsageSubject:
		return mSubjectMembership, "ownedSubjectParameter"
	case ast.UsageActor:
		return mActorMembership, "ownedActorParameter"
	case ast.UsageStakeholder:
		return mStakeholderMembership, "ownedStakeholderParameter"
	}
	return "", ""
}

// memberOwnedUsage is the membership metaclass, its owned end and its
// RequirementConstraintKind for the members whose declaration is a usage
// the membership owns but that is no parameter, or "" for any other kind.
func memberOwnedUsage(kind ast.UsageKind) (class, end, constraintKind string) {
	switch kind {
	case ast.UsageViewRendering:
		return mViewRenderingMembership, pOwnedRendering, ""
	case ast.UsageFramedConcern:
		return mFramedConcernMembership, pOwnedConcern, "requirement"
	case ast.UsageObjective:
		// An objective is a RequirementUsage its ObjectiveMembership, a FeatureMembership, owns
		// (SysML 8.3.19): no parameter, so composite and undirected, as the pilot exports it.
		return mObjectiveMembership, "ownedObjectiveRequirement", ""
	}
	return "", "", ""
}

// reference renders a name reference as a link when it resolves to an element
// this document declares or the norm fixes an id for, else as the written name.
func (e *encoder) reference(name *ast.QualifiedName) rdf.Term {
	if qualifiedText(name) == "" {
		return rdf.String("")
	}
	if variable, ok := e.loopVariableReference(name); ok {
		return variable
	}
	if event, ok := e.statedEvents[name]; ok {
		return event
	}
	if decl, fqn, ok := e.referent(name); ok {
		return e.ids.subjectForNode(decl, fqn)
	}
	if conjugate, ok := e.impliedConjugate(name); ok {
		return conjugate
	}
	if member, ok := e.impliedMember(name); ok {
		return member
	}
	return rdf.String(qualifiedText(name))
}

// impliedMember links a name to the feature its owner's notation implies (KerML 8.3.3.3.4): a flow's
// end or the feature it owns, a transition's link or link source, minted under that owner.
func (e *encoder) impliedMember(name *ast.QualifiedName) (rdf.Term, bool) {
	sym, ok := e.links[name]
	if !ok {
		sym, ok = e.res.PartSymbol(name, len(name.Parts)-1)
	}
	if !ok || sym == nil || sym.Named() {
		return rdf.Term{}, false
	}
	if implied, ok := symbols.ImpliedDeclOf(sym); ok {
		in, owner, ok := e.declaredSubject(implied.Of)
		if !ok {
			return rdf.Term{}, false
		}
		if i, ok := symbols.ImpliedFlowEndIndex(sym); ok {
			slot := rdf.ConnectorEndPosition(i)
			return in.ids.mintedNode(rdf.ExpressionIRI(owner, slot), owner, slot), true
		}
		if i, ok := symbols.ImpliedFlowEndFeatureIndex(sym); ok {
			slot := rdf.ConnectorEndPosition(i)
			end := in.ids.mintedNode(rdf.ExpressionIRI(owner, slot), owner, slot)
			return in.ids.mintedNode(rdf.ExpressionIRI(end, "ff"), end, "ff"), true
		}
		return rdf.Term{}, false
	}
	if sym.Expr == nil || sym.Expr.Owner == nil {
		return rdf.Term{}, false
	}
	var suffix string
	switch {
	case sym.Expr.Role == symbols.ExpressionTransitionLink:
		suffix = transitionLinkSuffix
	case sym.Expr.Role == symbols.ExpressionTransitionLinkParameter && sym.Expr.Index == 0:
		suffix = "_" + transitionLinkParameterSlots[0]
	default:
		return rdf.Term{}, false
	}
	in, owner, ok := e.declaredSubject(sym.Expr.Owner.Decl)
	if !ok {
		return rdf.Term{}, false
	}
	return in.ids.minted(rdf.IRI(owner.Value+suffix), owner, suffix), true
}

// declaringEncoderOf is the encoder of the document declaring node: this one, or the sibling of the
// same model that writes it.
func (e *encoder) declaringEncoderOf(node ast.Node) *encoder {
	if node == nil {
		return nil
	}
	if _, here := e.names.FQN[node]; here {
		return e
	}
	return e.model.declaringEncoder(node)
}

// declaredSubject is the subject the declaration at node is written under, and the encoder writing it.
func (e *encoder) declaredSubject(node ast.Node) (*encoder, rdf.Term, bool) {
	in := e.declaringEncoderOf(node)
	if in == nil {
		return nil, rdf.Term{}, false
	}
	fqn, declared := in.names.FQN[node]
	if !declared {
		return nil, rdf.Term{}, false
	}
	return in, in.ids.subjectForNode(node, fqn), true
}

// loopVariableReference links a name to the `for` variable it reads: the ReferenceUsage
// minted under the loop, whose node the variable's symbol shares.
func (e *encoder) loopVariableReference(name *ast.QualifiedName) (rdf.Term, bool) {
	sym, ok := e.links[name]
	if !ok {
		sym, ok = e.res.PartSymbol(name, len(name.Parts)-1)
	}
	if !ok || !semantics.IsLoopVariable(sym) {
		return rdf.Term{}, false
	}
	// A loop an action usage is written as (`action a for …`) is that usage's element.
	node, written := sym.Decl, sym.OwnerScope
	if written.Node() == node {
		// A loop with a `{ … }` body declares its variable in a scope of its own.
		written = written.Parent()
	}
	if usage, ok := written.Node().(*ast.Usage); ok && naming.NodeStatement(usage) == node {
		node = usage
	}
	fqn, declared := e.names.FQN[node]
	if !declared {
		return rdf.Term{}, false
	}
	loop := e.ids.subjectForNode(node, fqn)
	return e.ids.mintedNode(rdf.ExpressionIRI(loop, xLoopVariable), loop, xLoopVariable), true
}

// impliedConjugate links a name written as `P::'~P'` to the ConjugatedPortDefinition
// minted beside P (SysML v2 8.3.12.3): implied, it has no declaration of its own here.
func (e *encoder) impliedConjugate(name *ast.QualifiedName) (rdf.Term, bool) {
	sym, ok := e.res.PartSymbol(name, len(name.Parts)-1)
	if !ok || sym == nil || !sym.IsConjugatedPortDefinition() {
		return rdf.Term{}, false
	}
	decl, fqn, ok := e.linked(semantics.OriginalPortDefinitionOf(sym), true)
	if !ok {
		return rdf.Term{}, false
	}
	return e.conjugateReference(e.ids.subjectForNode(decl, fqn)), true
}

// referent is the element reference links a name to, if any.
func (e *encoder) referent(name *ast.QualifiedName) (ast.Node, string, bool) {
	sym, ok := e.links[name]
	if !ok {
		sym, ok = e.res.PartSymbol(name, len(name.Parts)-1)
	}
	return e.linkedElement(name, sym, ok)
}

// edgeReference renders a transition or succession end from what the document
// walk bound it to; an end implied by position is no written reference.
func (e *encoder) edgeReference(name *ast.QualifiedName) rdf.Term {
	if qualifiedText(name) == "" {
		return rdf.String("")
	}
	sym, ok := e.links[name]
	if !ok {
		sym, ok = e.res.EndSymbol(name)
	}
	if !ok {
		// A name the edge judgement leaves alone still names a library member (`then done`).
		if member, found := e.res.PartSymbol(name, len(name.Parts)-1); found {
			if _, library := e.ids.libraryElement(member); library {
				sym, ok = member, true
			}
		}
	}
	return e.linkOrText(name, sym, ok)
}

// linkOrText links a resolved name to the element it names here, else to the
// alias declared here it was written through, else carries it as written.
func (e *encoder) linkOrText(name *ast.QualifiedName, sym *symbols.Symbol, ok bool) rdf.Term {
	if decl, fqn, ok := e.linkedElement(name, sym, ok); ok {
		return e.ids.subjectForNode(decl, fqn)
	}
	// The quotes an unrestricted name needs are notation, added when it is
	// written back out.
	return rdf.String(qualifiedText(name))
}

// linkedElement is the element a resolved name links to: the one it names here,
// else the alias declared here it was written through.
func (e *encoder) linkedElement(name *ast.QualifiedName, sym *symbols.Symbol, ok bool) (ast.Node, string, bool) {
	if decl, fqn, ok := e.linked(sym, ok); ok {
		return decl, fqn, true
	}
	return e.linked(e.res.PartAlias(name, len(name.Parts)-1))
}

// linked is the declaration and qualified name of the element a symbol names,
// by its name or its short name, declared or effectively, here or in the standard library; a `first x` label
// stands for the member x reaches past it, and a loop variable names none.
func (e *encoder) linked(sym *symbols.Symbol, ok bool) (ast.Node, string, bool) {
	if !ok || sym == nil {
		return nil, "", false
	}
	if label, isLabel := sym.Decl.(*ast.InitialNode); isLabel {
		if sym, ok = e.res.InitialSymbol(label); !ok {
			return nil, "", false
		}
	}
	if payload, fqn, ok := e.statedPayload(sym); ok {
		return payload, fqn, true
	}
	fqn, declared := e.names.FQN[sym.Decl]
	if !declared {
		if fqn, ok := e.siblingElement(sym); ok {
			return sym.Decl, fqn, true
		}
		if fqn, declared = e.ids.libraryElement(sym); !declared {
			return nil, "", false
		}
		e.claimLibrary(sym, fqn)
		return sym.Decl, fqn, true
	}
	if name, _ := naming.DeclaredNameAndMembers(sym.Decl); !name.Named && !sym.EffectiveName() && !sym.HasShortName() {
		return nil, "", false
	}
	return sym.Decl, fqn, true
}

// statedPayload is the payload feature `of T` has a flow or message own, which declares no node of
// its own: the type it states stands for it, under the name the flow gives its members.
func (e *encoder) statedPayload(sym *symbols.Symbol) (ast.Node, string, bool) {
	if sym.Named() || !semantics.IsFlowPayload(sym) || sym.OwnerScope == nil {
		return nil, "", false
	}
	flow, ok := sym.OwnerScope.Node().(*ast.Usage)
	if !ok {
		return nil, "", false
	}
	in := e.declaringEncoderOf(flow)
	if in == nil {
		return nil, "", false
	}
	payload := in.names.PayloadOf(flow)
	if payload == nil {
		return nil, "", false
	}
	fqn, declared := in.names.FQN[payload]
	return payload, fqn, declared
}

// text is the notation of a node as written, without the trivia its span runs
// on over.
func (e *encoder) text(node ast.Node) string {
	if node == nil {
		return ""
	}
	return strings.TrimSpace(e.src.code(node.Span()))
}

// headEnd is the offset of the `{` or `;` ending a usage's head, found after
// stepping over the head's own nodes so a value's braces are not mistaken for it.
func (e *encoder) headEnd(n *ast.Usage) int {
	span := n.Span()
	from := span.Offset
	for _, node := range headNodes(n) {
		if end := node.Span().End(); end > from && end <= span.End() {
			from = end
		}
	}
	tail := e.file.Text(source.Span{Offset: from, Len: span.End() - from})
	lx := lexer.New(source.New("head.sysml", []byte(tail)))
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.Kind == lexer.LBrace || tok.Kind == lexer.Semicolon {
			return from + tok.Span.Offset
		}
	}
	return span.End()
}

// headNodes lists the non-nil nodes a usage's head is written from.
func headNodes(n *ast.Usage) []ast.Node {
	var nodes []ast.Node
	add := func(candidates ...ast.Node) {
		for _, node := range candidates {
			if node != nil {
				nodes = append(nodes, node)
			}
		}
	}
	add(n.Value)
	if n.Multiplicity != nil {
		add(n.Multiplicity)
	}
	if n.CrossFeature != nil {
		add(n.CrossFeature)
	}
	for _, prefix := range n.Prefixes {
		if prefix != nil && prefix.Type != nil {
			add(prefix.Type)
		}
	}
	for _, rel := range n.Relationships {
		if rel != nil {
			add(rel, rel.Target)
			if rel.Multiplicity != nil {
				add(rel.Multiplicity)
			}
		}
	}
	for _, end := range n.ConnectorEnds {
		if end != nil {
			add(end, end.Target, end.Reference)
			if end.Multiplicity != nil {
				add(end.Multiplicity)
			}
		}
	}
	if flow := n.FlowEnds; flow != nil {
		add(flow, flow.From, flow.To, flow.Payload)
		if flow.PayloadDecl != nil {
			add(flow.PayloadDecl)
		}
		if flow.PayloadMultiplicity != nil {
			add(flow.PayloadMultiplicity)
		}
	}
	return nodes
}

// rdfLimitationsNote is the remedy for a construct the RDF mapping does not
// represent, as docs/reference/rdf-mapping.md states it.
const rdfLimitationsNote = "save to .sysml or .kerml instead, which writes the source exactly; " +
	"see docs/reference/rdf-mapping.md § Limitations"

// nodeDescription names a construct the way the notation does — "part def",
// "substate member" — so an error about one prints no Go type name.
func nodeDescription(node ast.Node) string {
	switch n := node.(type) {
	case nil:
		return "declaration"
	case *ast.Definition:
		return n.Kind.String() + " def"
	case *ast.Usage:
		return n.Kind.String() + " usage"
	}
	return spacedWords(strings.TrimPrefix(fmt.Sprintf("%T", node), "*ast."))
}

// spacedWords turns a node type's name into lower-case words, so
// "SubstateMember" reads as "substate member".
func spacedWords(name string) string {
	if name == "" {
		return "declaration"
	}
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte(' ')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (e *encoder) where(node ast.Node) string {
	pos := e.file.Lines().PosAt(node.Span().Offset)
	return fmt.Sprintf("%s:%d:%d", e.file.Name(), pos.Line, pos.Col)
}

// isTypeFeatureMember reports whether a membership wrapper was declared
// `member` (KerML.xtext TypeFeatureMember).
func isTypeFeatureMember(member ast.Node) bool {
	m, ok := member.(*ast.Membership)
	return ok && m.IsTypeFeature
}

// referencesFeature reports whether a usage names an existing feature rather
// than declaring one of its own (`perform doIt;`).
func referencesFeature(n *ast.Usage) bool {
	for _, rel := range n.Relationships {
		if rel.Kind == ast.RelReferences && rel.Target != nil {
			return true
		}
	}
	return false
}

// prefixCarriedByGraph reports a prefix the graph already states structurally:
// a state's `entry`/`do`/`exit` by the subaction membership that owns the
// action, an `include` by the IncludeUseCaseUsage metaclass.
func prefixCarriedByGraph(n *ast.Usage, metaclass string) bool {
	switch n.PrefixKeyword {
	case "entry", "do", "exit":
		return n.Kind == ast.UsageAction
	case "include":
		return n.Kind == ast.UsageUseCase
	case "succession":
		return metaclass == mSuccessionFlowUsage
	}
	return false
}

// nodeRelationships is a usage's head relationships as the graph states them:
// an accept node's `via` is its receiver parameter (acceptReceiver), not a
// relationship of its own, and an inclusion is as inclusionRelationships has it.
func nodeRelationships(n *ast.Usage, metaclass string) []*ast.Relationship {
	rels := inclusionRelationships(n)
	if metaclass != mAcceptAction {
		return rels
	}
	return slices.DeleteFunc(slices.Clone(rels), func(rel *ast.Relationship) bool {
		return rel != nil && rel.Kind == ast.RelVia
	})
}

// acceptReceiver emits an accept node's `via p` as a transition's trigger has it
// (encodeTrigger): a receiver parameter whose value is the FeatureReferenceExpression
// to p, owned after the node's members, which the AcceptActionUsage names as its
// receiverArgument (SysML.xtext AcceptNodeDeclaration, AcceptParameterPart).
func (e *encoder) acceptReceiver(n *ast.Usage, subject rdf.Term, fqn string) error {
	var via *ast.QualifiedName
	for _, rel := range n.Relationships {
		if rel != nil && rel.Kind == ast.RelVia {
			via, _ = rel.Target.(*ast.QualifiedName)
		}
	}
	if via == nil {
		return nil
	}
	ref := &ast.FeatureReference{Name: via}
	ref.NodeSpan = via.Span()
	receiver := &ast.Usage{Kind: ast.UsageAttribute, IsReference: true, Direction: ast.DirIn, Value: ref}
	receiver.NodeSpan = via.Span()
	e.triggerParams[receiver] = ""
	// After the node's members and the prefix metadata its head writes, which
	// take the indexes following them (prefixes).
	index := len(e.names.Kept(n.Members))
	for _, prefix := range n.Prefixes {
		if prefix != nil && !e.names.Skip(prefix) {
			index++
		}
	}
	if err := e.encodeInlineAt([]ast.Node{receiver}, index, fqn, subject); err != nil {
		return err
	}
	param := e.ids.subjectFor(naming.Positional(fqn, index))
	if value, ok := e.graph.Object(param, rdf.SysML+pValue); ok {
		e.graph.Add(subject, e.sysml(pReceiverArgument), value)
	}
	return nil
}

// inclusionRelationships is a usage's head relationships as the metamodel
// states an inclusion (SysML.xtext IncludeUseCaseUsage): `include <ref>;`
// names the use case it includes through an OwnedReferenceSubsetting, and
// `include use case u : T` includes itself, which its metaclass says, so the
// inclusion the parser records alongside its typing is no relationship of
// its own. Every other usage's are returned as they are.
func inclusionRelationships(n *ast.Usage) []*ast.Relationship {
	if n.Kind != ast.UsageUseCase || !slices.ContainsFunc(n.Relationships, func(rel *ast.Relationship) bool {
		return rel != nil && rel.Kind == ast.RelIncludes
	}) {
		return n.Relationships
	}
	declared := n.PrefixKeyword == "include"
	out := make([]*ast.Relationship, 0, len(n.Relationships))
	for _, rel := range n.Relationships {
		if rel == nil || rel.Kind != ast.RelIncludes {
			out = append(out, rel)
			continue
		}
		if declared {
			continue
		}
		referenced := *rel
		referenced.Kind = ast.RelReferences
		out = append(out, &referenced)
	}
	return out
}

// derivedName states sysml:name where the effective name is not the declared
// one, so a reader need not re-derive it from the naming feature. A metadata
// body's `name = …` declares none: its name is that of the feature it redefines.
func (e *encoder) derivedName(subject rdf.Term, node ast.Node, inMetadataBody bool) {
	if usage, ok := node.(*ast.Usage); ok && e.implicitMetadataBodyTarget(inMetadataBody, usage).Value != "" {
		e.graph.Add(subject, e.sysml(pName), rdf.String(usage.Ident.Name))
		return
	}
	if declared, _ := naming.DeclaredNameAndMembers(node); declared.Named {
		return
	}
	if name := e.names.EffectiveName(node); name.Named {
		e.graph.Add(subject, e.sysml(pName), rdf.String(name.Text))
	}
}

func qualifiedText(name *ast.QualifiedName) string {
	if name == nil {
		return ""
	}
	parts := make([]string, 0, len(name.Parts))
	for _, part := range name.Parts {
		parts = append(parts, naming.Segment(part.Text))
	}
	out := strings.Join(parts, "::")
	if name.Global {
		return "$::" + out
	}
	return out
}
