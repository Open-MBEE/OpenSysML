package libs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// interfaceFormatVersion is the on-disk format version of an interface record.
// Bump it whenever InterfaceRecord, symbols.DocumentRecord or
// symbols.LibraryFacts changes shape or meaning.
const interfaceFormatVersion = 32

// ErrUnrecordable reports a document whose interface cannot be written without
// its tree: a fact a reader needs has no name to restore it by. The document is
// held loaded instead.
var ErrUnrecordable = errors.New("libs: document interface cannot be recorded")

// InterfaceRecord is a user document held as its interface: the scope tree
// another document can observe through the language, with facts in place of
// declarations, and the diagnostics its analysis reported. See
// docs/internals/interface-records.md.
type InterfaceRecord struct {
	Name        string
	Kind        source.Kind
	Digest      string // of the content the record was written from, as the workspace fingerprints it
	Scope       *symbols.DocumentRecord
	Diagnostics []diag.Diagnostic
	Mode        diag.ConformanceMode // the diagnostics answer this mode's question
	// UnusedDefinitions reports whether the diagnostics judged unused-definition.
	UnusedDefinitions bool
	// RedefinitionsOutsideInheritance reports whether they judged redefinition-outside-inheritance.
	RedefinitionsOutsideInheritance bool
	// Provenance is where the analysis got its answers (see Provenance); the
	// record holds only where it is valid.
	Provenance *Provenance
	// Members are the document's top-level members as written, which a session
	// lists of a file it loaded.
	Members []TopMember
}

// JudgedLints are the lints an analysis judges only where its caller asks, because judging
// them costs every analysis: a record holds their findings only when it was written with them judged.
type JudgedLints struct {
	UnusedDefinitions               bool
	RedefinitionsOutsideInheritance bool
}

// InterfaceKey derives the cache key of a document's interface record from its
// name and content, the digest of the library it was analyzed against, the
// conformance mode, the lints judged only on request, the build and the
// record format version: a record written
// under any other is never found. The name is part of the key because the
// record names its document (two files of equal content are two documents).
func (c *Cache) InterfaceKey(name string, content []byte, libraryDigest string, mode diag.ConformanceMode, judged JudgedLints) string {
	sum := sha256.Sum256(content)
	nameSum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:]) + "-n" + hex.EncodeToString(nameSum[:8]) + "-l" + libraryDigest +
		"-c" + strconv.Itoa(int(mode)) + "-u" + strconv.FormatBool(judged.UnusedDefinitions) + "-r" + strconv.FormatBool(judged.RedefinitionsOutsideInheritance) + "-b" + buildID() + "-i" + strconv.Itoa(interfaceFormatVersion)
}

// LoadInterface returns the interface record stored under key, or (nil, false)
// on any miss.
func (c *Cache) LoadInterface(key string) (*InterfaceRecord, bool) {
	var rec InterfaceRecord
	if !c.load(key, &rec) || rec.Scope == nil {
		return nil, false
	}
	return &rec, true
}

// StoreInterface writes rec under key, atomically (see Store).
func (c *Cache) StoreInterface(key string, rec *InterfaceRecord) error {
	return c.store(key, rec)
}

// WriteInterface writes the interface record of the named document from the
// analysis that just ran over it: its scope tree in idx, the resolver and model
// that analysis read through, the relationships the workspace-wide audits
// gathered from its body, and the diagnostics it reported. It fails with
// ErrUnrecordable when a fact another document can observe has no
// fully-qualified name to restore it by.
func WriteInterface(name string, kind source.Kind, idx *symbols.Index, r *resolve.Resolver,
	model *semantics.Model, gathered *symbols.GatheredRelationships, diags []diag.Diagnostic) (*InterfaceRecord, error) {
	root := idx.DocumentRoot(name)
	if root == nil {
		return nil, fmt.Errorf("%w: %s is not indexed", ErrUnrecordable, name)
	}
	w := &interfaceWriter{idx: idx, r: r, model: model}
	scope, err := symbols.RecordScope(root, keepInInterface, w.facts)
	if err != nil {
		return nil, err
	}
	if w.err != nil {
		return nil, w.err
	}
	scope.Gathered = gathered
	return &InterfaceRecord{Name: name, Kind: kind, Scope: scope, Diagnostics: diag.Clone(diags)}, nil
}

