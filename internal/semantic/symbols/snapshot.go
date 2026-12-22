package symbols

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast/astcodec"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/pack"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ErrNotSnapshottable reports an index WriteSnapshot cannot serialise: one
// still writable, built over another, or with an expansion pending.
var ErrNotSnapshottable = errors.New("symbols: only a frozen index with no base can be written as a snapshot")

// WriteSnapshot writes the index to w so that ReadSnapshot rebuilds the same
// frozen index: nodes, scopes and symbols are numbered and referenced by number.
func (idx *Index) WriteSnapshot(w *pack.Writer) error {
	if !idx.frozen || idx.base != nil || len(idx.dirtyNS) != 0 {
		return ErrNotSnapshottable
	}
	e := &snapshotEncoder{
		w:      w,
		scopes: make(map[*Scope]uint64),
		syms:   make(map[*Symbol]uint64),
		facts:  make(map[*LibraryFacts]uint64),
	}
	docs := idx.docRoots.keys()
	sort.Strings(docs)
	roots := make([]ast.Node, 0, len(docs))
	for _, doc := range docs {
		root := idx.docRoots.at(doc)
		roots = append(roots, root.node)
		e.collectScope(root)
	}
	idx.collectFromTables(e)

	e.ast = astcodec.NewEncoder(w)
	if err := e.ast.Encode(roots); err != nil {
		return err
	}
	w.Len(len(e.scopeList))
	w.Len(len(e.factList))
	w.Len(len(e.symList))
	e.section(w, e.writeScopes)
	e.section(w, e.writeSymbols)
	e.section(w, func() { e.writeTables(idx, docs) })
	return e.err
}

// section writes what write produces as a section of w.
func (e *snapshotEncoder) section(w *pack.Writer, write func()) {
	w.Section(func(sub *pack.Writer) {
		e.w = sub
		write()
	})
	e.w = w
}

type snapshotEncoder struct {
	w   *pack.Writer
	ast *astcodec.Encoder
	err error

	scopes    map[*Scope]uint64
	scopeList []*Scope
	syms      map[*Symbol]uint64
	symList   []*Symbol
	facts     map[*LibraryFacts]uint64
	factList  []*LibraryFacts
}

// collectScope numbers a scope tree and the symbols it registers.
func (e *snapshotEncoder) collectScope(s *Scope) {
	if s == nil || e.scopes[s] != 0 {
		return
	}
	e.scopes[s] = uint64(len(e.scopeList)) + 1
	e.scopeList = append(e.scopeList, s)
	for _, sym := range s.members {
		e.collectSymbol(sym)
	}
	for _, c := range s.children {
		e.collectScope(c)
	}
}

func (e *snapshotEncoder) collectSymbol(sym *Symbol) {
	if sym == nil || e.syms[sym] != 0 {
		return
	}
	e.syms[sym] = uint64(len(e.symList)) + 1
	e.symList = append(e.symList, sym)
	if sym.Facts != nil && e.facts[sym.Facts] == 0 {
		e.facts[sym.Facts] = uint64(len(e.factList)) + 1
		e.factList = append(e.factList, sym.Facts)
	}
	e.collectScope(sym.Scope)
	e.collectScope(sym.OwnerScope)
}

func (e *snapshotEncoder) collectFilters(filters []ElementFilter) {
	for _, f := range filters {
		e.collectScope(f.Scope)
	}
}

// collectFromTables numbers whatever a table refers to that no scope tree
// reached, so that every reference the tables make can be written.
func (idx *Index) collectFromTables(e *snapshotEncoder) {
	for _, syms := range idx.fqn.own {
		for _, s := range syms {
			e.collectSymbol(s)
		}
	}
	for _, entries := range idx.contributions.own {
		for _, en := range entries {
			e.collectSymbol(en.sym)
		}
	}
	for _, byDoc := range idx.wildcardMeta.own {
		for _, imports := range byDoc {
			for _, imp := range imports {
				e.collectScope(imp.Filter.Scope)
			}
		}
	}
	for _, m := range idx.reexported.own {
		for _, s := range m {
			e.collectSymbol(s)
		}
	}
	for _, m := range idx.hidden.own {
		for _, s := range m {
			e.collectSymbol(s)
		}
	}
	for k, byDoc := range idx.reexportDocs.own {
		e.collectSymbol(k.sym)
		for _, claim := range byDoc {
			for _, route := range claim.routes {
				e.collectFilters(route.filters)
			}
			for _, hop := range claim.hops {
				e.collectFilters(hop.filters)
			}
		}
	}
	for _, m := range idx.docReexports.own {
		for k := range m {
			e.collectSymbol(k.sym)
		}
	}
	for s := range idx.declaredAt.own {
		e.collectSymbol(s)
	}
	for s := range idx.librarySyms.own {
		e.collectSymbol(s)
	}
	for _, byDoc := range idx.nsFilters.own {
		for _, filters := range byDoc {
			e.collectFilters(filters)
		}
	}
	for _, syms := range idx.aboutUsages {
		for _, s := range syms {
			e.collectSymbol(s)
		}
	}
	for s := range idx.positional {
		e.collectSymbol(s)
	}
	for s := range idx.docOfRoot.own {
		e.collectScope(s)
	}
}

