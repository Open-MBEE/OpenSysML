package symbols

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// candidateNames holds, for the wildcard imports whose target the index left to name
// lookup, what each may bring under its importing namespace: the members of every
// namespace the target may name. Name lookup walks such an import itself, and a
// reader of the index alone is answered by it for the names held here.
type candidateNames struct {
	byName map[string][]candidateName
	// under lists the names held below each namespace.
	under map[string][]string
	// targets lists, per stated import of each namespace, what an unresolved target may name.
	targets map[string][][]string
}

// candidateName is one element an import may bring under a name; private when only
// a private import may, which keeps it from a reader outside the namespace.
type candidateName struct {
	sym     *Symbol
	private bool
}

// add records sym under parent::name and reports whether that widened what is held.
func (c *candidateNames) add(parent, name string, sym *Symbol, private bool) bool {
	key := joinFQN(parent, name)
	held := c.byName[key]
	for i, have := range held {
		if have.sym == sym {
			if have.private && !private {
				held[i].private = false
				return true
			}
			return false
		}
	}
	if len(held) == 0 {
		c.under[parent] = append(c.under[parent], name)
	}
	c.byName[key] = append(held, candidateName{sym, private})
	return true
}

// NameLookup reads name below the namespace ns as a reference from outside it does.
type NameLookup func(ns *Symbol, name string) []*Symbol

// nameLookupOver makes the name lookup over an index; nil until one is registered.
var nameLookupOver func(*Index) NameLookup

// RegisterNameLookup installs what makes the name lookup a reader of the index
// alone is answered by where the index left a name to it. The semantic model
// registers it, being what judges the filters deciding such a name. The one it
// replaces is returned, for a test to put back.
func RegisterNameLookup(over func(*Index) NameLookup) (replaced func(*Index) NameLookup) {
	replaced, nameLookupOver = nameLookupOver, over
	return replaced
}

// leftToNameLookup returns what name lookup reads fqn as, when the index holds
// candidates for it: an import it left to name lookup may bring an element there.
func (idx *Index) leftToNameLookup(fqn string) ([]*Symbol, bool) {
	sep := lastSeparator(fqn)
	if sep < 0 {
		return nil, false
	}
	ns, name := fqn[:sep], fqn[sep+len("::"):]
	if !slices.Contains(idx.candidates().under[ns], name) {
		return nil, false
	}
	return idx.readByNameLookup(ns, name)
}

// pastFilterByNameLookup returns what name lookup reads fqn as, when an element in
// syms is registered under it only through imports past an element filter: whether
// it satisfies one is the semantic model's to answer.
func (idx *Index) pastFilterByNameLookup(fqn string, syms []*Symbol) ([]*Symbol, bool) {
	sep := lastSeparator(fqn)
	if sep < 0 {
		return nil, false
	}
	reexported := idx.reexported.at(fqn)
	filtered := slices.ContainsFunc(syms, func(sym *Symbol) bool {
		if !reexported.has(sym) {
			return false
		}
		routes := idx.ReexportGates("", fqn, sym, "")
		return len(routes) != 0 && !slices.ContainsFunc(routes, func(filters []ElementFilter) bool { return len(filters) == 0 })
	})
	if !filtered {
		return nil, false
	}
	return idx.readByNameLookup(fqn[:sep], fqn[sep+len("::"):])
}

// replacesLibrary reports whether syms holds what a library declares or alone imports at or under a root
// namespace a workspace document declares too: that declaration replaces the library's, so the name is its to read.
func (idx *Index) replacesLibrary(fqn string, syms []*Symbol) bool {
	root, _, _ := strings.Cut(fqn, "::")
	if !slices.ContainsFunc(idx.fqn.at(root), func(sym *Symbol) bool { return !idx.bundled(sym) }) {
		return false
	}
	if slices.ContainsFunc(syms, idx.inLibrary) {
		return true
	}
	return idx.rootReplaced(fqn) && slices.ContainsFunc(syms, func(sym *Symbol) bool { return idx.libraryImportOnly(fqn, sym) })
}