// keepInInterface says whether a member of a loaded scope belongs in the
// document's interface.
func keepInInterface(sym *symbols.Symbol) bool { return sym != nil }

type interfaceWriter struct {
	idx   *symbols.Index
	r     *resolve.Resolver
	model *semantics.Model
	err   error
}

// fail notes the first fact that could not be recorded.
func (w *interfaceWriter) fail(sym *symbols.Symbol, what string) {
	if w.err == nil {
		w.err = fmt.Errorf("%w: %s of %s", ErrUnrecordable, what, symbols.FQNOf(sym))
	}
}

// checkAnnotation fails the record for an annotation no reference restores the
// metadata type of, or with a value a record cannot carry: a quantity, which
// only the runtime evaluates.
func (w *interfaceWriter) checkAnnotation(sym *symbols.Symbol, a symbols.AnnotationFacts) {
	if a.Type.IsZero() {
		w.fail(sym, fmt.Sprintf("metadata type %s of an annotation", a.TypeFQN))
	}
	for _, v := range a.Values {
		if v.Value.Quantity != nil || slices.ContainsFunc(v.Values, isQuantity) {
			w.fail(sym, "quantity-valued annotation")
		}
	}
}

// isQuantity reports a value only the runtime evaluates, which no record carries.
func isQuantity(v symbols.FilterValue) bool { return v.Quantity != nil }

// ref is the reference a fact restores sym by, failing when none reaches it.
func (w *interfaceWriter) ref(of, sym *symbols.Symbol, what string) symbols.ElementRef {
	ref, ok := w.idx.RefTo(sym)
	if !ok {
		w.fail(of, fmt.Sprintf("%s (%s %q at %s:%d)", what, sym.Kind, sym.Name, sym.DocName, sym.DeclSpan.Offset))
		return symbols.ElementRef{}
	}
	return ref
}

// refs is ref over several targets.
func (w *interfaceWriter) refs(of *symbols.Symbol, syms []*symbols.Symbol, what string) []symbols.ElementRef {
	out := make([]symbols.ElementRef, 0, len(syms))
	for _, sym := range syms {
		if ref := w.ref(of, sym, what); !ref.IsZero() {
			out = append(out, ref)
		}
	}
	return out
}

// positions is ref over several targets keeping every position: zero for a nil one.
func (w *interfaceWriter) positions(of *symbols.Symbol, syms []*symbols.Symbol, what string) []symbols.ElementRef {
	if len(syms) == 0 {
		return nil
	}
	out := make([]symbols.ElementRef, len(syms))
	for i, sym := range syms {
		if sym != nil {
			out[i] = w.ref(of, sym, what)
		}
	}
	return out
}

