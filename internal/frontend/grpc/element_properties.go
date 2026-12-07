package grpc

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/elementids"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// GetElementProperties reads one element's metamodel properties by their specification names over the symbols the model resolved
// to (metamodel.SymbolStructure), a library element from its document's form; an excluded document's element answers its error.
func (s *Service) GetElementProperties(ctx context.Context, req *pb.GetElementPropertiesRequest) (*pb.GetElementPropertiesResponse, error) {
	if err := s.requireCapability(CapabilityElementProperties); err != nil {
		return nil, err
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	if strings.TrimSpace(req.ElementId) == "" {
		return nil, statusError(connect.CodeInvalidArgument, "element_id is required")
	}
	for _, name := range req.Properties {
		if strings.TrimSpace(name) == "" {
			return nil, statusError(connect.CodeInvalidArgument, "a property name is empty")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The reader is built once for every call on the model, so it is not abandoned midway.
	reader := cached.elementReader()
	if req.IncludeImplied && s.capabilities.has(CapabilityElementPropertiesImplied) {
		reader = cached.impliedElementReader()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp := s.elementProperties(reader, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp.ExcludedDocuments = reader.exclusions
	return resp, nil
}

// elementProperties answers req over the documents the model is read with.
func (s *Service) elementProperties(reader *elementReader, req *pb.GetElementPropertiesRequest) *pb.GetElementPropertiesResponse {
	if reader.idsRefusal != nil {
		return &pb.GetElementPropertiesResponse{Error: reader.idsRefusal.Error()}
	}
	sym, ok := s.lookupElement(reader, req)
	if !ok && req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID && s.capabilities.has(CapabilitySymbolLookupKind) {
		if err := reader.model.UnrecordedID(req.ElementId); err != nil {
			return &pb.GetElementPropertiesResponse{Error: fmt.Sprintf("element not found: %v", err)}
		}
	}
	return reader.answer(sym, ok, req.ElementId, req.Properties, s.looksUpByName(req), s.looksUpByID(req))
}

// answer reads properties of the symbol a lookup of id found (ok), a library element from its document's form;
// byID says the lookup read id as an id alone.
func (r *elementReader) answer(sym *symbols.Symbol, ok bool, id string, properties []string, byName, byID bool) *pb.GetElementPropertiesResponse {
	if ok && !r.model.Index.Library(sym) {
		if excluded := r.excluded[sym.DocName]; excluded != nil {
			return &pb.GetElementPropertiesResponse{Error: excluded.Error}
		}
		if sym, ok = r.held(sym); ok && !r.model.Index.Library(sym) {
			return r.read(sym, properties)
		}
	}
	if ok && sym.Named() && sym.Kind != symbols.SymbolAlias {
		// An alias's name reads as the element it names; its own id is the Membership's.
		id = r.model.Index.GetFQN(sym)
	}
	if !ok && !byID && r.model.Index.BelowWorkspaceRoot(id) {
		// The model's namespace of a library's name is the one the name is read under.
		return &pb.GetElementPropertiesResponse{Error: fmt.Sprintf("element not found: %s", id)}
	}
	resp := libraryElementProperties(id, properties, byName)
	if ok && resp.Error == "" {
		// A read of every property lists only what the library form populates.
		if len(properties) == 0 && !slices.ContainsFunc(resp.Properties, isFeaturingType) {
			named := libraryElementProperties(id, []string{"featuringType"}, byName)
			if r.addModelFeaturingTypes(sym, named) {
				resp.Properties = append(resp.Properties, named.Properties...)
			}
			return resp
		}
		r.addModelFeaturingTypes(sym, resp)
	}
	return resp
}

// symbolProperties derives the named properties of sym, reported under id, for GetSymbol: one entry per name, in order,
// each saying in `unsupported` why the element cannot be read when it cannot.
func (r *elementReader) symbolProperties(sym *symbols.Symbol, id string, names []string) []*pb.ElementProperty {
	var resp *pb.GetElementPropertiesResponse
	if r.idsRefusal != nil {
		resp = &pb.GetElementPropertiesResponse{Error: r.idsRefusal.Error()}
	} else {
		resp = r.answer(sym, true, id, names, false, false)
	}
	if resp.Error == "" {
		return resp.Properties
	}
	out := make([]*pb.ElementProperty, len(names))
	for i, name := range names {
		out[i] = &pb.ElementProperty{Name: name, Unsupported: resp.Error}
	}
	return out
}

// ownerID is the id the reader holds the owner sym's declaration states under, "" when it states none: what
// names the owner of an element held by its id alone in a model whose own identities do not reach that owner.
// The owner is read from the model's symbol context under its lock, the id from the reader's under r.mu.
func (r *elementReader) ownerID(sym *symbols.Symbol) string {
	owners, ok := r.statedOwners(sym)
	if !ok || len(owners) == 0 {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id, _ := r.ids.Of(owners[0])
	return id
}

func (r *elementReader) statedOwners(sym *symbols.Symbol) ([]*symbols.Symbol, bool) {
	sc := r.model.SymbolContext()
	defer sc.Lock()()
	return sc.Semantics.StatedReflectiveElements(sym, "owner")
}

// readsLibraryElement reports whether id read as an element id, stated so or not, is an element of the
// library: a name the model declares too, or one below a root it declares, reads the model's or nothing.
func (r *elementReader) readsLibraryElement(id string) bool {
	if id == "" {
		return false
	}
	for _, lookup := range []func(string) []*symbols.Symbol{r.model.LookupSymbol, r.model.LookupElementID} {
		syms := lookup(id)
		if len(syms) == 0 || slices.ContainsFunc(syms, func(sym *symbols.Symbol) bool { return !r.model.Index.Library(sym) }) {
			return false
		}
	}
	return true
}

// libraryElementSymbol answers GetSymbol for the standard-library element id that has no symbol (an unnamed
// membership, typing or multiplicity of the library) from its document's form; nil when the library holds none.
func (r *elementReader) libraryElementSymbol(id string, names []string, byID bool) *pb.SymbolInfo {
	resp := r.answer(nil, false, id, append([]string{"owner"}, names...), false, byID)
	// A name is read by the symbol lookup alone: what that refused is not answered here under the element's id.
	if resp.Error != "" || resp.Element.Id != id {
		return nil
	}
	info := &pb.SymbolInfo{Id: resp.Element.Id, Metaclass: resp.Element.Metaclass, Properties: resp.Properties[1:]}
	if ontology.IsAncestorOrSelf(info.Metaclass, "Relationship") {
		info.Kind = symbols.SymbolRelationship.String()
	}
	for _, value := range resp.Properties[0].Values {
		if owner := value.GetElement(); owner != nil {
			// A named owner is addressed as GetSymbol reports it, by its qualified name, where that reads it.
			if info.OwnerId = owner.QualifiedName; !r.readsLibraryElement(info.OwnerId) {
				info.OwnerId = owner.Id
			}
		}
	}
	return info
}

// addModelFeaturingTypes adds to a library feature's featuringType the types the model's own
// `featuring` declarations give it (KerML 8.3.3.3.4), and reports whether it had any to add.
func (r *elementReader) addModelFeaturingTypes(sym *symbols.Symbol, resp *pb.GetElementPropertiesResponse) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	var types []*symbols.Symbol
	for _, featuring := range r.semantics.StandaloneTypeFeaturings(sym) {
		// A declaration of a document the model is read without is not read.
		if typ := r.semantics.StandaloneFeaturingType(featuring); typ != nil && r.excluded[featuring.DocName] == nil &&
			!slices.Contains(types, typ) {
			types = append(types, typ)
		}
	}
	names := func(typ *symbols.Symbol) func(*pb.ElementPropertyValue) bool {
		ref := r.ref(typ, r.structure.ElementFor(typ))
		return func(value *pb.ElementPropertyValue) bool {
			element := value.GetElement()
			return element != nil && (element.Id == ref.Id || ref.QualifiedName != "" && element.QualifiedName == ref.QualifiedName)
		}
	}
	declared := r.semantics.FeaturingTypes(sym)
	added := false
	for _, property := range resp.Properties {
		if len(types) == 0 || !isFeaturingType(property) {
			continue
		}
		added = true
		// The declared types come first and the owning type after, as every other read orders them.
		at := slices.IndexFunc(property.Values, func(value *pb.ElementPropertyValue) bool {
			return !slices.ContainsFunc(declared, func(typ *symbols.Symbol) bool { return names(typ)(value) })
		})
		if at < 0 {
			at = len(property.Values)
		}
		for _, typ := range types {
			if !slices.ContainsFunc(property.Values, names(typ)) {
				ref := r.ref(typ, r.structure.ElementFor(typ))
				property.Values = slices.Insert(property.Values, at, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: ref}})
				at++
			}
		}
	}
	return added
}

// isFeaturingType reports whether a read property is a supported Feature::featuringType.
func isFeaturingType(property *pb.ElementProperty) bool {
	return property.Name == "featuringType" && property.DefiningClass == "Feature" && property.Unsupported == ""
}

// looksUpByID reports whether the request reads its element by id alone.
func (s *Service) looksUpByID(req *pb.GetElementPropertiesRequest) bool {
	return s.capabilities.has(CapabilitySymbolLookupKind) && req.Lookup == pb.LookupKind_LOOKUP_KIND_ELEMENT_ID
}

// lookupElement finds the symbol a request names, as the lookup kind it states; without
// a kind, element_id is read as an id first, then as a name.
func (s *Service) lookupElement(r *elementReader, req *pb.GetElementPropertiesRequest) (*symbols.Symbol, bool) {
	if s.capabilities.has(CapabilitySymbolLookupKind) {
		switch req.Lookup {
		case pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME:
			sym, ok, _ := r.lookupNamed(req.ElementId, r.model.ResolveQualifiedMemberName)
			return sym, ok
		case pb.LookupKind_LOOKUP_KIND_ELEMENT_ID:
			return r.lookupID(req.ElementId)
		}
	}
	return r.lookup(req.ElementId)
}

// looksUpByName reports whether the request reads its element by qualified name alone.
func (s *Service) looksUpByName(req *pb.GetElementPropertiesRequest) bool {
	return s.capabilities.has(CapabilitySymbolLookupKind) && req.Lookup == pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME
}

// libraryElementProperties answers a standard-library element from the API
// element form of its own library document.
func libraryElementProperties(id string, properties []string, byName bool) *pb.GetElementPropertiesResponse {
	element, form, known, err := libraryElementForm(id, byName)
	if err != nil {
		return &pb.GetElementPropertiesResponse{Error: err.Error()}
	}
	if !known {
		return &pb.GetElementPropertiesResponse{Error: fmt.Sprintf("element not found: %s", id)}
	}
	resp := &pb.GetElementPropertiesResponse{Element: libraryElementRefOf(form, element.ID)}
	if len(properties) == 0 {
		for _, property := range element.Properties {
			resp.Properties = append(resp.Properties, libraryElementPropertyOf(form, element, property.Name))
		}
		return resp
	}
	for _, name := range properties {
		resp.Properties = append(resp.Properties, libraryElementPropertyOf(form, element, name))
	}
	return resp
}

// libraryElementForm reads a standard-library element by qualified name alone (byName),
// else by the form's id or the name GetSymbol reports it under.
func libraryElementForm(id string, byName bool) (export.APIJSONElement, *export.ElementForm, bool, error) {
	if byName {
		return export.LibraryElementFormNamed(id)
	}
	return export.LibraryElementForm(id)
}

// elementReader evaluates the metamodel over a model's symbols. The semantic
// model and the evaluator memoize without locking, so reads take mu.
type elementReader struct {
	model *CachedModel
	// exclusions are the documents the model is read without, in document order; excluded indexes them by name.
	exclusions []*pb.ExcludedDocument
	excluded   map[string]*pb.ExcludedDocument
	mu         sync.Mutex
	semantics  *semantics.Model
	structure  *metamodel.SymbolStructure
	evaluator  *metamodel.Evaluator
	// ids spells every element by the id the API element form (Convert) writes and resolves it
	// back; nil when the form refuses the model whole, which every read then answers (idsRefusal).
	ids        *export.SymbolIDs
	idsRefusal error
	// book addresses every element by the id a client reads it back by, the ids a rendering reports.
	book *elementids.Book
}

// elementReader is the model's symbol-backed property reader, built on first use.
func (m *CachedModel) elementReader() *elementReader {
	m.elementReaderOnce.Do(func() {
		m.elementReaderValue = m.newElementReader(false)
	})
	return m.elementReaderValue
}

// impliedElementReader is elementReader over the model with its implied relationships included
// (KerML 8.3.2.1: every element states isImpliedIncluded and owns the ones it implies), built on first use.
func (m *CachedModel) impliedElementReader() *elementReader {
	m.impliedElementReaderOnce.Do(func() {
		m.impliedElementReaderValue = m.newElementReader(true)
	})
	return m.impliedElementReaderValue
}

// newElementReader builds a property reader over the model's symbols, its semantic model including
// the implied relationships or leaving them out for every element alike.
func (m *CachedModel) newElementReader(includeImplied bool) *elementReader {
	{
		resolver := resolve.New(m.Index)
		// References are read through the resolver's record of the documents (referencedSymbol), made
		// with the semantic model attached so what a redefinition masks (KerML 8.3.3.3.6) is not inherited by name.
		sem := semantics.NewModel(resolver)
		if includeImplied {
			sem.IncludeImpliedRelationships()
		}
		resolver.SetModel(sem)
		for _, doc := range m.Documents {
			if doc != nil && doc.Source != nil && doc.Root != nil {
				resolver.ResolveDocument(doc.Source.Name(), doc.Root)
			}
		}
		sem.SetSourceText(cachedSourceText(m))
		reader := &elementReader{model: m, excluded: map[string]*pb.ExcludedDocument{}, semantics: sem}
		documents := make([]elementids.Document, 0, len(m.Documents))
		for _, doc := range m.Documents {
			if doc != nil {
				documents = append(documents, elementids.Document{File: doc.Source, Root: doc.Root, Unreadable: elementids.Unreadable(doc.Source, doc.ParseDiags)})
			}
		}
		// The book walks the model's ownership through the semantic model, which memoizes
		// without locking: opened here, before the evaluator shares it.
		opened := elementids.Open(&reader.mu, m.Index, resolver, sem, documents, func(sym *symbols.Symbol) string {
			return m.SymbolContext().Identity(sym)
		})
		reader.book, reader.structure, reader.ids, reader.idsRefusal = opened.Book, opened.Structure, opened.IDs, opened.Refusal
		reader.evaluator = metamodel.New(resolver, sem, metamodel.Options{Structure: reader.structure})
		for _, exclusion := range opened.Excluded {
			left := &pb.ExcludedDocument{Document: exclusion.Document, Error: exclusion.Err.Error()}
			reader.exclusions = append(reader.exclusions, left)
			reader.excluded[left.Document] = left
		}
		reader.structure.SetUnreadDocuments(func(document string) bool { return reader.excluded[document] != nil })
		return reader
	}
}

// readable is the first of syms a document the model is read with declares, else the first.
func (r *elementReader) readable(syms []*symbols.Symbol) *symbols.Symbol {
	for _, sym := range syms {
		if sym != nil && r.excluded[sym.DocName] == nil {
			return sym
		}
	}
	return syms[0]
}

// lookup finds the symbol a request addresses: the form's id, a qualified name from the root
// (ResolveMemberName), a symbol id the model resolves (inherited or positional), or a path address.
func (r *elementReader) lookup(id string) (*symbols.Symbol, bool) {
	if sym, ok := r.ids.Symbol(id); ok {
		return sym, true
	}
	if sym, ok, named := r.lookupNamed(id, r.model.ResolveMemberName); named {
		return sym, ok
	}
	if syms := r.model.LookupSymbol(id); len(syms) > 0 {
		return r.readable(syms), true
	}
	return r.lookupPath(id)
}

// lookupNamed finds the element a name states: resolved from the root by resolve, else as a member
// chain names it; named reports the name settled it (declared but not visible from the root: nothing).
func (r *elementReader) lookupNamed(name string, resolve func(string) []*symbols.Symbol) (sym *symbols.Symbol, ok, named bool) {
	if syms := resolve(name); len(syms) > 0 {
		sym := r.readable(syms)
		if r.excluded[sym.DocName] != nil {
			// A name a readable document declares too is read from that one.
			declared := append(symbolfacts.LookupNamed(r.model.Index, name), r.model.LookupNamedMember(name)...)
			if len(declared) > 0 {
				sym = r.readable(append(declared, sym))
			}
		}
		return sym, true, true
	}
	if len(symbolfacts.LookupNamed(r.model.Index, name)) > 0 {
		return nil, false, true
	}
	if syms := r.model.LookupNamedMember(name); len(syms) > 0 {
		return r.readable(syms), true, true
	}
	if parameter := r.statedParameter(name); parameter != nil {
		return parameter, true, true
	}
	return nil, false, false
}

// statedParameter is the parameter an action's notation states under name where no member lookup reaches
// it: a `for` loop's variable, declared in the loop's body, or an assignment's target.
func (r *elementReader) statedParameter(name string) *symbols.Symbol {
	segments := symbolfacts.NameSegments(name)
	if len(segments) < 2 {
		return nil
	}
	loop, variable := segments[len(segments)-2], segments[len(segments)-1]
	// The loop is reached as a name reaches any member: declared, or inherited by the type the path names.
	path := strings.Join(segments[:len(segments)-1], "::")
	owners := r.model.Index.LookupQualified(path)
	if len(owners) == 0 {
		owners = r.model.LookupNamedMember(path)
	}
	if len(owners) == 0 {
		// A segment that holds `::` is one segment only as the notation split it.
		owners = r.model.ResolveMemberSegments(segments[:len(segments)-1])
	}
	if len(owners) != 1 || r.model.Index.Library(owners[0]) {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// The member walk splits a segment that holds `::`: the loop found must be the one the path names.
	if !answersTo(r.semantics.NameSourceOf(owners[0]), loop) {
		return nil
	}
	parameters, _ := r.semantics.ReflectiveElements(owners[0], "parameter")
	for _, parameter := range parameters {
		if answersTo(r.semantics.NameSourceOf(parameter), variable) {
			return parameter
		}
	}
	return nil
}

// answersTo reports whether name is the name or the short name source declares.
func answersTo(source *symbols.Symbol, name string) bool {
	return source != nil && (source.Named() && source.Name == name || source.ShortName != "" && source.ShortName == name)
}

// lookupID finds the element an id names: the id the API element form writes, else the id
// GetSymbol reports the element under, else a path address.
func (r *elementReader) lookupID(id string) (*symbols.Symbol, bool) {
	if sym, ok := r.ids.Symbol(id); ok {
		return sym, true
	}
	if syms := r.model.LookupElementID(id); len(syms) > 0 {
		return r.readable(syms), true
	}
	return r.lookupPath(id)
}

// lookupPath resolves a path address (pathSymbol) under r.mu.
func (r *elementReader) lookupPath(id string) (*symbols.Symbol, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pathSymbol(id, 0)
}

// A path address steps from an addressed element: pathSegmentRelationship to its n-th owned
// relationship, pathSegmentElement to the k-th element a relationship owns.
const (
	pathSegmentRelationship = elementids.SegmentRelationship
	pathSegmentElement      = elementids.SegmentElement
	maxPathDepth            = elementids.MaxPathDepth
)

// pathSymbol resolves a path address under r.mu: the prefix is an address of
// its own, the last segment a step from it.
func (r *elementReader) pathSymbol(id string, depth int) (*symbols.Symbol, bool) {
	if sym, ok := r.book.Addressed(id); ok {
		return sym, true
	}
	if depth > maxPathDepth {
		return nil, false
	}
	dot := strings.LastIndex(id, ".")
	if dot <= 0 || dot+2 >= len(id) {
		return nil, false
	}
	base, step := id[:dot], id[dot:dot+2]
	ordinal, err := strconv.Atoi(id[dot+2:])
	if err != nil || ordinal < 0 {
		return nil, false
	}
	var owner *symbols.Symbol
	if syms := r.model.LookupSymbol(base); len(syms) > 0 {
		owner = syms[0]
	} else if sym, ok := r.pathSymbol(base, depth+1); ok {
		owner = sym
	} else {
		return nil, false
	}
	var steps []metamodel.Element
	switch step {
	case pathSegmentRelationship:
		steps, _ = r.structure.OwnedRelationships(r.structure.ElementFor(owner))
	case pathSegmentElement:
		steps, _ = r.structure.OwnedRelatedElements(r.structure.ElementFor(owner))
	default:
		return nil, false
	}
	if ordinal >= len(steps) {
		return nil, false
	}
	sym, ok := r.structure.SymbolOf(steps[ordinal])
	if !ok {
		return nil, false
	}
	r.book.Record(sym, id)
	return sym, true
}

// held is the symbol the reader's own model holds for the element sym stands for, as a name resolves through the symbol
// context's model; a parameter the form holds no element for reads as the feature it redefines, false when it redefines none.
func (r *elementReader) held(sym *symbols.Symbol) (*symbols.Symbol, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for range maxPathDepth {
		if sym.Expr == nil && sym.Named() {
			return sym, true
		}
		sym = r.semantics.OwnNodeParameter(sym)
		stated := r.semantics.NamedByNodeParameterRole(sym)
		if id, ok := r.ids.Of(sym); ok {
			// A parameter the form holds no element for shares its span, and so its id, with the expression it is bound to.
			if held, ok := r.ids.Symbol(id); ok && !(stated && sym.Expr != nil && (held.Expr == nil || *held.Expr != *sym.Expr)) {
				return held, true
			}
		}
		if !stated {
			return sym, true
		}
		redefined := r.semantics.ImpliedRedefinitions(sym)
		if len(redefined) == 0 {
			return sym, false
		}
		sym = redefined[0]
	}
	return sym, false
}

// read answers the properties of sym: the named ones, or every property its
// metaclass declares.
func (r *elementReader) read(sym *symbols.Symbol, properties []string) *pb.GetElementPropertiesResponse {
	r.mu.Lock()
	defer r.mu.Unlock()
	element := r.structure.ElementFor(sym)
	class, known := r.structure.Metaclass(element)
	if !known {
		return &pb.GetElementPropertiesResponse{Error: fmt.Sprintf("element not found: %s", r.model.Index.GetFQN(sym))}
	}
	resp := &pb.GetElementPropertiesResponse{Element: r.ref(sym, element)}
	if len(properties) == 0 {
		for _, definition := range ontology.Properties() {
			if ontology.IsAncestorOrSelf(class, definition.DefiningClass) {
				resp.Properties = append(resp.Properties, r.property(element, class, definition.Name))
			}
		}
		return resp
	}
	for _, name := range properties {
		resp.Properties = append(resp.Properties, r.property(element, class, name))
	}
	return resp
}

// property answers one property of an element: its values when derived, none when the metaclass
// declares it without a value, else why there is no answer (undeclared, not derivable, omitted).
func (r *elementReader) property(element metamodel.Element, class, name string) *pb.ElementProperty {
	out := &pb.ElementProperty{Name: name}
	definition, declared := ontology.PropertyOf(class, name)
	if !declared {
		out.Unsupported = fmt.Sprintf("%s declares no property %s", class, name)
		return out
	}
	out.DefiningClass = definition.DefiningClass
	out.Many = definition.Many
	out.Derived = definition.Derived
	ruleClass := ruleDefiningClass(class, definition)
	if value, ok := r.evaluator.PropertyReadOnly(element, ruleClass, name); ok {
		out.Values = r.values(value)
		return out
	}
	if value, ok := r.statedProperty(element, definition); ok {
		out.Values = r.values(value)
		return out
	}
	if reason, omitted := omittedPropertyReasons()[definition.QualifiedName()]; omitted {
		out.Unsupported = fmt.Sprintf("%s is not derived by OpenSysML: %s", definition.QualifiedName(), reason)
		return out
	}
	if reason, explained := r.evaluator.Explain(element, ruleClass, name); explained {
		out.Unsupported = fmt.Sprintf("%s is not derived for this element: %s", definition.QualifiedName(), reason)
	}
	return out
}

// ruleDefiningClass is the class the evaluator keys the property's rule by: the most specific
// served rule the metaclass specializes (FeatureChainExpression::operator), else the ontology's.
func ruleDefiningClass(metaclass string, definition ontology.Property) string {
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
func (r *elementReader) statedProperty(element metamodel.Element, definition ontology.Property) (metamodel.Value, bool) {
	if definition.Derived {
		return metamodel.Value{}, false
	}
	if definition.Name == "elementId" {
		id, ok := r.structure.ElementIdentity(element)
		return metamodel.Value{Kind: metamodel.StringValue, String: id, Success: true}, ok
	}
	if definition.Kind == ontology.ObjectProperty {
		related, ok := r.structure.StatedRelatedElements(element, definition.Name)
		if !ok {
			return metamodel.Value{}, false
		}
		values := make([]metamodel.Value, 0, len(related))
		for _, el := range related {
			values = append(values, metamodel.Value{Kind: metamodel.ElementValue, Element: el, Success: true})
		}
		return metamodel.Value{Kind: metamodel.SequenceValue, Values: values, Success: true}, true
	}
	return r.structure.Attribute(element, definition.Name)
}

// values spells an evaluated value as property values: a collection member
// per value, one value for a single-valued property, none for null.
func (r *elementReader) values(value metamodel.Value) []*pb.ElementPropertyValue {
	switch value.Kind {
	case metamodel.NullValue:
		return nil
	case metamodel.SequenceValue:
		out := make([]*pb.ElementPropertyValue, 0, len(value.Values))
		for _, member := range value.Values {
			out = append(out, r.values(member)...)
		}
		return out
	case metamodel.ElementValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_Element{Element: r.refOf(value.Element)}}}
	case metamodel.MembershipValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_Element{Element: r.refOf(metamodel.MembershipElement(value.Membership))}}}
	case metamodel.StringValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_StringValue{StringValue: value.String}}}
	case metamodel.EnumValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_StringValue{StringValue: value.Enum}}}
	case metamodel.BooleanValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: value.Boolean}}}
	case metamodel.IntegerValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_IntValue{IntValue: value.Integer}}}
	case metamodel.RealValue:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_RealValue{RealValue: value.Real}}}
	}
	return nil
}

