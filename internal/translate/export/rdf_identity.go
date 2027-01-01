package export

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// elementIdentity is one element's effective repository identity, in the
// encoder's terms: keyed by the qualified name the encoder computes.
type elementIdentity struct {
	id       string
	source   identity.Source
	declared bool
	// about reports that the declaring annotation is an `about`-form one, stated away from the element.
	about bool
	scope *identity.Scope
	// membership is the normative id of the owning membership, for a library element.
	membership string
	// root is the qualified name of the document root enclosing the element,
	// which the qualified-name text cannot split out itself (a quoted name may
	// carry :: inside it).
	root string
}

// identityFacts is the identity side table of one document translated for the
// encoder: effective ids by qualified name, and each ProjectRef scope keyed by
// the qualified name of the namespace that declares it.
type identityFacts struct {
	byFQN map[string]elementIdentity
	// byNode keys each identity by its declaration node: an unnamed element's
	// symbol name and the encoder's positional name cannot join on FQN.
	byNode map[ast.Node]elementIdentity
	// declSym is the symbol each declaration node was resolved as, which a
	// metadata body's members need to find the feature their name restates.
	declSym map[ast.Node]*symbols.Symbol
	// symByFQN is the symbol each qualified name the encoder computes was resolved as.
	symByFQN map[string]*symbols.Symbol
	// bodyParamSym is the symbol of each expression body's parameter by name; a
	// body parameter declares the body node, so declSym cannot hold it.
	bodyParamSym map[*ast.BodyExpr]map[string]*symbols.Symbol
	provenance   map[ast.Node]*identity.Scope
	// qualified reports a multi-scope document, whose scoped elements get
	// IRIs qualified by their scope so ids repeated across scopes stay apart.
	qualified bool
	// scopes are the keys of the identity scopes the document declares; a
	// model of several documents qualifies its IRIs when they number more
	// than one across all of them.
	scopes map[string]bool
	// model and res read the identity of a library element the document
	// refers to, which the table over its own root does not hold.
	model *semantics.Model
	res   *resolve.Resolver
	// library memoizes those lookups: the qualified name a library symbol's
	// normative id was recorded under, "" where the norm fixes none.
	library map[*symbols.Symbol]string
	// form is how derived ids are spelled; pkg memoizes each root's uuid
	// namespace, and pkgOf/localOf carry them to the derived subjects minted
	// under each element and node.
	form    IDForm
	pkg     map[string]string
	pkgOf   map[string]string
	localOf map[string]string
	// iriOf is the subject IRI each id of localOf is the local name of, built on first need (canonicalID).
	// indexed is how many subjects localOf held when iriOf was built.
	iriOf   map[string]string
	indexed int
	// multiplicities holds, by owner subject IRI, the ids the library fixes for the
	// MultiplicityRange a library feature declares; catalog places it, built on first need.
	multiplicities map[string]elementIdentity
	catalog        func() *identity.Catalog
}

// analyzeModel indexes the documents of one model together over the standard
// library and resolves each, as a workspace does: a reference from one to an
// element another declares resolves to it. A library file among them takes the
// bundled one's place, as it does for analyzeDocument.
func analyzeModel(documents []ModelDocument, snapshot *Library) (*resolve.Resolver, *semantics.Model) {
	base := snapshot.base()
	idx := symbols.NewOverlay(base)
	for _, doc := range documents {
		name, digest := doc.File.Name(), symbols.TextDigest(doc.File.Bytes())
		if scope := base.DocumentRoot(name); snapshot != nil && scope != nil && scope.Node() == doc.Root {
			continue
		}
		library := ""
		if lib, _, ok := idx.LibraryDocumentByDigest(digest); ok && idx.DocumentKind(lib) == doc.File.Kind() {
			library = lib
		}
		if library == "" {
			library = documentLibraryOver(doc.File, doc.Root, base)
		}
		tier := idx.DocumentLibraryTier(library)
		if tier.Library() {
			idx.RemoveDocument(library)
		}
		idx.AddDocumentWithKind(name, doc.Root, doc.File.Kind())
		if tier.Library() {
			idx.MarkLibraryDocument(name, symbols.LibraryDocument{Tier: tier, Digest: digest})
		}
	}
	// What a wildcard import re-exports is registered once every document is in.
	idx.ExpandWildcardImports()
	res := resolve.New(idx)
	model := semantics.NewModel(res)
	res.SetModel(model)
	for _, doc := range documents {
		res.ResolveDocument(doc.File.Name(), doc.Root)
	}
	return res, model
}

// AnalyzeDocument resolves one parsed document over the standard library and builds the identity
// of each element it declares, as a conversion of it to RDF does.
func AnalyzeDocument(file *source.SourceFile, root *ast.RootNamespace) (*resolve.Resolver, *semantics.Model, *identity.Table) {
	res, model := analyzeDocument(file, root, "", nil)
	return res, model, identity.Build(model, res, res.Index().DocumentRoot(file.Name()))
}