func (e *snapshotEncoder) scope(s *Scope) {
	if s == nil {
		e.w.Uint(0)
		return
	}
	id, ok := e.scopes[s]
	if !ok {
		e.fail("scope not collected")
	}
	e.w.Uint(id)
}

func (e *snapshotEncoder) sym(s *Symbol) {
	if s == nil {
		e.w.Uint(0)
		return
	}
	id, ok := e.syms[s]
	if !ok {
		e.fail("symbol not collected")
	}
	e.w.Uint(id)
}

// node writes a reference to an encoded syntax node; nil is 0.
func (e *snapshotEncoder) node(n ast.Node) {
	id, ok := e.ast.ID(n)
	if !ok {
		e.fail(fmt.Sprintf("%T not reached from a document root", n))
	}
	e.w.Uint(id)
}

// decl writes a symbol's declaration: the node, then the form of the ImpliedDecl
// wrapping it plus one, or 0 for a written declaration.
func (e *snapshotEncoder) decl(n ast.Node) {
	if implied, ok := n.(*ImpliedDecl); ok {
		e.node(implied.Of)
		e.w.Int(int64(implied.Form) + 1)
		return
	}
	e.node(n)
	e.w.Int(0)
}

func (e *snapshotEncoder) fail(what string) {
	if e.err == nil {
		e.err = fmt.Errorf("symbols: snapshot: %s", what)
	}
}

func (e *snapshotEncoder) span(s source.Span) {
	e.w.Int(int64(s.Offset))
	e.w.Int(int64(s.Len))
}

func (e *snapshotEncoder) symbols(syms []*Symbol) {
	e.w.Len(len(syms))
	for _, s := range syms {
		e.sym(s)
	}
}

func (e *snapshotEncoder) refs(rs []ElementRef) {
	e.w.Len(len(rs))
	for _, r := range rs {
		e.w.String(r.FQN)
		e.w.Len(len(r.Path))
		for _, at := range r.Path {
			e.w.Int(int64(at))
		}
		e.w.String(r.Doc)
	}
}

func (e *snapshotEncoder) strings(ss []string) {
	e.w.Len(len(ss))
	for _, s := range ss {
		e.w.String(s)
	}
}

func (e *snapshotEncoder) writeScopes() {
	for _, s := range e.scopeList {
		e.scope(s.parent)
		e.sym(s.owner)
		e.decl(s.node)
		e.w.Bool(s.bodyLocal)
		e.w.String(s.docName)
		e.strings(s.names)
		e.symbols(s.syms)
		e.symbols(s.members)
		e.symbols(s.anonymousMembers)
		e.w.Len(len(s.children))
		for _, c := range s.children {
			e.scope(c)
		}
	}
}

func (e *snapshotEncoder) writeSymbols() {
	for _, f := range e.factList {
		e.writeFacts(f)
	}
	for _, s := range e.symList {
		e.w.String(s.Name)
		e.w.Int(int64(s.Kind))
		e.decl(s.Decl)
		e.w.Int(int64(s.Visibility))
		e.span(s.DeclSpan)
		e.span(s.NameSpan)
		e.scope(s.Scope)
		e.scope(s.OwnerScope)
		e.w.Len(len(s.LeadingTrivia))
		for _, t := range s.LeadingTrivia {
			e.w.Int(int64(t.Kind))
			e.span(t.Span)
		}
		e.w.String(s.DocName)
		if s.Facts == nil {
			e.w.Uint(0)
		} else {
			e.w.Uint(e.facts[s.Facts])
		}
		e.w.String(s.ShortName)
		e.w.Uint(uint64(s.EmptyNames))
		e.w.Uint(uint64(s.Naming))
		e.node(s.NamingTarget)
	}
}