// libraryImportOnly reports whether sym is under fqn only by an import of the library a loaded declaration of
// fqn's root namespace replaces: no loaded document brought it there. The caller has asked rootReplaced(fqn) once.
func (idx *Index) libraryImportOnly(fqn string, sym *Symbol) bool {
	return idx.reexported.at(fqn).has(sym) && !idx.loadedClaim(fqn, sym)
}

// WithoutLibraryImports drops from what the loaded namespace ns reads fqn as the elements only an import
// of the library it replaces brought there.
func (idx *Index) WithoutLibraryImports(ns *Symbol, fqn string, cands []*Symbol) []*Symbol {
	if ns == nil || idx.bundled(ns) || !idx.rootReplaced(fqn) || !slices.ContainsFunc(cands, func(sym *Symbol) bool { return idx.libraryImportOnly(fqn, sym) }) {
		return cands
	}
	return slices.DeleteFunc(slices.Clone(cands), func(sym *Symbol) bool { return idx.libraryImportOnly(fqn, sym) })
}

// WithoutLibraryImportedChildren drops from the members of the loaded namespace ns, under prefix, those
// only an import of the library it replaces brought there.
func (idx *Index) WithoutLibraryImportedChildren(ns *Symbol, prefix string, children []*Symbol) []*Symbol {
	if ns == nil || idx.bundled(ns) || !idx.rootReplaced(prefix) {
		return children
	}
	return slices.DeleteFunc(slices.Clone(children), func(child *Symbol) bool {
		only := false
		for _, name := range []string{MemberName(child), child.ShortName} {
			key := joinFQN(prefix, name)
			if name == "" || !idx.reexported.at(key).has(child) {
				continue
			}
			if idx.loadedClaim(key, child) {
				return false
			}
			only = true
		}
		return only
	})
}

// bundled reports whether a library document that no loaded document stands in for declares sym:
// a stand-in is a loaded declaration, which another loaded one does not replace.
func (idx *Index) bundled(sym *Symbol) bool {
	return idx.inLibrary(sym) && !idx.LibraryDocumentOf(sym.DocName).StandIn
}

// BelowWorkspaceRoot reports whether fqn names a member of a root namespace a workspace
// document declares, which a library's root namespace of that name is then not read for.
func (idx *Index) BelowWorkspaceRoot(fqn string) bool {
	sep := strings.Index(fqn, "::")
	if sep < 0 {
		return false
	}
	return slices.ContainsFunc(idx.fqn.at(fqn[:sep]), func(root *Symbol) bool { return !idx.inLibrary(root) })
}

// inLibrary reports whether a library document declares sym.
func (idx *Index) inLibrary(sym *Symbol) bool { return idx.IsLibraryDocument(sym.DocName) }

// workspaceOwners returns the elements name lookup reads ns as, below the workspace's
// declarations of its root namespace alone.
func (idx *Index) workspaceOwners(lookup *sharedNameLookup, ns string) (out []*Symbol) {
	sep := lastSeparator(ns)
	if sep < 0 {
		for _, root := range idx.fqn.at(ns) {
			if !idx.bundled(root) {
				out = append(out, root)
			}
		}
		return out
	}
	for _, owner := range idx.workspaceOwners(lookup, ns[:sep]) {
		for _, sym := range lookup.read(owner, ns[sep+len("::"):]) {
			if !slices.Contains(out, sym) {
				out = append(out, sym)
			}
		}
	}
	return out
}

// LookupLibrary returns the library's elements under fqn, whatever a workspace namespace of the same
// name declares or imports there; where no library declares one it is LookupQualified.
func (idx *Index) LookupLibrary(fqn string) []*Symbol {
	var library []*Symbol
	for _, sym := range idx.LookupQualifiedFrom(fqn, "") {
		if idx.inLibrary(sym) {
			library = append(library, sym)
		}
	}
	if len(library) != 0 {
		return library
	}
	return idx.LookupQualified(fqn)
}