// analyzeDocument indexes one parsed document over the standard library and resolves every
// name it writes; a library file, or a copy in its language rooted at its packages, takes the bundled one's place.
func analyzeDocument(file *source.SourceFile, root *ast.RootNamespace, library string, snapshot *Library) (*resolve.Resolver, *semantics.Model) {
	name := file.Name()
	base := snapshot.base()
	idx := symbols.NewOverlay(base)
	digest := symbols.TextDigest(file.Bytes())
	if library == "" {
		if doc, _, ok := idx.LibraryDocumentByDigest(digest); ok && idx.DocumentKind(doc) == file.Kind() {
			library = doc
		}
	}
	if library == "" {
		library = documentLibraryOver(file, root, base)
	}
	tier := idx.DocumentLibraryTier(library)
	if tier.Library() {
		idx.RemoveDocument(library)
	}
	idx.AddDocumentWithKind(name, root, file.Kind())
	if tier.Library() {
		idx.MarkLibraryDocument(name, symbols.LibraryDocument{Tier: tier, Digest: digest})
	}
	res := resolve.New(idx)
	model := semantics.NewModel(res)
	res.SetModel(model)
	res.ResolveDocument(name, root)
	return res, model
}

// documentIdentity builds the identity side table for one parsed document,
// refusing an id that is not a constant string or is outside the id alphabet.
func documentIdentity(table *identity.Table, catalog func() *identity.Catalog, model *semantics.Model, res *resolve.Resolver, form IDForm) (*identityFacts, error) {
	facts := newIdentityFacts(form, model, res)
	facts.catalog = catalog
	scopeKeys := map[string]bool{}
	for _, sym := range table.Symbols() {
		info, ok := table.Info(sym)
		if !ok {
			continue
		}
		if err := facts.checkAnnotated(info); err != nil {
			return nil, err
		}
		facts.noteScope(info, scopeKeys)
		facts.index(sym, info, identityRoot(table, sym, info))
		facts.indexMultiplicityRange(sym, info)
	}
	facts.qualified = len(scopeKeys) > 1
	facts.scopes = scopeKeys
	return facts, nil
}

// newIdentityFacts is the empty side table for a document in the given id form.
func newIdentityFacts(form IDForm, model *semantics.Model, res *resolve.Resolver) *identityFacts {
	return &identityFacts{
		form:           form,
		byFQN:          map[string]elementIdentity{},
		byNode:         map[ast.Node]elementIdentity{},
		declSym:        map[ast.Node]*symbols.Symbol{},
		symByFQN:       map[string]*symbols.Symbol{},
		bodyParamSym:   map[*ast.BodyExpr]map[string]*symbols.Symbol{},
		provenance:     map[ast.Node]*identity.Scope{},
		model:          model,
		res:            res,
		library:        map[*symbols.Symbol]string{},
		multiplicities: map[string]elementIdentity{},
		pkg:            map[string]string{},
		pkgOf:          map[string]string{},
		localOf:        map[string]string{},
	}
}

// checkAnnotated refuses a symbol's ElementId annotation the export cannot carry.
func (f *identityFacts) checkAnnotated(info *identity.Info) error {
	if !info.Annotated {
		return nil
	}
	if err := exportableID(info); err != nil {
		return err
	}
	return nil
}

// noteScope records the scope a symbol's id is qualified under as the
// provenance of its symbol, and notes its key.
func (f *identityFacts) noteScope(info *identity.Info, scopeKeys map[string]bool) {
	if info.Scope == nil {
		return
	}
	f.provenance[info.Scope.Symbol.Decl] = info.Scope
	scopeKeys[info.Scope.Key()] = true
}

// identityRoot is the name segment of the root a symbol's id is derived under:
// the root's name when it has one, else its FQN.
func identityRoot(table *identity.Table, sym *symbols.Symbol, info *identity.Info) string {
	if root := identity.Root(sym); root != sym {
		ri, ok := table.Info(root)
		if !ok {
			return ""
		}
		if root.Named() {
			return naming.Segment(root.Name)
		}
		return ri.FQN
	}
	if sym.Named() {
		return naming.Segment(sym.Name)
	}
	return info.FQN
}

