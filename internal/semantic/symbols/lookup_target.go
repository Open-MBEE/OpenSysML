package symbols

import (
	"math/bits"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// targetLookup is one reading of what the imports left to name lookup may bring.
type targetLookup struct {
	// leaving memoizes leavesToLookup.
	leaving map[string]bool
	// pending holds, with its place in frames, what is being resolved: it brings
	// nothing to its own resolution (KerML 8.2.3.5.4).
	pending map[namedIn]int
	frames  []int
	serial  int
	// passed marks the pending frames, by depth, the current one passed over.
	passed uint64
	// targets keeps what lookupTargets answered, so a lattice of named imports is
	// read once per name.
	targets map[namedIn]lookedUp
	// spare holds the emptied sets of finished walks, for the next ones.
	spare []map[string]bool
	// stated memoizes statedNames, and imports the imports stated through a namespace:
	// neither moves with a re-export, so the readings of one expansion share them.
	stated  map[statedAt]*statedNames
	imports map[string][]statedImport
	// binds memoizes mayBind, renames whether a recursive import is of a renamed
	// namespace, and left what leftBy answered with nothing pending passed over.
	binds   map[bindingOf]bool
	renames map[*statedNames]bool
	left    map[namedIn]bool
	// members memoizes membersUnlessFiltered on the same condition.
	members map[memberOf]membersRead
	// surfaces memoizes surfaces, and distinct distinctImports.
	surfaces map[namedIn]bool
	distinct map[string][]distinctImport
	// resolved memoizes readTargets.
	resolved map[string][]readTarget
	// reads holds what the reading read of the index, when an importer keeps it across its imports.
	reads *lookReads
}

// memberOf is a name read in the namespace under fqn, from inside it or through an import.
type memberOf struct {
	fqn, name string
	inside    bool
}

// membersRead is one answer of membersUnlessFiltered.
type membersRead struct {
	members, filtered []string
	known             bool
}

// bindingOf is a name that the imports of stated may bind.
type bindingOf struct {
	stated *statedNames
	name   string
}

// statedAt is the namespace under fqn, read from inside it or from outside.
type statedAt struct {
	fqn    string
	inside bool
}

// unseen returns an empty set for a lookupWalk to mark the namespaces it saw in.
func (look *targetLookup) unseen() map[string]bool {
	if n := len(look.spare); n != 0 {
		seen := look.spare[n-1]
		look.spare = look.spare[:n-1]
		return seen
	}
	return map[string]bool{}
}

// recycle takes back the set of a walk that is over.
func (look *targetLookup) recycle(seen map[string]bool) {
	clear(seen)
	look.spare = append(look.spare, seen)
}

// forgetImporter drops the answers that hold only for the importer whose imports
// were being resolved: what brings nothing to its own resolution differs for the next.
func (look *targetLookup) forgetImporter() {
	clear(look.targets)
	clear(look.members)
}

// lookedUp is one answer of lookupTargets: it holds while the innermost frame it
// passed over, if any, is still pending.
type lookedUp struct {
	targets []string
	known   bool
	passed  uint64
	frame   int
}

// holds reports whether the answer still holds in look.
func (kept lookedUp) holds(look *targetLookup) bool {
	below := bits.Len64(kept.passed)
	return below == 0 || (below <= len(look.frames) && look.frames[below-1] == kept.frame)
}

// How enter found what it was asked to make pending.
const (
	entered = iota
	alreadyPending
	tooDeep
)

// lookupDepth bounds the frames of one reading: passed marks one bit for each.
const lookupDepth = 64

// enter makes key pending. Already pending, the caller passes over it; leave reports
// the outer frames passed over meanwhile, with the innermost of them.
func (look *targetLookup) enter(key namedIn) (leave func() (passed uint64, frame int), found int) {
	if look.passes(key) {
		return nil, alreadyPending
	}
	if len(look.frames) == lookupDepth {
		// What is cut short here holds only while the innermost frame is pending.
		look.passed |= 1 << (lookupDepth - 1)
		return nil, tooDeep
	}
	if look.pending == nil {
		look.pending, look.targets = map[namedIn]int{}, map[namedIn]lookedUp{}
	}
	look.serial++
	look.frames = append(look.frames, look.serial)
	depth, outer := len(look.frames), look.passed
	look.pending[key], look.passed = depth, 0
	return func() (passed uint64, frame int) {
		delete(look.pending, key)
		look.frames = look.frames[:depth-1]
		passed = look.passed & (1<<(depth-1) - 1)
		look.passed = outer | passed
		if passed != 0 {
			frame = look.frames[bits.Len64(passed)-1]
		}
		return passed, frame
	}, entered
}

// passes reports whether key is pending, passing over it.
func (look *targetLookup) passes(key namedIn) bool {
	at, pending := look.pending[key]
	if pending {
		look.passed |= 1 << (at - 1)
	}
	return pending
}

// The statements a targetLookup reads a qualified name of.
const (
	ofWildcardImport  = ""
	ofNamedImport     = "import "
	ofRecursiveImport = "import all below "
	ofAlias           = "alias "
	ofMember          = "member "
)

// leftBrings reports whether a wildcard import the namespace under fqn leaves to
// name lookup may bring a member called name: it may, or the index cannot tell.
func (idx *Index) leftBrings(fqn, name string, look *targetLookup) bool {
	if !idx.leavesToLookup(fqn, look) {
		return false
	}
	for _, imp := range idx.distinctImports(fqn, look) {
		if !idx.surfacesBeside(fqn, imp.target, name, look) || !idx.leftBy(fqn, imp.target, look) {
			continue
		}
		targets, known := idx.lookupTargets(fqn, imp.target, ofWildcardImport, false, nil, look)
		if !known {
			return true
		}
		for _, target := range targets {
			if members, known := idx.membersByLookup(target, name, false, nil, look); !known || len(members) != 0 {
				return true
			}
		}
	}
	return false
}

// boundBeside resolves name, the first segment of the wildcard import of target stated
// under importer, in the namespace under fqn on its way out, as name lookup reads it
// there: to the one namespace bearing it. Not found when none does or several hide
// each other (KerML 7.2.5.4), not known when the index cannot tell.
func (idx *Index) boundBeside(importer, target, fqn, name string, look *targetLookup) (bound string, found, known bool) {
	// The import is pending while its first segment resolves.
	leave, entry := look.enter(namedIn{importer, ofWildcardImport + target})
	if entry != entered {
		return "", false, false
	}
	defer leave()
	members, known := idx.membersByLookup(fqn, name, true, nil, look)
	if !known || len(members) != 1 {
		return "", false, known
	}
	return members[0], true, true
}

// surfacesBeside reports whether name lookup, resolving another import's target, reads
// name through the import of target stated under fqn (the resolver's importPrefixAvailable).
//
// It does when the target's first segment is name itself, is declared on the way out
// or names a top-level element; not when only an import binds it, or an alias beside it.
func (idx *Index) surfacesBeside(fqn, target, name string, look *targetLookup) bool {
	first, _, _ := strings.Cut(target, "::")
	if first == name {
		return true
	}
	at := namedIn{fqn, first}
	surfaces, ok := look.surfaces[at]
	if !ok {
		surfaces = idx.surfaces(fqn, first)
		if look.surfaces == nil {
			look.surfaces = map[namedIn]bool{}
		}
		look.surfaces[at] = surfaces
	}
	return surfaces
}

// surfaces reports whether first, the first segment of an import stated under fqn, is
// declared on the way out or names a top-level element (see surfacesBeside).
func (idx *Index) surfaces(fqn, first string) bool {
	for prefix := fqn; prefix != ""; prefix = prefix[:max(lastSeparator(prefix), 0)] {
		key := prefix + "::" + first
		idx.readName(key)
		reexported := idx.reexported.at(key)
		for _, sym := range idx.fqn.at(key) {
			if !reexported.has(sym) {
				return sym.Kind != SymbolAlias || prefix != fqn
			}
		}
	}
	idx.readName(first)
	return len(idx.fqn.at(first)) != 0
}

// lookupTargets lists every namespace path may name from the namespace under fqn, as
// name lookup reads it through named imports and aliases; not known when the index cannot tell.
func (idx *Index) lookupTargets(fqn, path, of string, global bool, pending *ast.Import, look *targetLookup) (targets []string, known bool) {
	reading := namedIn{fqn, of + path}
	// A path qualified from the root is another reading than the same path sought from fqn.
	kept := reading
	if global {
		kept.name = of + "$::" + path
	}
	if answer, ok := look.targets[kept]; ok && answer.holds(look) {
		look.passed |= answer.passed
		return answer.targets, answer.known
	}
	leave, found := look.enter(reading)
	if found != entered {
		return nil, false
	}
	defer func() {
		passed, frame := leave()
		look.targets[kept] = lookedUp{targets, known, passed, frame}
	}()

	// A path qualified from the root (`$::`) is sought there alone.
	if global {
		fqn = ""
	}
	name, rest, more := strings.Cut(path, "::")
	// filtered is the one element a filtered import may bring on the way out: the name
	// is known all the same when it is what is found further out without that import.
	filtered := ""
	for prefix := fqn; ; prefix = prefix[:max(lastSeparator(prefix), 0)] {
		members, maybe, known := idx.membersUnlessFiltered(prefix, name, true, pending, look)
		if !known {
			return nil, false
		}
		if len(maybe) != 0 {
			if len(members) != 0 || len(maybe) != 1 || (filtered != "" && filtered != maybe[0]) {
				return nil, false
			}
			filtered = maybe[0]
		}
		targets = union(targets, members)
		// Members that hide each other bind nothing, and the name is sought further out.
		if len(members) == 1 || prefix == "" {
			break
		}
	}
	if filtered != "" && (len(targets) != 1 || targets[0] != filtered) {
		return nil, false
	}
	for more {
		name, rest, more = strings.Cut(rest, "::")
		var below []string
		for _, target := range targets {
			members, known := idx.membersByLookup(target, name, false, nil, look)
			if !known {
				return nil, false
			}
			below = union(below, members)
		}
		targets = below
	}
	return targets, true
}

// membersByLookup lists what name names in the namespace under fqn, seen from inside it
// or through an import of it: its member, else the one element its imports bring under
// name, none when they bring several, which hide each other whatever their visibility.
// Not known when the index cannot tell.
func (idx *Index) membersByLookup(fqn, name string, inside bool, pending *ast.Import, look *targetLookup) (members []string, known bool) {
	members, filtered, known := idx.membersUnlessFiltered(fqn, name, inside, pending, look)
	return members, known && len(filtered) == 0
}

// membersUnlessFiltered is membersByLookup with every filtered import bringing nothing,
// beside the elements those imports would bring that then decide what name names:
// whether one satisfies its filter is the semantic model's to answer.
func (idx *Index) membersUnlessFiltered(fqn, name string, inside bool, pending *ast.Import, look *targetLookup) (members, filtered []string, known bool) {
	if pending != nil {
		return idx.seekMembers(fqn, name, inside, pending, look)
	}
	at := memberOf{fqn, name, inside}
	if kept, ok := look.members[at]; ok {
		return kept.members, kept.filtered, kept.known
	}
	outer := look.passed
	look.passed = 0
	members, filtered, known = idx.seekMembers(fqn, name, inside, nil, look)
	// An answer that passed over what is pending holds only while it is.
	if look.passed == 0 {
		if look.members == nil {
			look.members = map[memberOf]membersRead{}
		}
		look.members[at] = membersRead{members, filtered, known}
	}
	look.passed |= outer
	return members, filtered, known
}

// seekMembers answers membersUnlessFiltered against the index as it stands.
func (idx *Index) seekMembers(fqn, name string, inside bool, pending *ast.Import, look *targetLookup) (members, filtered []string, known bool) {
	key := name
	if fqn != "" {
		key = fqn + "::" + name
	}
	idx.readName(fqn)
	idx.readName(key)
	if idx.declaresUnder(key) {
		if !inside && !idx.namedFromOutside(key) {
			return nil, nil, true
		}
		member, ok := idx.wildcardTargetAt(key)
		return []string{member}, nil, ok
	}
	b, aliased, known := idx.boundByLookup(fqn, key, name, inside, pending, look)
	if !known {
		return nil, nil, false
	}
	// An alias is a member, named before anything an import brings.
	if !aliased && !idx.addWildcardMembers(&b, fqn, name, inside, look) {
		return nil, nil, false
	}
	if len(b.members) > 1 {
		return nil, nil, true // they hide each other, whatever a filtered import adds
	}
	b.filtered = slices.DeleteFunc(b.filtered, func(member string) bool { return slices.Contains(b.members, member) })
	switch {
	case len(b.members) == 1 && !b.visible && b.seen:
		return nil, nil, false // a filtered import alone would make the name visible
	case len(b.members) == 1 && !b.visible, len(b.members) == 0 && !b.seen:
		return nil, nil, true
	}
	return b.members, b.filtered, true
}

// nameBindings is what the imports of a namespace bind a name to: visible when the reader sees one binding it.
// What an import brings past a filter is apart (filtered, seen): whether it satisfies one is the model's to answer.
type nameBindings struct {
	members, filtered []string
	visible, seen     bool
}

// add records what an import brought, gated by a filter or not, reaching the reader or not.
func (b *nameBindings) add(brought []string, gated, reaches bool) {
	switch {
	case len(brought) == 0:
	case gated:
		b.filtered, b.seen = union(b.filtered, brought), b.seen || reaches
	default:
		b.members, b.visible = union(b.members, brought), b.visible || reaches
	}
}

// addWildcardMembers adds what the wildcard imports of the namespace under fqn bring under name: the members of
// the targets the index resolved, then of the ones left to name lookup. False when the index cannot tell.
func (idx *Index) addWildcardMembers(b *nameBindings, fqn, name string, inside bool, look *targetLookup) bool {
	leave, found := look.enter(namedIn{fqn, ofMember + name})
	if found == tooDeep {
		return false
	}
	if found != entered {
		return true
	}
	defer leave()
	for _, imp := range idx.distinctImports(fqn, look) {
		if look.passes(namedIn{fqn, ofWildcardImport + imp.target}) || !idx.surfacesBeside(fqn, imp.target, name, look) {
			continue
		}
		targets, known := idx.wildcardImportTargets(fqn, imp, look)
		if !known {
			return false
		}
		for _, target := range targets {
			brought, known := idx.membersByLookup(target, name, false, nil, look)
			if !known {
				return false
			}
			b.add(brought, imp.gated, inside || !imp.private)
		}
	}
	return true
}

// wildcardImportTargets lists the namespaces a wildcard import stated through the
// namespace under fqn names: the one the index resolved, else those name lookup reads.
func (idx *Index) wildcardImportTargets(fqn string, imp distinctImport, look *targetLookup) (targets []string, known bool) {
	if imp.resolved != "" && !idx.leftBy(fqn, imp.target, look) {
		return []string{imp.resolved}, true
	}
	return idx.lookupTargets(fqn, imp.target, ofWildcardImport, false, nil, look)
}

// distinctImport is what a member lookup reads of the wildcard imports stated through
// a namespace: the first of those stating one target the same way.
type distinctImport struct {
	target, resolved string
	private, gated   bool
}

// distinctImports lists the wildcard imports stated through the namespace under fqn
// with the targets the index resolved them to, each once: many documents may state one.
func (idx *Index) distinctImports(fqn string, look *targetLookup) []distinctImport {
	if distinct, ok := look.distinct[fqn]; ok {
		return distinct
	}
	var distinct []distinctImport
	listed := map[distinctImport]bool{}
	resolved := idx.lastTargets.at(fqn)
	for i, imp := range idx.importsIn(fqn, look) {
		one := distinctImport{target: imp.target, private: imp.private, gated: idx.gated(fqn, imp)}
		if i < len(resolved) {
			one.resolved = resolved[i].fqn
		}
		if !listed[one] {
			listed[one] = true
			distinct = append(distinct, one)
		}
	}
	if look.distinct == nil {
		look.distinct = map[string][]distinctImport{}
	}
	look.distinct[fqn] = distinct
	return distinct
}

// gated reports whether a condition restricts what imp brings into the namespace under
// fqn: its own filter clause, or a `filter` member of that namespace. Whether an element
// satisfies one is the semantic model's to answer.
func (idx *Index) gated(fqn string, imp statedImport) bool {
	return !imp.filter.IsZero() || len(nonZeroFilters(idx.namespaceFiltersGating(fqn, imp.doc))) != 0
}

// boundByLookup lists what the namespace under fqn binds name to by itself: the target
// of the first alias it declares for name (aliased), else those of its named imports
// of name, whatever their visibility; visible when one binding it is seen by the reader.
// What a named import brings past a `filter` member of the namespace is listed apart
// (filtered, seen): whether it satisfies one is the semantic model's to answer.
func (idx *Index) boundByLookup(fqn, key, name string, inside bool, pending *ast.Import, look *targetLookup) (b nameBindings, aliased, known bool) {
	if bound, visible, aliased, known := idx.aliasedByLookup(fqn, key, inside, look); aliased {
		return nameBindings{members: bound, visible: visible}, true, known
	}
	if !idx.mayBind(idx.statedNames(fqn, true, look), name, look) {
		return nameBindings{}, false, true
	}
	reexported := idx.reexported.at(fqn)
	for _, sym := range idx.fqn.at(fqn) {
		if sym.Scope == nil || reexported.has(sym) {
			continue
		}
		gated := len(nonZeroFilters(idx.namespaceFiltersGating(fqn, sym.DocName))) != 0
		for _, imp := range sym.Scope.Imports() {
			if imp == pending || !idx.mayName(imp, name) {
				continue
			}
			bears, known := idx.importBears(fqn, name, imp, look)
			if !known {
				return nameBindings{}, false, false
			}
			b.add(bears, gated, inside || VisibleOutside(imp.Visibility))
		}
	}
	return b, false, true
}

// aliasedByLookup answers the target of the first alias the namespace under fqn
// declares under key, when it declares one (aliased); visible when the reader sees it.
func (idx *Index) aliasedByLookup(fqn, key string, inside bool, look *targetLookup) (bound []string, visible, aliased, known bool) {
	reexported := idx.reexported.at(key)
	for _, sym := range idx.fqn.at(key) {
		if sym.Kind != SymbolAlias || reexported.has(sym) {
			continue
		}
		if !inside && !VisibleOutside(sym.Visibility) {
			return nil, false, true, true
		}
		if sym.Recorded() {
			if sym.Facts.Alias.IsZero() {
				return nil, false, true, false
			}
			return []string{sym.Facts.Alias.FQN}, true, true, true
		}
		al, ok := sym.Decl.(*ast.Alias)
		if !ok || al.For == nil {
			return nil, false, true, false
		}
		bound, known = idx.lookupTargets(fqn, al.For.Text(), ofAlias, al.For.Global, nil, look)
		return bound, true, true, known
	}
	return nil, false, false, true
}

// importBears lists what the named or recursive import imp, stated through the
// namespace under fqn, binds name to; nothing while the import is being passed over.
func (idx *Index) importBears(fqn, name string, imp *ast.Import, look *targetLookup) (bears []string, known bool) {
	of := ofNamedImport
	if imp.Kind != ast.ImportMembership {
		of = ofRecursiveImport
	}
	if look.passes(namedIn{fqn, of + imp.Imported.Text()}) {
		return nil, true
	}
	targets, known := idx.lookupTargets(fqn, imp.Imported.Text(), of, imp.Imported.Global, imp, look)
	if !known {
		return nil, false
	}
	// An import written under name binds it whatever its target is called: an alias.
	written := imp.Imported.Parts[len(imp.Imported.Parts)-1].Text == name
	for _, target := range targets {
		if imp.Kind == ast.ImportMembership && (written || idx.bears(target, name)) {
			bears = union(bears, []string{target})
		}
		if imp.IsRecursive {
			below, known := idx.namedBelow(target, name)
			if !known {
				return nil, false
			}
			bears = union(bears, below)
		}
	}
	return bears, true
}

// mayName reports whether imp may bind name by itself: a named import of an element
// called name by its name or short name, or a recursive import that may reach one.
func (idx *Index) mayName(imp *ast.Import, name string) bool {
	if imp.Imported == nil || len(imp.Imported.Parts) == 0 {
		return false
	}
	last := imp.Imported.Parts[len(imp.Imported.Parts)-1].Text
	if imp.IsRecursive {
		return idx.namedUnder(last, name)
	}
	if imp.Kind != ast.ImportMembership {
		return false
	}
	return last == name || idx.namedBoth(last, name)
}

// namedUnder reports whether an element registered under name may lie below one a
// path ending in last names: below a namespace called last, or last is an alias or a short name.
func (idx *Index) namedUnder(last, name string) bool {
	if idx.renamed(last) {
		return true
	}
	idx.readSegment(name)
	return idx.anySegmentName(name, func(member string) bool {
		return strings.HasPrefix(member, last+"::") || strings.Contains(member, "::"+last+"::")
	})
}

// renamed reports whether last may name a namespace by another name than its own: it
// is an alias or a short name.
func (idx *Index) renamed(last string) bool {
	idx.readSegmentFor(last, alternateName)
	idx.readName(last)
	renames := func(fqn string) bool {
		return slices.ContainsFunc(idx.fqn.at(fqn), func(sym *Symbol) bool {
			return sym.Kind == SymbolAlias || MemberName(sym) != last
		})
	}
	return idx.anySegmentName(last, renames) || renames(last)
}

// namedBoth reports whether one registered element carries a and b as its name and its
// short name, in either order.
func (idx *Index) namedBoth(a, b string) bool {
	idx.readSegmentFor(b, alternateName)
	key := [2]string{a, b}
	generation := idx.generation.get()
	if v, ok := idx.members.namedBothAt(generation, key); ok {
		return v
	}
	both := func(fqn string) bool {
		for _, sym := range idx.fqn.at(fqn) {
			long := MemberName(sym)
			if short, ok := shortNamed(sym); ok && ((long == a && short == b) || (long == b && short == a)) {
				return true
			}
		}
		return false
	}
	// bySegment omits root-level names.
	v := idx.anySegmentName(b, both) || both(b)
	idx.members.mu.Lock()
	if idx.generation.get() == generation {
		idx.members.resetLocked(generation)
		idx.members.namedBoth[key] = v
	}
	idx.members.mu.Unlock()
	return v
}

// bears reports whether the element declared under fqn is called name, by its name or
// its short name.
func (idx *Index) bears(fqn, name string) bool {
	idx.readName(fqn)
	reexported := idx.reexported.at(fqn)
	for _, sym := range idx.fqn.at(fqn) {
		if reexported.has(sym) {
			continue
		}
		if short, ok := shortNamed(sym); MemberName(sym) == name || (ok && short == name) {
			return true
		}
	}
	return false
}

// namedBelow lists the elements called name in the namespaces below the one under fqn
// that are named from outside them; not known when one of those names is ambiguous.
func (idx *Index) namedBelow(fqn, name string) (below []string, known bool) {
	idx.readSegment(name)
	for _, member := range idx.segmentNames(name) {
		if !strings.HasPrefix(member, fqn+"::") {
			continue
		}
		seen := true
		for key := member; seen && len(key) > len(fqn); key = key[:lastSeparator(key)] {
			idx.readName(key)
			seen = idx.namedFromOutside(key)
		}
		if !seen {
			continue
		}
		element, ok := idx.wildcardTargetAt(member)
		if !ok {
			return nil, false
		}
		below = union(below, []string{element})
	}
	return below, true
}

// union appends to names the ones of more it does not hold.
func union(names, more []string) []string {
	for _, name := range more {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