// LookupReported returns the elements an element's reported qualified name names: what the
// name reads as, and the library's under a workspace namespace of its root namespace's name.
func (idx *Index) LookupReported(fqn string) []*Symbol {
	syms := slices.Clone(idx.LookupQualified(fqn))
	for _, sym := range idx.LookupLibrary(fqn) {
		if !slices.Contains(syms, sym) {
			syms = append(syms, sym)
		}
	}
	return syms
}

// replacedByWorkspace returns what fqn names at or below the workspace's declarations of its root
// namespace, when they replace a library's: nothing where they bring none.
func (idx *Index) replacedByWorkspace(fqn string, syms []*Symbol) ([]*Symbol, bool) {
	if !idx.replacesLibrary(fqn, syms) {
		return nil, false
	}
	lookup := idx.nameLookup()
	if lookup == nil && strings.Contains(fqn, "::") {
		return nil, false
	}
	read := idx.workspaceOwners(lookup, fqn)
	// What a loaded document declares in fqn's namespace stays, under either of its names: a
	// private member, a name holding `::`. What an import brings there does not.
	ns := fqn[:max(lastSeparator(fqn), 0)]
	for _, sym := range syms {
		declared := idx.declaredAt.at(sym)
		if !idx.bundled(sym) && declared[:max(lastSeparator(declared), 0)] == ns && !slices.Contains(read, sym) {
			read = append(read, sym)
		}
	}
	return read, true
}

// pastUnfollowedImportByNameLookup returns what name lookup reads fqn as, when its namespace reaches a recursive
// import, an inherited target or a named import that may bring the name: the index registers nothing they bring.
func (idx *Index) pastUnfollowedImportByNameLookup(fqn string) ([]*Symbol, bool) {
	sep := lastSeparator(fqn)
	if sep < 0 {
		return nil, false
	}
	ns, name := fqn[:sep], fqn[sep+len("::"):]
	if !idx.ReachesRecursiveImport(ns) && !idx.namedByImport(ns, name) && !idx.ReachesInheritedTarget(ns) {
		return nil, false
	}
	return idx.readByNameLookup(ns, name)
}

// namedByImport reports whether the namespace under ns states a named import that may
// bring name, or imports the members of a namespace one reaches: it hides what another import brings.
func (idx *Index) namedByImport(ns, name string) bool {
	return idx.reachesImport(ns, true, map[reached]bool{}, func(imp *ast.Import) bool {
		return imp.Kind == ast.ImportMembership && !imp.IsRecursive && idx.mayName(imp, name)
	})
}

// ImportsNamedImporter reports whether the namespace under fqn imports the members of a
// namespace that states a named import, or of one that reaches such a namespace.
func (idx *Index) ImportsNamedImporter(fqn string) bool {
	return idx.reachesImportBelow(fqn, true, map[reached]bool{{fqn, true}: true}, func(imp *ast.Import) bool {
		return imp.Kind == ast.ImportMembership && !imp.IsRecursive
	})
}

// ReachesRecursiveImport reports whether the namespace under fqn states a recursive
// import, or imports the members of a namespace one reaches.
func (idx *Index) ReachesRecursiveImport(fqn string) bool {
	return idx.reachesImport(fqn, true, map[reached]bool{}, func(imp *ast.Import) bool { return imp.IsRecursive })
}

// reached is a namespace an import walk came to, and whether its private imports counted there.
type reached struct {
	fqn     string
	private bool
}

// visit marks the namespace under fqn as come to; not ok when a walk that counted as much was there.
func visit(seen map[reached]bool, fqn string, private bool) bool {
	if seen[reached{fqn, true}] || seen[reached{fqn, private}] {
		return false
	}
	seen[reached{fqn, private}] = true
	return true
}