// facts states what sym's declaration yields, as its record carries it.
func (w *interfaceWriter) facts(sym *symbols.Symbol) symbols.LibraryFacts {
	m := w.model
	supers := m.DirectSupertypes(sym)
	implied := slices.DeleteFunc(slices.Clone(m.ImplicitGenerals(sym)), func(base *symbols.Symbol) bool {
		return !slices.Contains(supers, base)
	})
	facts := symbols.LibraryFacts{
		Supers:         w.refs(sym, supers, "supertype"),
		ImpliedSupers:  w.refs(sym, implied, "implied supertype"),
		Unit:           unitFactsEntry(unitFactsOf(sym, m, w.idx)),
		Dimension:      dimensionFactsEntry(dimensionFactsOf(sym, m, w.idx)),
		Abstract:       symbols.IsAbstract(sym),
		LibraryPackage: symbols.IsLibraryPackage(sym),
		Redefines:      w.refs(sym, m.RedefinedFeatures(sym), "redefined feature"),
		About:          w.refs(sym, m.AnnotatedElementsOf(sym), "annotated element"),
	}
	if related := m.ConnectorRelatedFeaturesByEnd(sym); len(related) > 0 {
		facts.RelatedFeatures = w.relatedFeatureRefs(sym, related)
		facts.RelatedChains = w.relatedChainRefs(sym, related)
	}
	if paths := m.ConnectorEndFeaturePaths(sym); len(paths) > 0 {
		facts.EndPaths = make([][]symbols.ElementRef, len(paths))
		for i, path := range paths {
			if len(path) > 0 {
				facts.EndPaths[i] = w.refs(sym, path, "connector end path")
			}
		}
	}
	if facts.Supers == nil {
		facts.Supers = []symbols.ElementRef{}
	}
	if m.SupertypesProvisional(sym) {
		w.fail(sym, "provisional supertypes")
	}
	if ref := m.ReferencedFeature(sym); ref != nil {
		facts.References = w.ref(sym, ref, "referenced feature")
	}
	if general := m.FeatureValueGeneral(sym); general != nil {
		facts.ValueGeneral = w.ref(sym, general, "feature value general")
	}
	if sym.Kind == symbols.SymbolAlias {
		if target, ok := w.r.AliasTarget(sym); ok {
			facts.Alias = w.ref(sym, target, "alias target")
		}
	}
	facts.Multiplicity = m.MultiplicityFactsOf(sym)
	facts.Annotations = m.DeclaredAnnotationFactsOf(sym)
	facts.Annotation = m.AboutAnnotationFactsOf(sym)
	if _, ok := sym.Decl.(*ast.PrefixMetadata); ok {
		if types, supported := m.ReflectiveElements(sym, "type"); supported && len(types) == 1 {
			facts.MetadataType = w.ref(sym, types[0], "metadata type")
		}
	}
	for _, a := range facts.Annotations {
		w.checkAnnotation(sym, a)
	}
	if facts.Annotation != nil {
		w.checkAnnotation(sym, *facts.Annotation)
	}
	if ends, ok := m.OwnedConnectorEnds(sym); ok {
		facts.Ends = make([]symbols.ElementRef, len(ends))
		for i, end := range ends {
			// An end with no name of its own has no reference a record can carry.
			if end != nil && end.Named() {
				facts.Ends[i] = w.ref(sym, end, "connector end")
			}
		}
	}
	if values, ok := m.MetadataDefaultOf(sym); ok {
		if slices.ContainsFunc(values, isQuantity) {
			w.fail(sym, "quantity-valued metadata default")
		}
		facts.Default = values
	}
	facts.Direction, facts.Modifiers = declaredTraits(sym.Decl)
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		facts.Portion = usage.Portion
	}
	facts.Modifiers |= w.r.DeclarationTraits(sym)
	if m.IsFlowPayload(sym) {
		facts.Modifiers |= symbols.ModPayloadFeature
	}
	if m.UsageMayTimeVary(sym) {
		facts.Modifiers |= symbols.ModMayTimeVary
	}
	if sym.Kind == symbols.SymbolMetadataUsage && symbols.AnnotatesOthers(sym.Decl) {
		facts.Modifiers |= symbols.ModAnnotatesOthers
	}
	if sym.IsPrefixMetadata() {
		facts.Modifiers |= symbols.ModPrefixMetadata
	}
	facts.Node = sym.NodeKind()
	facts.Keyword = sym.Keyword()
	facts.Notation = sym.Notation()
	facts.UsageKind, _ = sym.UsageKind()
	facts.DefKind, _ = sym.DefinitionKind()
	if rel, ok := sym.RelationshipDecl(); ok {
		if member, memberOK := sym.Decl.(*ast.RelationshipMember); memberOK {
			scope := sym.OwnerScope
			if scope == nil {
				scope = sym.Scope
			}
			// A chain end names no element a record can restore: leave it zero.
			if !ast.IsFeatureChain(member.Source) {
				if src, resolved := w.r.ResolveTarget(scope, member.Source); resolved && src != nil {
					rel.Source = w.ref(sym, src, "relationship source")
				}
			}
			if !ast.IsFeatureChain(member.Target) {
				if tgt, resolved := w.r.ResolveTarget(scope, member.Target); resolved && tgt != nil {
					rel.Target = w.ref(sym, tgt, "relationship target")
				}
			}
		}
		facts.Relationship = &rel
	}
	rels := semantics.RelationshipsOf(sym)
	for i, rel := range rels {
		if rel == nil {
			continue
		}
		rf := symbols.RelationshipFacts{Kind: rel.Kind, Conjugated: rel.Conjugated}
		rf.Echo = semantics.IncludeUseCaseEcho(rels, i)
		rf.Chain = ast.IsFeatureChain(rel.Target)
		target, path := m.RecordedRelationshipTarget(sym, rel)
		if target != nil {
			rf.Target = w.ref(sym, target, rel.Kind.String()+" target")
		}
		if rel.Kind == ast.RelChains {
			rf.Path = w.positions(sym, path, "chains clause")
		} else if len(path) > 0 {
			rf.Path = w.refs(sym, path, rel.Kind.String()+" chain")
		}
		facts.Relationships = append(facts.Relationships, rf)
	}
	// A connector end's attachment is a reference subsetting it writes without a
	// clause, held after its written relationships as its reflection orders it.
	if end, ok := sym.Decl.(*ast.ConnectorEnd); ok {
		if target := semantics.ImpliedEndReference(end); target != nil {
			rf := symbols.RelationshipFacts{Kind: ast.RelReferences, Chain: ast.IsFeatureChain(target)}
			if referenced := m.ReferencedFeature(sym); referenced != nil {
				rf.Target = w.ref(sym, referenced, "connector end attachment")
			}
			if path := m.ChainTargetPath(sym, ast.RelReferences, target); len(path) > 0 {
				rf.Path = w.refs(sym, path, "connector end attachment chain")
			}
			facts.Relationships = append(facts.Relationships, rf)
		}
	}
	if subsetted := m.SubsettedMultiplicity(sym); subsetted != nil {
		facts.Relationships = append(facts.Relationships, symbols.RelationshipFacts{
			Kind:   ast.RelSubsets,
			Target: w.ref(sym, subsetted, "subsetted multiplicity"),
		})
	}
	if semantics.AcceptPayload(sym) {
		facts.Modifiers |= symbols.ModAcceptPayload
	}
	if symbols.IsFirstMarker(sym) {
		facts.Modifiers |= symbols.ModFirstMarker
	}
	if m.IsTypeFeatureMember(sym) {
		facts.Modifiers |= symbols.ModTypeFeatureMember
	}
	if base, bound, unconditional := m.BaseTypeFacts(sym); bound {
		if !unconditional {
			w.fail(sym, "conditional baseType binding")
		}
		facts.Modifiers |= symbols.ModBindsBaseType
		if base != nil {
			facts.BaseType = w.ref(sym, base, "baseType")
		}
	}
	return facts
}