// index files a symbol's identity by FQN and declaration, and a body expression's
// named parameters by name.
func (f *identityFacts) index(sym *symbols.Symbol, info *identity.Info, root string) {
	el := elementIdentity{
		id:         info.EffectiveID,
		source:     info.Source,
		declared:   info.Source == identity.SourceDeclared,
		about:      info.Source == identity.SourceDeclared && len(info.Declarations) > 0 && info.Declarations[0].About,
		scope:      info.Scope,
		membership: info.OwningMembershipID(),
		root:       root,
	}
	f.byFQN[info.FQN] = el
	f.byNode[sym.Decl] = el
	f.symByFQN[info.FQN] = sym
	if sym.Decl != nil {
		f.declSym[sym.Decl] = sym
	}
	if body, ok := sym.Decl.(*ast.BodyExpr); ok && sym.Named() {
		if f.bodyParamSym[body] == nil {
			f.bodyParamSym[body] = map[string]*symbols.Symbol{}
		}
		f.bodyParamSym[body][sym.Name] = sym
	}
}

// indexMultiplicityRange files the ids this implementation mints for the
// MultiplicityRange a library feature declares (an unnamed member under its fixed id).
func (f *identityFacts) indexMultiplicityRange(sym *symbols.Symbol, info *identity.Info) {
	if !info.Fixed() || !sym.Named() {
		return
	}
	member := f.model.DeclaredMultiplicityMember(sym)
	if member == nil {
		return
	}
	anonymous, ok := identity.AnonymousMemberOf(f.model, f.catalog(), member)
	if !ok {
		return
	}
	f.multiplicities[rdf.ElementIRIForID(info.EffectiveID).Value] = elementIdentity{
		id: anonymous.ID, source: info.Source, membership: anonymous.OwningMembershipID,
	}
}

// libraryAliasMembership is the subject of the Membership a library alias is, under the id
// this implementation mints for it; ok is false for an alias the model itself declares.
func (f *identityFacts) libraryAliasMembership(alias *symbols.Symbol) (rdf.Term, bool) {
	if _, declared := f.byNode[alias.Decl]; declared || !f.res.Index().Library(alias) {
		return rdf.Term{}, false
	}
	membership, ok := identity.AliasMembershipOf(f.model, f.catalog(), alias)
	if !ok {
		return rdf.Term{}, false
	}
	return rdf.ElementIRIForID(membership.ID), true
}

// multiplicityRange is the IRIs of the MultiplicityRange the element at owner
// declares and of its owning membership: the library's fixed ones, else derived.
func (f *identityFacts) multiplicityRange(owner rdf.Term) (rangeNode, membership rdf.Term) {
	if el, ok := f.multiplicities[owner.Value]; ok {
		rangeNode, membership = rdf.IRI(rdf.Expression+el.id), rdf.ElementIRIForID(el.membership)
		f.record(rangeNode, f.pkgOf[owner.Value], el.id)
		f.record(membership, f.pkgOf[owner.Value], el.membership)
		return rangeNode, membership
	}
	rangeNode = f.mintedNode(rdf.ExpressionIRI(owner, "multiplicity"), owner, "multiplicity")
	return rangeNode, f.minted(rdf.OwningMembershipIRIOf(rangeNode), rangeNode, rdf.OwningMembershipSuffix)
}

// exportableID rejects an ElementId annotation the graph cannot carry back.
func exportableID(info *identity.Info) error {
	if !info.Declared {
		return &UnsupportedError{
			What: fmt.Sprintf("the ElementId annotation on %s", info.FQN),
			Note: "its id is not a constant string, so the id it declares cannot be carried into the graph",
		}
	}
	if info.DeclaredID == "" {
		return &UnsupportedError{
			What: fmt.Sprintf("the ElementId annotation on %s", info.FQN),
			Note: "its id is empty, and an element IRI cannot be built from an empty id",
		}
	}
	for i := 0; i < len(info.DeclaredID); i++ {
		c := info.DeclaredID[i]
		if !idByte(c) && c != '_' {
			return &UnsupportedError{
				What: fmt.Sprintf("the ElementId annotation on %s", info.FQN),
				Note: fmt.Sprintf("its id %q holds a byte outside [A-Za-z0-9_-], which an element IRI cannot carry", info.DeclaredID),
			}
		}
	}
	return nil
}

// idByte reports whether c may appear in a declared element id.
func idByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
}

// libraryName reports whether fqn names a bundled library element with a fixed
// id, so a reference to it links rather than carries text.
func (f *identityFacts) libraryName(fqn string) bool {
	if _, declared := f.byFQN[fqn]; declared {
		return true
	}
	_, ok := identity.LibraryCatalog(f.res.Index()).ElementNamed(fqn)
	return ok
}