// refOf identifies an element the evaluator answered with: one of this
// structure's, or a symbol the evaluator named directly.
func (r *elementReader) refOf(element metamodel.Element) *pb.ElementRef {
	if ref, ok := r.libraryMembershipRef(element); ok {
		return ref
	}
	sym, ok := r.structure.SymbolOf(element)
	if !ok && element.Symbol != nil {
		sym, ok = element.Symbol, true
		if element.IsMembership && element.Membership.Symbol != nil {
			sym = element.Membership.Symbol
		}
		element = r.structure.ElementFor(sym)
	}
	if !ok {
		ref := &pb.ElementRef{}
		ref.Metaclass, _ = r.structure.Metaclass(element)
		return ref
	}
	return r.ref(sym, element)
}

// libraryMembershipRef identifies a library membership, an alias included, by the id the library
// document's form writes for it (fixed for a catalogued member, minted for an unnamed one).
func (r *elementReader) libraryMembershipRef(element metamodel.Element) (*pb.ElementRef, bool) {
	membership := element.Membership
	if !element.IsMembership || membership.Member == nil || !r.model.Index.Library(membership.Member) {
		return nil, false
	}
	ref := &pb.ElementRef{Metaclass: membership.Metaclass()}
	if membership.Symbol != nil {
		// A library alias is the Membership itself.
		alias, ok := identity.AliasMembershipOf(r.semantics, r.book.LibraryCatalog(), membership.Symbol)
		if !ok {
			return nil, false
		}
		ref.Id = alias.ID
		return ref, true
	}
	if library, ok := r.book.LibraryCatalog().ElementForSymbol(membership.Member); ok && library != nil {
		ref.Id = library.OwningMembershipID
	} else if member, ok := r.book.AnonymousMember(membership.Member); ok {
		ref.Id = member.OwningMembershipID
		if member.MembershipMetaclass != "" {
			ref.Metaclass = member.MembershipMetaclass
		}
	}
	if ref.Id == "" {
		return nil, false
	}
	if ref.Metaclass == "" {
		ref.Metaclass, _ = r.structure.Metaclass(element)
	}
	return ref, true
}