// writeFacts writes one LibraryFacts. A nil Supers differs from an empty one
// (see LibraryFacts), so the two are told apart.
func (e *snapshotEncoder) writeFacts(f *LibraryFacts) {
	e.w.Bool(f.Supers != nil)
	e.refs(f.Supers)
	e.refs(f.ImpliedSupers)
	e.w.Bool(f.Unit != nil)
	if f.Unit != nil {
		e.w.Float(f.Unit.ScaleNum)
		e.w.Float(f.Unit.ScaleDen)
		e.w.Len(len(f.Unit.Factors))
		for _, fac := range f.Unit.Factors {
			e.w.String(fac.FQN)
			e.w.Float(fac.Exponent)
		}
		e.w.Bool(f.Unit.Irreducible)
	}
	e.w.Bool(f.Dimension != nil)
	if f.Dimension != nil {
		e.w.Len(len(f.Dimension.Factors))
		for _, fac := range f.Dimension.Factors {
			e.w.String(fac.FQN)
			e.w.Float(fac.Exponent)
		}
	}
	e.w.Bool(f.Abstract)
	e.w.Bool(f.LibraryPackage)
	e.w.Bool(f.RelatedFeatures != nil)
	e.refs(f.RelatedFeatures)
	e.w.Len(len(f.RelatedChains))
	for _, chain := range f.RelatedChains {
		e.refs(chain)
	}
	e.w.Bool(f.EndPaths != nil)
	e.w.Len(len(f.EndPaths))
	for _, path := range f.EndPaths {
		e.refs(path)
	}
	e.refs([]ElementRef{f.MetadataType})
}

func (e *snapshotEncoder) filter(f ElementFilter) {
	e.node(f.Expr)
	e.scope(f.Scope)
	e.span(f.Span)
}

// filters writes a filter list, keeping an empty one apart from none.
func (e *snapshotEncoder) filters(fs []ElementFilter) {
	e.w.Bool(fs != nil)
	e.w.Len(len(fs))
	for _, f := range fs {
		e.filter(f)
	}
}

// sortedSymbols returns the keys of a map in e's numbering order.
func sortedSymbols[V any](e *snapshotEncoder, m map[*Symbol]V) []*Symbol {
	syms := make([]*Symbol, 0, len(m))
	for s := range m {
		syms = append(syms, s)
	}
	sort.Slice(syms, func(i, j int) bool { return e.syms[syms[i]] < e.syms[syms[j]] })
	return syms
}

func (e *snapshotEncoder) sortedReexportKeys(m map[reexportKey]bool) []reexportKey {
	keys := make([]reexportKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	e.sortReexportKeys(keys)
	return keys
}

func (e *snapshotEncoder) sortReexportKeys(keys []reexportKey) {
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].fqn != keys[j].fqn {
			return keys[i].fqn < keys[j].fqn
		}
		return e.syms[keys[i].sym] < e.syms[keys[j].sym]
	})
}