// reachesImport reports whether the namespace under fqn, or one whose members it imports,
// states an import may accepts; private tells whether its private imports count.
func (idx *Index) reachesImport(fqn string, private bool, seen map[reached]bool, may func(*ast.Import) bool) bool {
	if !visit(seen, fqn, private) {
		return false
	}
	for _, owner := range idx.fqn.at(fqn) {
		if owner.Scope == nil {
			continue
		}
		for _, imp := range owner.Scope.Imports() {
			if (private || VisibleOutside(imp.Visibility)) && may(imp) {
				return true
			}
		}
	}
	return idx.reachesImportBelow(fqn, private, seen, may)
}

// reachesImportBelow is reachesImport over the namespaces whose members the one under fqn
// imports: every namespace a target left to name lookup may name is one.
func (idx *Index) reachesImportBelow(fqn string, private bool, seen map[reached]bool, may func(*ast.Import) bool) bool {
	resolved := idx.lastTargets.at(fqn)
	var left [][]string
	for i, imp := range resolved {
		if !private && imp.private {
			continue
		}
		if imp.fqn != "" {
			if idx.reachesImport(imp.fqn, imp.all, seen, may) {
				return true
			}
			continue
		}
		if left == nil {
			left = idx.candidates().targets[fqn]
		}
		if len(left) != len(resolved) {
			break // not expanded since its imports changed
		}
		for _, target := range left[i] {
			if idx.reachesImport(target, imp.all, seen, may) {
				return true
			}
		}
	}
	return false
}

// ReachesInheritedTarget reports whether the namespace under fqn imports, itself or
// through the namespaces it imports, a namespace one around the import may inherit.
func (idx *Index) ReachesInheritedTarget(fqn string) bool {
	return idx.reachesInheritedTarget(fqn, true, map[reached]bool{})
}

// reachesInheritedTarget reports whether the namespace under fqn states a wildcard import
// whose target a namespace around it may inherit, or imports the members of a namespace
// one reaches; private tells whether its private imports count.
func (idx *Index) reachesInheritedTarget(fqn string, private bool, seen map[reached]bool) bool {
	if !visit(seen, fqn, private) {
		return false
	}
	stated, resolved := idx.imports(fqn), idx.lastTargets.at(fqn)
	for i, imp := range resolved {
		if !private && imp.private {
			continue
		}
		if imp.fqn != "" {
			if idx.reachesInheritedTarget(imp.fqn, imp.all, seen) {
				return true
			}
			continue
		}
		if i < len(stated) && idx.targetMayBeInherited(fqn, stated[i].target) {
			return true
		}
	}
	return false
}

// targetMayBeInherited reports whether a namespace on the way out from fqn may inherit
// the first segment of target before one that owns it is reached.
func (idx *Index) targetMayBeInherited(fqn, target string) bool {
	first, _, _ := strings.Cut(target, "::")
	for prefix := fqn; prefix != ""; {
		if idx.declaresUnder(prefix + "::" + first) {
			return false
		}
		if idx.mayInherit(prefix) {
			return true
		}
		i := lastSeparator(prefix)
		if i < 0 {
			break
		}
		prefix = prefix[:i]
	}
	return false
}

// readByNameLookup returns what the registered name lookup reads name as below each
// element registered under ns; not ok when none is registered.
func (idx *Index) readByNameLookup(ns, name string) (out []*Symbol, ok bool) {
	lookup := idx.nameLookup()
	if lookup == nil {
		return nil, false
	}
	for _, owner := range idx.LookupQualified(ns) {
		for _, sym := range lookup.read(owner, name) {
			if !slices.Contains(out, sym) {
				out = append(out, sym)
			}
		}
	}
	return out, true
}

// sharedNameLookup is one name lookup the readers of an index generation share.
type sharedNameLookup struct {
	mu     sync.Mutex
	lookup NameLookup
}

func (s *sharedNameLookup) read(ns *Symbol, name string) []*Symbol {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookup(ns, name)
}

// nameLookup returns the registered name lookup over the index as it stands, made
// once per generation over a view that answers with registered names only.
func (idx *Index) nameLookup() *sharedNameLookup {
	if nameLookupOver == nil {
		return nil
	}
	generation := idx.generation.get()
	idx.members.mu.Lock()
	defer idx.members.mu.Unlock()
	idx.members.resetLocked(generation)
	if idx.members.lookup == nil {
		view := *idx
		view.registeredOnly, view.reads = true, nil
		idx.members.lookup = &sharedNameLookup{lookup: nameLookupOver(&view)}
	}
	return idx.members.lookup
}