// ref identifies the element standing for sym: the id a client reads it back
// by, its qualified name when it has one, and its metaclass.
func (r *elementReader) ref(sym *symbols.Symbol, element metamodel.Element) *pb.ElementRef {
	ref := &pb.ElementRef{Id: r.book.Address(sym, 0), QualifiedName: r.qualifiedName(sym)}
	ref.Metaclass, _ = r.structure.Metaclass(element)
	return ref
}

// qualifiedName is the name that identifies sym, "" for an unnamed element.
func (r *elementReader) qualifiedName(sym *symbols.Symbol) string {
	if r.model.Index.Library(sym) {
		if sym.Name == "" {
			return r.libraryEffectiveQualifiedName(sym)
		}
		return r.model.Index.GetFQN(sym)
	}
	// Spelled by the metamodel's own Element::qualifiedName (KerML 8.2.4), the rule the export
	// writes too: a segment that is no identifier is quoted (Cmd's conjugate is P::Cmd::'~Cmd').
	if value, ok := r.evaluator.PropertyReadOnly(r.structure.ElementFor(sym), "Element", "qualifiedName"); ok && value.Kind == metamodel.StringValue {
		return value.String
	}
	return r.model.Index.QualifiedIdentity(sym)
}

// libraryEffectiveQualifiedName names an unnamed library feature by its effective name (KerML 8.2.4;
// BooleanEvaluation's `return : Boolean;` is Performances::BooleanEvaluation::result), else by its library path.
func (r *elementReader) libraryEffectiveQualifiedName(sym *symbols.Symbol) string {
	if r.semantics == nil {
		return ""
	}
	name := r.semantics.EffectiveNameOf(sym)
	owner := sym.Owner()
	if name == "" || owner == nil {
		if member, ok := r.book.AnonymousMember(sym); ok {
			return member.Path
		}
		return ""
	}
	ownerName := r.model.Index.GetFQN(owner)
	if ownerName == "" {
		return ""
	}
	return ownerName + "::" + name
}