func (e *snapshotEncoder) writeTables(idx *Index, docs []string) {
	// docRoots, docOfRoot
	e.w.Len(len(docs))
	for _, doc := range docs {
		e.w.String(doc)
		e.scope(idx.docRoots.own[doc])
	}
	roots := make([]*Scope, 0, len(idx.docOfRoot.own))
	for s := range idx.docOfRoot.own {
		roots = append(roots, s)
	}
	sort.Slice(roots, func(i, j int) bool { return e.scopes[roots[i]] < e.scopes[roots[j]] })
	e.w.Len(len(roots))
	for _, s := range roots {
		e.scope(s)
		e.w.String(idx.docOfRoot.own[s])
	}

	// docKinds
	keys := slices.Sorted(maps.Keys(idx.docKinds.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.w.Int(int64(idx.docKinds.own[k]))
	}

	// fqn
	keys = slices.Sorted(maps.Keys(idx.fqn.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.symbols(idx.fqn.own[k])
	}

	// contributions
	keys = slices.Sorted(maps.Keys(idx.contributions.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		entries := idx.contributions.own[k]
		e.w.Len(len(entries))
		for _, en := range entries {
			e.w.String(en.fqn)
			e.sym(en.sym)
		}
	}

	// wildcardMeta
	keys = slices.Sorted(maps.Keys(idx.wildcardMeta.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		byDoc := idx.wildcardMeta.own[k]
		docs := slices.Sorted(maps.Keys(byDoc))
		e.w.Len(len(docs))
		for _, doc := range docs {
			e.w.String(doc)
			imports := byDoc[doc]
			e.w.Len(len(imports))
			for _, imp := range imports {
				e.w.String(imp.Target)
				e.w.Bool(imp.Private)
				e.w.Bool(imp.All)
				e.filter(imp.Filter)
			}
		}
	}

	// reexported, hidden
	for _, table := range []*layer[string, symbolSet]{idx.reexported, idx.hidden} {
		keys = slices.Sorted(maps.Keys(table.own))
		e.w.Len(len(keys))
		for _, k := range keys {
			e.w.String(k)
			e.symbols(table.own[k])
		}
	}

	// reexportDocs
	rkeys := make([]reexportKey, 0, len(idx.reexportDocs.own))
	for k := range idx.reexportDocs.own {
		rkeys = append(rkeys, k)
	}
	e.sortReexportKeys(rkeys)
	e.w.Len(len(rkeys))
	for _, k := range rkeys {
		e.w.String(k.fqn)
		e.sym(k.sym)
		byDoc := idx.reexportDocs.own[k]
		docs := slices.Sorted(maps.Keys(byDoc))
		e.w.Len(len(docs))
		for _, doc := range docs {
			e.w.String(doc)
			claim := byDoc[doc]
			e.w.Bool(claim.public)
			e.w.Len(len(claim.routes))
			for _, route := range claim.routes {
				e.w.Bool(route.private)
				e.filters(route.filters)
				e.w.Len(len(route.via))
				for _, ns := range route.via {
					e.w.String(ns)
				}
			}
			e.w.Len(len(claim.hops))
			for _, hop := range claim.hops {
				e.w.String(hop.from)
				e.w.Bool(hop.private)
				e.w.Bool(hop.all)
				e.filters(hop.filters)
			}
		}
	}

	// docReexports
	keys = slices.Sorted(maps.Keys(idx.docReexports.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		rkeys := e.sortedReexportKeys(idx.docReexports.own[k])
		e.w.Len(len(rkeys))
		for _, rk := range rkeys {
			e.w.String(rk.fqn)
			e.sym(rk.sym)
		}
	}

	// declaredAt, librarySyms
	syms := make([]*Symbol, 0, len(idx.declaredAt.own))
	for s := range idx.declaredAt.own {
		syms = append(syms, s)
	}
	sort.Slice(syms, func(i, j int) bool { return e.syms[syms[i]] < e.syms[syms[j]] })
	e.w.Len(len(syms))
	for _, s := range syms {
		e.sym(s)
		e.w.String(idx.declaredAt.own[s])
	}
	syms = sortedSymbols(e, idx.librarySyms.own)
	e.w.Len(len(syms))
	for _, s := range syms {
		e.sym(s)
		e.w.Uint(uint64(idx.librarySyms.own[s]))
	}

	// children
	keys = slices.Sorted(maps.Keys(idx.children.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.strings(idx.children.own[k])
	}

	// bySegment
	idx.settleSegments()
	keys = slices.Sorted(maps.Keys(idx.bySegment.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.strings(idx.bySegment.own[k])
	}

	// lastTargets
	keys = slices.Sorted(maps.Keys(idx.lastTargets.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		targets := idx.lastTargets.own[k]
		e.w.Len(len(targets))
		for _, t := range targets {
			e.w.String(t.doc)
			e.w.String(t.fqn)
			e.w.Bool(t.private)
			e.w.Bool(t.all)
		}
	}

	// libraryDocs
	keys = slices.Sorted(maps.Keys(idx.libraryDocs.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.w.Uint(uint64(idx.libraryDocs.own[k].Tier))
		e.w.String(idx.libraryDocs.own[k].Digest)
	}

	// nsFilters
	keys = slices.Sorted(maps.Keys(idx.nsFilters.own))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		byDoc := idx.nsFilters.own[k]
		docs := slices.Sorted(maps.Keys(byDoc))
		e.w.Len(len(docs))
		for _, doc := range docs {
			e.w.String(doc)
			e.filters(byDoc[doc])
		}
	}

	// aboutUsages
	keys = slices.Sorted(maps.Keys(idx.aboutUsages))
	e.w.Len(len(keys))
	for _, k := range keys {
		e.w.String(k)
		e.symbols(idx.aboutUsages[k])
	}

	// positional
	e.w.Bool(idx.positional != nil)
	if idx.positional != nil {
		named := sortedSymbols(e, idx.positional)
		e.w.Len(len(named))
		for _, sym := range named {
			e.sym(sym)
			e.w.String(idx.positional[sym])
		}
	}
}

// ReadSnapshot rebuilds the frozen index WriteSnapshot wrote to r. Nodes, scopes
// and symbols are allocated up front, then the sections fill them concurrently.
func ReadSnapshot(r *pack.Reader) (*Index, error) {
	d := &snapshotDecoder{ast: astcodec.NewDecoder(r)}
	d.ast.Allocate()
	d.scopes = make([]Scope, r.Len())
	d.facts = make([]LibraryFacts, r.Len())
	d.syms = make([]Symbol, r.Len())
	scopes, syms, tables := r.Section(), r.Section(), r.Section()
	if err := r.Err(); err != nil {
		return nil, err
	}
	if !r.Done() {
		return nil, fmt.Errorf("%w: bytes after the index", pack.ErrCorrupt)
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); d.ast.Fill() }()
	go func() { defer wg.Done(); d.section(scopes).readScopes() }()
	go func() { defer wg.Done(); d.section(syms).readSymbols() }()
	idx := d.section(tables).readTables()
	wg.Wait()

	if err := d.ast.Err(); err != nil {
		return nil, err
	}
	for _, sec := range []*pack.Reader{scopes, syms, tables} {
		if err := sec.Err(); err != nil {
			return nil, err
		}
		if !sec.Done() {
			return nil, fmt.Errorf("%w: bytes after a section", pack.ErrCorrupt)
		}
	}
	return idx, nil
}

// snapshotDecoder holds the blocks every section refers into.
type snapshotDecoder struct {
	ast    *astcodec.Decoder
	scopes []Scope
	syms   []Symbol
	facts  []LibraryFacts
	// implied shares one ImpliedDecl between the symbol and the scope it declares,
	// which separate sections read concurrently; impliedMu guards it.
	impliedMu sync.Mutex
	implied   map[impliedKey]*ImpliedDecl
}

// sectionReader decodes one section; its arenas are its own, so sections can
// be read concurrently.
type sectionReader struct {
	*snapshotDecoder
	r *pack.Reader

	symSlices    pack.Arena[*Symbol]
	scopeSlices  pack.Arena[*Scope]
	stringSlices pack.Arena[string]
	trivia       pack.Arena[ast.Trivia]
	entries      pack.Arena[fqnEntry]
	filterSlices pack.Arena[ElementFilter]
}

type impliedKey struct {
	of   ast.Node
	form ImpliedForm
}

func (d *snapshotDecoder) section(r *pack.Reader) *sectionReader {
	return &sectionReader{snapshotDecoder: d, r: r}
}

// decl reads what snapshotEncoder.decl wrote.
func (d *sectionReader) decl() ast.Node {
	n := d.node()
	form := d.r.Int()
	if form == 0 {
		return n
	}
	if form < 0 || form-1 > int64(ImpliedSuccessionTargetEnd) {
		d.r.Fail("implied form")
		return n
	}
	key := impliedKey{of: n, form: ImpliedForm(form - 1)} // #nosec G115 -- bounded above.
	d.impliedMu.Lock()
	defer d.impliedMu.Unlock()
	if decl, ok := d.implied[key]; ok {
		return decl
	}
	if d.implied == nil {
		d.implied = map[impliedKey]*ImpliedDecl{}
	}
	decl := &ImpliedDecl{Of: key.of, Form: key.form}
	d.implied[key] = decl
	return decl
}

// node reads a reference to a syntax node; 0 is nil.
func (d *sectionReader) node() ast.Node {
	n, ok := d.ast.Node(d.r.Uint())
	if !ok {
		d.r.Fail("node index")
	}
	return n
}

func (d *sectionReader) scope() *Scope {
	id := d.r.Uint()
	if id == 0 {
		return nil
	}
	if id > uint64(len(d.scopes)) {
		d.r.Fail("scope index")
		return nil
	}
	return &d.scopes[id-1]
}

func (d *sectionReader) sym() *Symbol {
	id := d.r.Uint()
	if id == 0 {
		return nil
	}
	if id > uint64(len(d.syms)) {
		d.r.Fail("symbol index")
		return nil
	}
	return &d.syms[id-1]
}

func (d *sectionReader) span() source.Span {
	return source.Span{Offset: int(d.r.Int()), Len: int(d.r.Int())}
}

func (d *sectionReader) symbols() []*Symbol {
	out := d.symSlices.Take(d.r.Len())
	for i := range out {
		out[i] = d.sym()
	}
	return out
}

func (d *sectionReader) refs() []ElementRef {
	n := d.r.Len()
	if n == 0 {
		return nil
	}
	out := make([]ElementRef, n)
	for i := range out {
		out[i].FQN = d.r.String()
		if steps := d.r.Len(); steps > 0 {
			out[i].Path = make([]int32, steps)
			for j := range out[i].Path {
				at := d.r.Int()
				if at < 0 || at > math.MaxInt32 {
					d.r.Fail("member ordinal")
					return nil
				}
				out[i].Path[j] = int32(at)
			}
		}
		out[i].Doc = d.r.String()
	}
	return out
}

func (d *sectionReader) strings() []string {
	out := d.stringSlices.Take(d.r.Len())
	for i := range out {
		out[i] = d.r.String()
	}
	return out
}

func (d *sectionReader) filter() ElementFilter {
	var f ElementFilter
	f.Expr = d.node()
	f.Scope = d.scope()
	f.Span = d.span()
	return f
}

func (d *sectionReader) filters() []ElementFilter {
	present := d.r.Bool()
	out := d.filterSlices.Take(d.r.Len())
	if present && out == nil {
		out = []ElementFilter{}
	}
	for i := range out {
		out[i] = d.filter()
	}
	return out
}

func (d *sectionReader) readScopes() {
	for i := range d.scopes {
		s := &d.scopes[i]
		s.parent = d.scope()
		s.owner = d.sym()
		s.node = d.decl()
		s.bodyLocal = d.r.Bool()
		s.docName = d.r.String()
		s.names = d.strings()
		s.syms = d.symbols()
		s.members = d.symbols()
		s.anonymousMembers = d.symbols()
		s.children = d.scopeSlices.Take(d.r.Len())
		for j := range s.children {
			s.children[j] = d.scope()
		}
		if d.r.Err() != nil {
			return
		}
	}
}

func (d *sectionReader) readSymbols() {
	for i := range d.facts {
		d.readFacts(&d.facts[i])
	}
	for i := range d.syms {
		s := &d.syms[i]
		s.Name = d.r.String()
		s.Kind = SymbolKind(d.r.Int())
		s.Decl = d.decl()
		s.Visibility = ast.Visibility(d.r.Int())
		s.DeclSpan = d.span()
		s.NameSpan = d.span()
		s.Scope = d.scope()
		s.OwnerScope = d.scope()
		s.LeadingTrivia = d.trivia.Take(d.r.Len())
		for j := range s.LeadingTrivia {
			s.LeadingTrivia[j].Kind = ast.TriviaKind(d.r.Int())
			s.LeadingTrivia[j].Span = d.span()
		}
		s.DocName = d.r.String()
		if id := d.r.Uint(); id != 0 {
			if id > uint64(len(d.facts)) {
				d.r.Fail("facts index")
				return
			}
			s.Facts = &d.facts[id-1]
		}
		s.ShortName = d.r.String()
		empty := d.r.Uint()
		if empty > uint64(EmptyName|EmptyShortName) {
			d.r.Fail("empty names")
			return
		}
		s.EmptyNames = EmptyNames(empty)
		naming := d.r.Uint()
		if naming > uint64(NamedByRedefinition) {
			d.r.Fail("naming kind")
			return
		}
		s.Naming = Naming(naming)
		s.NamingTarget = d.node()
		if d.r.Err() != nil {
			return
		}
	}
}

func (d *sectionReader) readFacts(f *LibraryFacts) {
	hasSupers := d.r.Bool()
	f.Supers = d.refs()
	if hasSupers && f.Supers == nil {
		f.Supers = []ElementRef{}
	}
	f.ImpliedSupers = d.refs()
	if d.r.Bool() {
		u := &UnitFacts{ScaleNum: d.r.Float(), ScaleDen: d.r.Float()}
		if n := d.r.Len(); n > 0 {
			u.Factors = make([]UnitFactorFacts, n)
		}
		for i := range u.Factors {
			u.Factors[i].FQN = d.r.String()
			u.Factors[i].Exponent = d.r.Float()
		}
		u.Irreducible = d.r.Bool()
		f.Unit = u
	}
	if d.r.Bool() {
		dim := &DimensionFacts{}
		if n := d.r.Len(); n > 0 {
			dim.Factors = make([]DimensionFactorFacts, n)
		}
		for i := range dim.Factors {
			dim.Factors[i].FQN = d.r.String()
			dim.Factors[i].Exponent = d.r.Float()
		}
		f.Dimension = dim
	}
	f.Abstract = d.r.Bool()
	f.LibraryPackage = d.r.Bool()
	hasRelatedFeatures := d.r.Bool()
	f.RelatedFeatures = d.refs()
	if hasRelatedFeatures && f.RelatedFeatures == nil {
		f.RelatedFeatures = []ElementRef{}
	}
	if n := d.r.Len(); n > 0 {
		f.RelatedChains = make([][]ElementRef, n)
		for i := range f.RelatedChains {
			f.RelatedChains[i] = d.refs()
		}
	}
	hasEndPaths := d.r.Bool()
	if n := d.r.Len(); n > 0 || hasEndPaths {
		f.EndPaths = make([][]ElementRef, n)
		for i := range f.EndPaths {
			f.EndPaths[i] = d.refs()
		}
	}
	metadataType := d.refs()
	if len(metadataType) != 1 {
		d.r.Fail("metadata type")
		return
	}
	f.MetadataType = metadataType[0]
}

// stringTable reads a string-keyed table of n entries, each value read by
// value, into a layer with nothing below it.
func stringTable[V any](d *sectionReader, gen *indexGeneration, value func() V) *layer[string, V] {
	n := d.r.Len()
	m := make(map[string]V, n)
	for i := 0; i < n; i++ {
		k := d.r.String()
		m[k] = value()
	}
	return &layer[string, V]{own: m, gen: gen}
}

func (d *sectionReader) symbolSet() symbolSet {
	set := make(symbolSet, d.r.Len())
	for i := range set {
		set[i] = d.sym()
	}
	return set
}

// libraryTier reads a tier, refusing one this build does not know.
func (d *sectionReader) libraryTier() LibraryTier {
	v := d.r.Uint()
	if v >= uint64(numLibraryTiers) {
		d.r.Fail("library tier")
		return TierNone
	}
	return LibraryTier(v)
}

func (d *sectionReader) reexportKey() reexportKey {
	return reexportKey{fqn: d.r.String(), sym: d.sym()}
}

func (d *sectionReader) readTables() *Index {
	idx := NewIndex()
	gen := idx.generation

	n := d.r.Len()
	docRoots := make(map[string]*Scope, n)
	for i := 0; i < n; i++ {
		doc := d.r.String()
		docRoots[doc] = d.scope()
	}
	idx.docRoots = &layer[string, *Scope]{own: docRoots, gen: gen}
	n = d.r.Len()
	docOfRoot := make(map[*Scope]string, n)
	for i := 0; i < n; i++ {
		s := d.scope()
		docOfRoot[s] = d.r.String()
	}
	idx.docOfRoot = &layer[*Scope, string]{own: docOfRoot, gen: gen}

	idx.docKinds = stringTable(d, gen, func() source.Kind { return source.Kind(d.r.Int()) })
	idx.fqn = stringTable(d, gen, d.symbols)
	idx.contributions = stringTable(d, gen, func() []fqnEntry {
		out := d.entries.Take(d.r.Len())
		for i := range out {
			out[i].fqn = d.r.String()
			out[i].sym = d.sym()
		}
		return out
	})
	idx.wildcardMeta = stringTable(d, gen, d.wildcardImports)
	restoreDocumentNamespaces(idx.wildcardDocs, idx.wildcardMeta)
	idx.reexported = stringTable(d, gen, d.symbolSet)
	idx.hidden = stringTable(d, gen, d.symbolSet)

	n = d.r.Len()
	reexportDocs := make(map[reexportKey]map[string]*reexportClaim, n)
	claims := make([]reexportClaim, 0, n)
	// The import graph is gathered from the claims as they are read: walking
	// the decoded table again costs a map iteration per re-exported member.
	graph := importGraph{}
	for i := 0; i < n; i++ {
		k := d.reexportKey()
		importer, _ := splitFQN(k.fqn)
		m := d.r.Len()
		byDoc := make(map[string]*reexportClaim, m)
		for j := 0; j < m; j++ {
			doc := d.r.String()
			claim := d.claim()
			graph.addHops(importer, claim.hops)
			if len(claims) == cap(claims) {
				claims = make([]reexportClaim, 0, n)
			}
			claims = append(claims, claim)
			byDoc[doc] = &claims[len(claims)-1]
		}
		reexportDocs[k] = byDoc
		if d.r.Err() != nil {
			return idx
		}
	}
	idx.reexportDocs = &layer[reexportKey, map[string]*reexportClaim]{own: reexportDocs, gen: gen}

	idx.docReexports = stringTable(d, gen, func() map[reexportKey]bool {
		n := d.r.Len()
		m := make(map[reexportKey]bool, n)
		for i := 0; i < n; i++ {
			m[d.reexportKey()] = true
		}
		return m
	})

	n = d.r.Len()
	declaredAt := make(map[*Symbol]string, n)
	for i := 0; i < n; i++ {
		s := d.sym()
		declaredAt[s] = d.r.String()
	}
	idx.declaredAt = &layer[*Symbol, string]{own: declaredAt, gen: gen}
	n = d.r.Len()
	librarySyms := make(map[*Symbol]LibraryTier, n)
	for i := 0; i < n; i++ {
		s := d.sym()
		librarySyms[s] = d.libraryTier()
	}
	idx.librarySyms = &layer[*Symbol, LibraryTier]{own: librarySyms, gen: gen}

	idx.children = stringTable(d, gen, d.strings)
	idx.bySegment = stringTable(d, gen, d.strings)
	idx.lastTargets = stringTable(d, gen, func() []resolvedImport {
		out := make([]resolvedImport, d.r.Len())
		for i := range out {
			out[i].doc = d.r.String()
			out[i].fqn = d.r.String()
			out[i].private = d.r.Bool()
			out[i].all = d.r.Bool()
		}
		return out
	})
	idx.libraryDocs = stringTable(d, gen, func() LibraryDocument {
		return LibraryDocument{Tier: d.libraryTier(), Digest: d.r.String()}
	})
	idx.nsFilters = stringTable(d, gen, func() map[string][]ElementFilter {
		n := d.r.Len()
		byDoc := make(map[string][]ElementFilter, n)
		for i := 0; i < n; i++ {
			doc := d.r.String()
			byDoc[doc] = d.filters()
		}
		return byDoc
	})
	restoreDocumentNamespaces(idx.filterDocs, idx.nsFilters)

	n = d.r.Len()
	idx.aboutUsages = make(map[string][]*Symbol, n)
	for i := 0; i < n; i++ {
		doc := d.r.String()
		idx.aboutUsages[doc] = d.symbols()
	}
	if d.r.Bool() {
		n := d.r.Len()
		idx.positional = make(map[*Symbol]string, n)
		for i := 0; i < n; i++ {
			sym := d.sym()
			idx.positional[sym] = d.r.String()
		}
	}
	idx.cyclic = newLayer[string, []string](gen)
	graph.addLastTargets(idx)
	idx.noteImportCycles(graph)
	idx.takeLibraryIdentity()
	idx.derived = &derivedMemo{}
	idx.frozen = true
	return idx
}

func restoreDocumentNamespaces[T any](reverse *layer[string, map[string]bool], forward *layer[string, map[string]T]) {
	for fqn, byDoc := range forward.own {
		for doc := range byDoc {
			if reverse.own[doc] == nil {
				reverse.own[doc] = make(map[string]bool)
			}
			reverse.own[doc][fqn] = true
		}
	}
}

// wildcardImports reads a namespace's wildcard imports, by the document declaring them.
func (d *sectionReader) wildcardImports() map[string][]WildcardImport {
	n := d.r.Len()
	byDoc := make(map[string][]WildcardImport, n)
	for i := 0; i < n; i++ {
		doc := d.r.String()
		imports := make([]WildcardImport, d.r.Len())
		for j := range imports {
			imports[j].Target = d.r.String()
			imports[j].Private = d.r.Bool()
			imports[j].All = d.r.Bool()
			imports[j].Filter = d.filter()
		}
		byDoc[doc] = imports
	}
	return byDoc
}

// claim reads one document's claim on a re-exported name: its visibility, routes and hops.
func (d *sectionReader) claim() reexportClaim {
	claim := reexportClaim{public: d.r.Bool()}
	claim.routes = make([]gateRoute, d.r.Len())
	for r := range claim.routes {
		claim.routes[r].private = d.r.Bool()
		claim.routes[r].filters = d.filters()
		if n := d.r.Len(); n > 0 {
			claim.routes[r].via = make([]string, n)
			for v := range claim.routes[r].via {
				claim.routes[r].via[v] = d.r.String()
			}
		}
	}
	if n := d.r.Len(); n > 0 {
		claim.hops = make([]importHop, n)
		for h := range claim.hops {
			claim.hops[h] = importHop{from: d.r.String(), private: d.r.Bool(), all: d.r.Bool(), filters: d.filters()}
		}
	}
	return claim
}