// declaredTraits reads the direction and boolean modifiers a declaration states.
func declaredTraits(decl ast.Node) (ast.FeatureDirection, symbols.Modifiers) {
	var mods symbols.Modifiers
	set := func(on bool, mod symbols.Modifiers) {
		if on {
			mods |= mod
		}
	}
	switch d := decl.(type) {
	case *ast.Definition:
		set(d.IsVariation, symbols.ModVariation)
		set(d.IsIndividual, symbols.ModIndividual)
		set(d.IsAll, symbols.ModAll)
		set(d.IsConstant, symbols.ModConstant)
		set(d.IsEvent, symbols.ModEvent)
		set(d.IsParallel, symbols.ModParallel)
		return ast.DirNone, mods
	case *ast.Usage:
		set(d.IsEnd, symbols.ModEnd)
		set(d.IsDerived, symbols.ModDerived)
		set(d.ValueIsInitial, symbols.ModInitial)
		set(d.IsReference, symbols.ModReference)
		set(d.IsComposite, symbols.ModComposite)
		set(d.IsPortion, symbols.ModPortion)
		set(d.IsVariation, symbols.ModVariation)
		set(d.IsVariant, symbols.ModVariant)
		set(d.IsIndividual, symbols.ModIndividual)
		set(d.IsResult, symbols.ModResult)
		set(d.IsOrdered, symbols.ModOrdered)
		set(d.IsNonunique, symbols.ModNonunique)
		set(d.IsConstant, symbols.ModConstant)
		set(d.IsVariable, symbols.ModVariable)
		set(d.IsParallel, symbols.ModParallel)
		set(d.ValueIsDefault, symbols.ModDefault)
		set(d.Value != nil, symbols.ModValued)
		set(d.IsNegated, symbols.ModNegated)
		set(d.Keyword == "assert" || d.PrefixKeyword == "assert", symbols.ModAssert)
		set(d.IsIncludedUseCase(), symbols.ModInclude)
		set(d.DeclaresRequirement, symbols.ModDeclaresRequirement)
		set(d.IsAll, symbols.ModAll)
		set(d.IsChain, symbols.ModChain)
		set(d.IsEvent, symbols.ModEvent)
		set(d.IsExtendedUsage(), symbols.ModExtendedUsage)
		return d.Direction, mods
	case *ast.CrossFeatureMember:
		set(d.IsDerived, symbols.ModDerived)
		set(true, symbols.ModEnd)
		set(d.IsReference, symbols.ModReference)
		set(d.IsComposite, symbols.ModComposite)
		set(d.IsPortion, symbols.ModPortion)
		set(d.IsConstant, symbols.ModConstant)
		set(d.IsVariable, symbols.ModVariable)
		set(d.IsOrdered, symbols.ModOrdered)
		set(d.IsNonunique, symbols.ModNonunique)
		return d.Direction, mods
	case *ast.ConnectorEnd:
		set(true, symbols.ModEnd)
		return ast.DirNone, mods
	case *ast.TransitionMember:
		set(d.IsOrdered, symbols.ModOrdered)
		set(d.IsNonunique, symbols.ModNonunique)
		return ast.DirNone, mods
	case *ast.SubjectMember:
		set(d.BindingExpr != nil, symbols.ModValued)
		set(d.ValueIsDefault, symbols.ModDefault)
		return ast.DirNone, mods
	case *ast.Relationship:
		// A satisfy's `by x` gives its subject parameter the value x.
		set(d.Kind == ast.RelSubject && d.Target != nil, symbols.ModValued)
		return ast.DirNone, mods
	}
	if oc, ok := ast.OwnedConstraintOf(decl); ok {
		set(oc.Value != nil, symbols.ModValued)
		set(oc.ValueIsDefault, symbols.ModDefault)
	}
	return ast.DirNone, mods
}