// NamesLeftToLookup lists the names below the namespace fqn that the index holds
// candidates for: only name lookup tells which element each names, if any.
func (idx *Index) NamesLeftToLookup(fqn string) []string {
	return slices.Clone(idx.candidates().under[fqn])
}

// candidates returns the candidate names of the index as it stands, built once per
// generation.
func (idx *Index) candidates() *candidateNames {
	generation := idx.generation.get()
	idx.members.mu.RLock()
	held := idx.members.candidates
	current := idx.members.generation == generation
	idx.members.mu.RUnlock()
	if current && held != nil {
		return held
	}
	built := idx.buildCandidates()
	idx.members.mu.Lock()
	if idx.generation.get() == generation {
		idx.members.resetLocked(generation)
		idx.members.candidates = built
	}
	idx.members.mu.Unlock()
	return built
}

// buildCandidates derives the candidate names: the members of every namespace an
// unresolved import's target may name, then what a resolved import of a namespace
// holding some carries onward, until nothing is added.
func (idx *Index) buildCandidates() *candidateNames {
	names := &candidateNames{byName: map[string][]candidateName{}, under: map[string][]string{}, targets: map[string][][]string{}}
	importers := idx.wildcardMeta.keys()
	sort.Strings(importers)
	left := slices.ContainsFunc(importers, func(importer string) bool {
		return slices.ContainsFunc(idx.lastTargets.at(importer), func(imp resolvedImport) bool { return imp.fqn == "" })
	})
	if !left {
		return names
	}
	look := &targetLookup{leaving: map[string]bool{}}
	for widened := true; widened; {
		widened = false
		for _, importer := range importers {
			widened = idx.widenCandidates(names, importer, look) || widened
		}
	}
	return names
}

// widenCandidates adds below importer the candidate names its imports bring as names
// stands, and reports whether it added any.
func (idx *Index) widenCandidates(names *candidateNames, importer string, look *targetLookup) bool {
	stated, resolved := idx.imports(importer), idx.lastTargets.at(importer)
	if len(resolved) != len(stated) {
		return false // not expanded since its imports changed
	}
	// Beside an import a filter decides, the namespace's other unresolved imports
	// are read the same way: the index left them for what that one may bring.
	decided := len(names.under[importer]) != 0 || idx.recursiveImportDecided(names, importer, look)
	targets := make([][]string, len(stated))
	for i, imp := range stated {
		if resolved[i].fqn == "" {
			var conditional bool
			targets[i], conditional = idx.candidateTargets(names, importer, imp.target, look)
			decided = decided || conditional
		}
	}
	names.targets[importer] = targets
	widened := false
	for i, imp := range stated {
		switch {
		case resolved[i].fqn != "":
			widened = idx.carryCandidates(names, importer, resolved[i].fqn, imp) || widened
		case decided:
			widened = idx.bringCandidates(names, importer, targets[i], imp) || widened
		}
	}
	return widened
}

// bringCandidates records below importer what an unresolved import may bring from the
// namespaces it may name: their members, and the candidate names held below them.
func (idx *Index) bringCandidates(names *candidateNames, importer string, targets []string, imp statedImport) bool {
	widened := false
	for _, target := range targets {
		if target == importer {
			continue
		}
		for _, child := range idx.importedChildren(target, imp.all) {
			widened = idx.addCandidate(names, importer, child, imp.private) || widened
		}
		widened = idx.carryCandidates(names, importer, target, imp) || widened
	}
	return widened
}