// libraryElementRefOf identifies a standard-library element by the library
// form's knowledge of its id.
func libraryElementRefOf(form *export.ElementForm, id string) *pb.ElementRef {
	ref := &pb.ElementRef{Id: id}
	ref.QualifiedName, ref.Metaclass, _ = form.NameOf(id)
	return ref
}

// libraryElementPropertyOf answers one property of a library element from its form: its values,
// none when the metaclass declares it without a value, else the reason there is no answer.
func libraryElementPropertyOf(form *export.ElementForm, element export.APIJSONElement, name string) *pb.ElementProperty {
	out := &pb.ElementProperty{Name: name}
	definition, declared := ontology.PropertyOf(element.Metaclass, name)
	if declared {
		out.DefiningClass = definition.DefiningClass
		out.Many = definition.Many
		out.Derived = definition.Derived
	}
	for _, property := range element.Properties {
		if property.Name != name {
			continue
		}
		out.Values = libraryElementPropertyValues(form, property.Value)
		return out
	}
	if !declared {
		out.Unsupported = fmt.Sprintf("%s declares no property %s", element.Metaclass, name)
		return out
	}
	if reason, omitted := form.Omission(element.ID, name); omitted {
		out.Unsupported = fmt.Sprintf("%s is not derived for this element: %s", definition.QualifiedName(), reason)
		return out
	}
	if reason, omitted := omittedPropertyReasons()[definition.QualifiedName()]; omitted {
		out.Unsupported = fmt.Sprintf("%s is not derived by OpenSysML: %s", definition.QualifiedName(), reason)
	}
	return out
}