// relatedFeatureRefs names a connector's related features by end position, zero for an end referencing none; a
// chained end (a connector's, a `then b.c;` or a `first a then b.c;` succession's) names the feature its chain reaches.
func (w *interfaceWriter) relatedFeatureRefs(of *symbols.Symbol, related []*symbols.Symbol) []symbols.ElementRef {
	out := make([]symbols.ElementRef, len(related))
	for i, feature := range related {
		if feature == nil {
			continue
		}
		if feature.Chain != nil {
			if chain, ok := w.model.ReflectiveElements(feature, "chainingFeature"); ok && len(chain) > 0 {
				feature = chain[len(chain)-1]
			}
		}
		out[i] = w.ref(of, feature, "related feature")
	}
	return out
}

// relatedChainRefs names the chain each chained end of a connector references as its chain Feature, by end
// position: the features it is written as, zero from the first resolving to nothing. Nil when no end is chained.
func (w *interfaceWriter) relatedChainRefs(of *symbols.Symbol, related []*symbols.Symbol) [][]symbols.ElementRef {
	var out [][]symbols.ElementRef
	for i, feature := range related {
		if feature == nil || feature.Chain == nil {
			continue
		}
		if out == nil {
			out = make([][]symbols.ElementRef, len(related))
		}
		out[i] = make([]symbols.ElementRef, w.model.WrittenChainLength(feature))
		chain, _ := w.model.ReflectiveElements(feature, "chainingFeature")
		for j, link := range chain {
			if j < len(out[i]) {
				out[i][j] = w.ref(of, link, "related feature chain")
			}
		}
	}
	return out
}