// recursiveImportDecided reports whether a filter decides the target of a recursive
// import the namespace under fqn states, which leaves its wildcard imports to name lookup.
func (idx *Index) recursiveImportDecided(names *candidateNames, fqn string, look *targetLookup) bool {
	reexported := idx.reexported.at(fqn)
	for _, sym := range idx.fqn.at(fqn) {
		if sym.Scope == nil || reexported.has(sym) {
			continue
		}
		for _, imp := range sym.Scope.Imports() {
			if !imp.IsRecursive || imp.Kind != ast.ImportMembership || imp.Imported == nil || len(imp.Imported.Parts) == 0 {
				continue
			}
			if _, conditional := idx.candidateTargets(names, fqn, imp.Imported.Text(), look); conditional {
				return true
			}
		}
	}
	return false
}

// addCandidate records child under the names it bears below importer, unless the
// index registers it there already.
func (idx *Index) addCandidate(names *candidateNames, importer string, child *Symbol, private bool) bool {
	added := false
	name := MemberName(child)
	bears := []string{name}
	if child.HasShortName() && child.ShortName != name {
		bears = append(bears, child.ShortName)
	}
	for _, name := range bears {
		if !slices.Contains(idx.fqn.at(joinFQN(importer, name)), child) {
			added = names.add(importer, name, child, private) || added
		}
	}
	return added
}

// carryCandidates records below importer the candidate names held below target that
// imp takes: the public ones, every one under `import all`.
func (idx *Index) carryCandidates(names *candidateNames, importer, target string, imp statedImport) bool {
	added := false
	for _, name := range names.under[target] {
		for _, held := range names.byName[joinFQN(target, name)] {
			if (imp.all || !held.private) && !slices.Contains(idx.fqn.at(joinFQN(importer, name)), held.sym) {
				added = names.add(importer, name, held.sym, imp.private) || added
			}
		}
	}
	return added
}

// candidateTargets lists every namespace path may name from the namespace under fqn:
// at each namespace on the way out what binds the first segment there, what a filter
// may or may not let through included, up to the first that binds it whatever a
// filter says. conditional reports that a filter decides among them.
func (idx *Index) candidateTargets(names *candidateNames, fqn, path string, look *targetLookup) (targets []string, conditional bool) {
	name, rest, more := strings.Cut(path, "::")
	for prefix := fqn; ; prefix = prefix[:max(lastSeparator(prefix), 0)] {
		at, settled, decided := idx.candidatesAt(names, prefix, name, true, look)
		targets, conditional = union(targets, at), conditional || decided
		if settled || prefix == "" {
			break
		}
	}
	for more {
		name, rest, more = strings.Cut(rest, "::")
		var below []string
		for _, target := range targets {
			at, _, decided := idx.candidatesAt(names, target, name, false, look)
			below, conditional = union(below, at), conditional || decided
		}
		targets = below
	}
	return targets, conditional
}

// candidatesAt lists what name may name in the namespace under fqn: settled when it
// names one element there whatever a filter says, decided when a filter has a say.
func (idx *Index) candidatesAt(names *candidateNames, fqn, name string, inside bool, look *targetLookup) (at []string, settled, decided bool) {
	members, filtered, known := idx.membersUnlessFiltered(fqn, name, inside, nil, look)
	if known {
		at = union(members, filtered)
	}
	var held []*Symbol
	for _, candidate := range names.byName[joinFQN(fqn, name)] {
		if inside || !candidate.private {
			held = append(held, candidate.sym)
		}
	}
	at = union(at, idx.declaredFQNs(held))
	decided = len(filtered) != 0 || len(names.under[fqn]) != 0
	return at, known && len(members) == 1 && !decided, decided
}

// declaredFQNs lists the names syms were declared under.
func (idx *Index) declaredFQNs(syms []*Symbol) []string {
	var out []string
	for _, sym := range syms {
		if declared, ok := idx.declaredAt.get(sym); ok {
			out = union(out, []string{declared})
		}
	}
	return out
}

// importedInto reports whether name lookup reads name below namespace as sym,
// which an import of namespace brings there when sym is not its own member.
func (idx *Index) importedInto(namespace *Symbol, name string, sym *Symbol) bool {
	if idx.registeredOnly {
		return false
	}
	lookup := idx.nameLookup()
	return lookup != nil && slices.Contains(lookup.read(namespace, name), sym)
}