// libraryElementPropertyValues spells a form value as property values.
func libraryElementPropertyValues(form *export.ElementForm, value any) []*pb.ElementPropertyValue {
	switch v := value.(type) {
	case nil:
		return nil
	case []any:
		out := make([]*pb.ElementPropertyValue, 0, len(v))
		for _, member := range v {
			out = append(out, libraryElementPropertyValues(form, member)...)
		}
		return out
	case export.APIJSONReference:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_Element{Element: libraryElementRefOf(form, v.ID)}}}
	case string:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_StringValue{StringValue: v}}}
	case bool:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: v}}}
	case int64:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_IntValue{IntValue: v}}}
	case float64:
		return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_RealValue{RealValue: v}}}
	}
	return []*pb.ElementPropertyValue{{Value: &pb.ElementPropertyValue_Number{Number: fmt.Sprint(value)}}}
}

// omittedPropertyReasons keys the metamodel evaluator's omissions by the
// property's qualified name, "Connector::connectorEnd".
var omittedPropertyReasons = sync.OnceValue(func() map[string]string {
	reasons := map[string]string{}
	for _, omission := range metamodel.Omitted() {
		reasons[omission.DefiningClass+"::"+omission.Property] = omission.Reason
	}
	return reasons
})

// renderElementIDs hands a renderer the ids GetElementProperties answers the model's elements
// under, nil when the form refuses the model whole: one book names an element for a diagram and
// reads it back.
func (m *CachedModel) renderElementIDs() view.ElementIDs {
	reader := m.elementReader()
	return reader.book.Renderer(func(doc string) bool { return reader.excluded[doc] != nil })
}