// libraryElement records the fixed identity of a bundled library symbol on
// first sight and returns its qualified name; false where its library fixes no id.
func (f *identityFacts) libraryElement(sym *symbols.Symbol) (string, bool) {
	if fqn, seen := f.library[sym]; seen {
		return fqn, fqn != ""
	}
	f.library[sym] = ""
	if _, declared := f.byNode[sym.Decl]; declared || !f.res.Index().Library(sym) {
		return "", false
	}
	info, ok := identity.OfOver(f.catalog, f.model, f.res, sym)
	if !ok || !info.Fixed() || !sym.Named() {
		return "", false
	}
	if _, taken := f.byFQN[info.FQN]; taken {
		return "", false
	}
	el := elementIdentity{id: info.EffectiveID, source: info.Source, membership: info.OwningMembershipID()}
	f.byFQN[info.FQN] = el
	f.byNode[sym.Decl] = el
	f.library[sym] = info.FQN
	return info.FQN, true
}

// subjectFor returns the subject IRI of the element with the given qualified
// name: its effective id, scope-qualified when the document is multi-scope.
func (f *identityFacts) subjectFor(fqn string) rdf.Term {
	return f.subjectOf(f.byFQN[fqn], fqn)
}

// subjectForNode returns the subject IRI of the declaration at node, joining
// on the node itself so an unnamed element keeps its annotated identity.
func (f *identityFacts) subjectForNode(node ast.Node, fqn string) rdf.Term {
	el, ok := f.byNode[node]
	if !ok {
		return f.subjectFor(fqn)
	}
	return f.subjectOf(el, fqn)
}

// rootIRIOf returns the root package's element IRI as the qualified form
// spells it, so the uuid namespace derivation keys on (scope, root), not the
// root's name alone.
func (f *identityFacts) rootIRIOf(el elementIdentity, root string) string {
	id := rdf.EncodeElementID(root)
	if f.qualified && el.scope != nil {
		return rdf.ScopedElementIRIForID(rdf.ScopeQualifier(el.scope.Org, el.scope.ProjectID), id).Value
	}
	return rdf.ElementIRIForID(id).Value
}

// subjectOf builds the IRI of one identity; a derived id is re-encoded from
// the encoder's name, which positions an unnamed element the table cannot.
func (f *identityFacts) subjectOf(el elementIdentity, fqn string) rdf.Term {
	id := el.id
	if el.source == identity.SourceDerived || id == "" {
		id = rdf.EncodeElementID(fqn)
		var subject rdf.Term
		if f.qualified && el.scope != nil {
			subject = rdf.ScopedElementIRIForID(rdf.ScopeQualifier(el.scope.Org, el.scope.ProjectID), id)
		} else {
			subject = rdf.ElementIRIForID(id)
		}
		if f.form == IDUUID {
			// The root package's own id is the package namespace itself.
			root := el.root
			if root == "" {
				root = rootOf(fqn)
			}
			pkg := f.pkgFor(f.rootIRIOf(el, root))
			uuid := identity.DerivedID(pkg, id)
			if fqn == root {
				uuid = pkg
			}
			var out rdf.Term
			if f.qualified && el.scope != nil {
				out = rdf.ScopedElementIRIForID(rdf.ScopeQualifier(el.scope.Org, el.scope.ProjectID), uuid)
			} else {
				out = rdf.ElementIRIForID(uuid)
			}
			f.record(out, pkg, id)
			return out
		}
		f.record(subject, "", id)
		return subject
	}
	subject := rdf.ElementIRIForID(id)
	if f.qualified && el.scope != nil {
		subject = rdf.ScopedElementIRIForID(rdf.ScopeQualifier(el.scope.Org, el.scope.ProjectID), id)
	}
	pkg := ""
	if f.form == IDUUID {
		root := el.root
		if root == "" {
			root = rootOf(fqn)
		}
		pkg = f.pkgFor(f.rootIRIOf(el, root))
	}
	f.record(subject, pkg, id)
	return subject
}

// owningMembershipOf is the IRI of the membership owning the member declared at
// node: the id the norm fixes for a library element, else derived from the member's.
func (f *identityFacts) owningMembershipOf(node ast.Node, member rdf.Term) rdf.Term {
	if el, ok := f.byNode[node]; ok && el.membership != "" {
		return rdf.ElementIRIForID(el.membership)
	}
	return f.minted(rdf.OwningMembershipIRIOf(member), member, rdf.OwningMembershipSuffix)
}

// normativeMembership reports whether the norm fixes an id for the membership
// owning the element declared at node.
func (f *identityFacts) normativeMembership(node ast.Node) bool {
	return f.byNode[node].membership != ""
}

// declaredIDAt reports whether the declaration's id came from an explicit
// ElementId annotation, which the graph must record: explicitness is not
// recoverable from the value. An annotation restating a normative id declares
// nothing, and the graph reads that id as the norm's without the record.
func (f *identityFacts) declaredIDAt(node ast.Node) bool {
	return f.byNode[node].declared
}

// declaredAboutAt reports whether that annotation is an `about`-form one, which a declaration
// without a body needs to come back without one.
func (f *identityFacts) declaredAboutAt(node ast.Node) bool {
	return f.byNode[node].about
}