// rootReplaced reports whether the root namespace of fqn is one a library declares and a
// loaded document declares too, whose declaration then replaces the library's.
func (idx *Index) rootReplaced(fqn string) bool {
	root, _, _ := strings.Cut(fqn, fqnSeparator)
	syms := idx.fqn.at(root)
	return slices.ContainsFunc(syms, idx.bundled) &&
		slices.ContainsFunc(syms, func(sym *Symbol) bool { return !idx.bundled(sym) })
}

// ShadowsLibrary reports whether a loaded root replaces a bundled root.
func (idx *Index) ShadowsLibrary() bool {
	if idx.base == nil {
		return false
	}
	for fqn := range idx.fqn.own {
		if !strings.Contains(fqn, fqnSeparator) && idx.rootReplaced(fqn) {
			return true
		}
	}
	for doc := range idx.base.libraryDocs.own {
		if idx.docRoots.owns(doc) || idx.docRoots.dead[doc] || idx.libraryDocs.owns(doc) || idx.libraryDocs.dead[doc] {
			return true
		}
	}
	return false
}

// loadedDocument reports whether doc is a loaded document, a library's stand-in included.
func (idx *Index) loadedDocument(doc string) bool {
	return !idx.IsLibraryDocument(doc) || idx.LibraryDocumentOf(doc).StandIn
}

// loadedClaim reports whether a loaded document's import brought sym to fqn.
func (idx *Index) loadedClaim(fqn string, sym *Symbol) bool {
	for doc := range idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym}) {
		if idx.loadedDocument(doc) {
			return true
		}
	}
	return false
}

// withoutReplaced drops from the members of prefix those only a library declares or brings
// there, when a loaded declaration replaces the library's of prefix's root namespace.
func (idx *Index) withoutReplaced(prefix string, children []*Symbol, all bool) []*Symbol {
	if !idx.rootReplaced(prefix) {
		return children
	}
	return slices.DeleteFunc(slices.Clone(children), func(child *Symbol) bool {
		if idx.DeclaredIn(prefix, child) {
			return !idx.loadedDocument(child.DocName)
		}
		for _, name := range []string{MemberName(child), child.ShortName} {
			for doc, claim := range idx.reexportDocs.at(reexportKey{fqn: joinFQN(prefix, name), sym: child}) {
				if name != "" && idx.loadedDocument(doc) && (all || claim.public) {
					return false
				}
			}
		}
		return true
	})
}

// markReplaced notes that a loaded declaration of a root namespace a library declares too
// came or went under fqn: what an import reads at or below that root changed with it.
func (idx *Index) markReplaced(fqn string, sym *Symbol) {
	if strings.Contains(fqn, fqnSeparator) || idx.bundled(sym) || !slices.ContainsFunc(idx.fqn.at(fqn), idx.inLibrary) {
		return
	}
	change := idx.dirtyNS[fqn]
	change.replaced = true
	idx.dirtyNS[fqn] = change
}

// hiddenAt is the members under fqn that only private imports brought there. Below a root namespace a
// loaded declaration replaces the library's of, the loaded documents' imports alone decide it.
func (idx *Index) hiddenAt(fqn string) symbolSet {
	hidden := idx.hidden.at(fqn)
	if !strings.Contains(fqn, fqnSeparator) || !idx.rootReplaced(fqn) {
		return hidden
	}
	for _, sym := range idx.reexported.at(fqn) {
		if !hidden.has(sym) && !idx.loadedClaimPublic(fqn, sym) {
			hidden = append(slices.Clip(hidden), sym)
		}
	}
	return hidden
}

// loadedClaimPublic reports whether a loaded document's public import brought sym to fqn.
func (idx *Index) loadedClaimPublic(fqn string, sym *Symbol) bool {
	for doc, claim := range idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym}) {
		if claim.public && idx.loadedDocument(doc) {
			return true
		}
	}
	return false
}
