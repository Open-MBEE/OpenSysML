package repl

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/objref"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// lookupSymbol resolves the name a REPL command was given against the session
// document. It is the single lookup path for every symbol-taking command, so
// `%instantiate`, `%eval`, `%calc` and the debuggers all agree on what a name
// denotes.
//
// A simple name (Vehicle) is searched through the whole scope tree, so a member
// of a package is found without qualification; a qualified name
// (Demo::Vehicle) is resolved through the symbol index, the same API the gRPC
// service resolves its symbol ids with. The second result is the
// fully-qualified name the symbol was found under, which is what instances are
// keyed by so the spelling used to create one need not be the spelling used to
// inspect it.
//
// The name is taken in the notation, so a segment quoted because it holds a
// space or is a keyword ('My Pkg'::Car) denotes what the index registers it as.
func (s *Session) lookupSymbol(name string) (*symbols.Symbol, string, error) {
	return s.lookupSymbolOfKinds(name)
}

// lookupSymbolOfKinds resolves a name as lookupSymbol does. want narrows the
// suggestions offered when nothing resolves to the kinds the command can act
// on, and decides nothing about what a resolved name denotes.
func (s *Session) lookupSymbolOfKinds(name string, want ...symbols.SymbolKind) (*symbols.Symbol, string, error) {
	sym, fqn, err := s.resolveNamed(name, want...)
	if err != nil {
		return nil, "", err
	}
	return sym, heldName(sym, fqn), nil
}

// resolveNamed is lookupSymbolOfKinds with the name the index registers the symbol under.
func (s *Session) resolveNamed(name string, want ...symbols.SymbolKind) (*symbols.Symbol, string, error) {
	// A name the notation reads is resolved by the text it names; anything else is
	// looked up as typed, so the failure reported is about what was typed.
	// read names what was read, the names apart; nil for text reported as typed.
	var read []string
	qualified, segments := strings.Contains(name, "::"), strings.Split(name, "::")
	if p := s.parseName(name); p.ok {
		name, qualified, segments, read = p.name, p.qualified, p.segments, p.segments
	} else if held := heldSegments(name); !slices.Contains(held, "") && strings.Join(held, "::") != name {
		// A held name (My Pkg::'a::b') quotes only what holds `::`.
		name, qualified, segments, read = strings.Join(held, "::"), len(held) > 1, held, held
	}
	// The library is searched even from an empty session, so a qualified
	// library name is not answered with "no declarations loaded".
	idx := s.browseIndex()
	if idx == nil {
		return nil, "", fmt.Errorf("no declarations loaded")
	}

	if qualified {
		return s.resolveQualified(idx, name, segments, read, want...)
	}
	return s.resolveSimple(idx, name, read, want...)
}

// resolveQualified resolves a name of several segments, which the index registers whole.
func (s *Session) resolveQualified(idx *symbols.Index, name string, segments, read []string, want ...symbols.SymbolKind) (*symbols.Symbol, string, error) {
	docScopes := s.docScopes()
	// The index owns its own scope tree; a hit is mapped back onto the
	// document's tree so every command sees one symbol per declaration.
	local := func(sym *symbols.Symbol) *symbols.Symbol {
		if own := scopeSymbolForAny(docScopes, sym.Decl); own != nil {
			return own
		}
		return sym
	}
	matches := symbolfacts.SpelledBy(idx.LookupQualified(name), segments)
	switch len(matches) {
	case 0:
		// The index registers no import under a name holding `::`, which
		// read flat is a path; name lookup reads it segment by segment.
		if sym := s.memberBySegments(segments); sym != nil {
			sym = local(sym)
			return sym, idx.GetFQN(sym), nil
		}
		// A name may reach through a declared feature into its type
		// (Outer::inner::b), which no declaration is registered under.
		if sym, fqn := s.featureChainSymbol(segments); sym != nil {
			return local(sym), fqn, nil
		}
		if sym := s.startedBySegments(idx.LookupQualified(name), segments); sym != nil {
			sym = local(sym)
			return sym, idx.GetFQN(sym), nil
		}
		return nil, "", s.notFoundError(name, read, want...)
	case 1:
		fqn := idx.GetFQN(matches[0])
		if fqn == "" {
			fqn = name
		}
		return local(matches[0]), fqn, nil
	default:
		return nil, "", ambiguousError(name, matches)
	}
}

// resolveSimple resolves a name of one segment against the session's declarations, then the prompt's scope and the library.
func (s *Session) resolveSimple(idx *symbols.Index, name string, read []string, want ...symbols.SymbolKind) (*symbols.Symbol, string, error) {
	matches := s.nameTable().lookup(name)
	switch len(matches) {
	case 0:
		// A name the session declares nowhere may still be visible where the
		// prompt evaluates — through an import of that namespace.
		if sym, ok := resolve.New(idx).LookupName(s.promptScope(), name); ok && sym != nil {
			return sym, idx.GetFQN(sym), nil
		}
		// A top-level library name (ISQ) is qualified by nothing, so the index
		// registers it under the name itself; one name, so `'P::a'` is no path.
		if matches := symbolfacts.SpelledBy(idx.LookupQualified(name), []string{name}); len(matches) == 1 {
			return matches[0], idx.GetFQN(matches[0]), nil
		}
		return nil, "", s.notFoundError(name, read, want...)
	case 1:
		return matches[0], idx.GetFQN(matches[0]), nil
	default:
		// A root declaration's qualified name is its simple name; nothing more
		// qualified can be written for it, so it wins over nested namesakes.
		if roots := s.nameTable().roots[name]; len(roots) == 1 {
			return roots[0], idx.GetFQN(roots[0]), nil
		}
		return nil, "", ambiguousError(name, matches)
	}
}

// owningInstance returns the object a fully-qualified name belongs to: the
// object its qualifier names, since the last segment is the feature read from
// it. The second result is the found object's FQN, for reporting.
func (s *Session) owningInstance(fqn string) (*runtime.Instance, string) {
	owner, ok := heldOwner(fqn)
	if !ok {
		return nil, ""
	}
	return s.objectNamed(owner)
}

// objectNamed returns the object a fully-qualified name denotes: the one
// materialized under it, or the longest instantiated prefix with the remaining
// segments walked through that instance's feature values, since a nested part is an
// object of its own. The second result is the found object's label, for reporting.
func (s *Session) objectNamed(fqn string) (*runtime.Instance, string) {
	root, key, rest := s.heldRoot(fqn)
	if root == nil {
		return nil, ""
	}
	return s.walkFeatureValues(root, s.declaredName(key), rest)
}

// heldRoot finds the object a fully-qualified name is reached from: the one held under
// its longest instantiated prefix, that prefix, and the feature names left to walk.
func (s *Session) heldRoot(fqn string) (*runtime.Instance, string, []string) {
	if fqn == "" {
		return nil, "", nil
	}
	segments := naming.Segments(fqn)
	for i := len(segments); i > 0; i-- {
		key := strings.Join(segments[:i], "::")
		if inst, ok := s.instances[key]; ok {
			rest := segments[i:]
			for j, segment := range rest {
				rest[j] = naming.Unquote(segment)
			}
			return inst, key, rest
		}
	}
	return nil, "", nil
}

// featureChainSymbol resolves a qualified name, cut into its segments, whose
// later segments are members of the type of the segment before them — one a subtype inherits
// (Sub::inherited) or one reached through a feature's type (Outer::inner::b) —
// which the index registers no declaration under, through the model's member
// lookup, so typing, specialization and redefinition are followed as the
// notation resolves them. The second result is the fully-qualified name the
// symbol is declared under.
func (s *Session) featureChainSymbol(segments []string) (*symbols.Symbol, string) {
	idx := s.browseIndex()
	ctx, err := s.getOrCreateRuntime()
	if idx == nil || err != nil {
		return nil, ""
	}
	return symbolfacts.MemberChainSegments(idx, ctx.Semantics(), segments)
}

// memberBySegments resolves segments from the root as name lookup does, where one of
// them is a name holding `::`; any other name the index answers itself.
func (s *Session) memberBySegments(segments []string) *symbols.Symbol {
	if !slices.ContainsFunc(segments, func(segment string) bool { return strings.Contains(segment, "::") }) {
		return nil
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil
	}
	found := ctx.Resolver().ResolveGlobalMembers(segments)
	if len(found) != 1 {
		return nil
	}
	return found[0]
}

// startedBySegments resolves segments from the root as name lookup does, where found, what the
// index answers for them, is a `first x;` start marker reached through an import: the marker
// bears the name of the member it starts at, which is what the name reads.
func (s *Session) startedBySegments(found []*symbols.Symbol, segments []string) *symbols.Symbol {
	if !slices.ContainsFunc(found, symbols.IsFirstMarker) {
		return nil
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil
	}
	started := ctx.Resolver().ResolveGlobal(segments)
	if len(started) != 1 {
		return nil
	}
	return started[0]
}

// carrierLimit bounds the object graph a subject is searched through, so a
// deeply nested or richly connected model cannot make a lookup unbounded.
const carrierLimit = 2000

// carriesDeclaration reports whether an object of type typ carries the feature
// declared by decl: typ or a supertype of it is that declaration. Declarations
// are compared, not symbols, because the index and the document each build a
// symbol of their own for one declaration.
func carriesDeclaration(model *semantics.Model, typ *symbols.Symbol, decl ast.Node) bool {
	if typ == nil || decl == nil {
		return false
	}
	if typ.Decl == decl {
		return true
	}
	for _, sup := range model.AllSupertypes(typ) {
		if sup != nil && sup.Decl == decl {
			return true
		}
	}
	return false
}

// carrierInstances labels the session's objects of the type declaring sym,
// sorted: an object of `part hot : Sensor` carries `Sensor::inRange`. Nested
// objects carry the features of their own type too, so `Spec::c` is carried by
// the `o::inner::b` a redefinition gave a value on, not only by a top-level
// object. An object displaced from its name carries under its id, after the
// named ones, so an object two closures share is named the way it is still
// addressed by name.
func (s *Session) carrierInstances(sym *symbols.Symbol) []string {
	if sym == nil || sym.OwnerScope == nil {
		return nil
	}
	declaring := sym.OwnerScope.Owner()
	if declaring == nil || declaring.Decl == nil || s.heldObjects() == 0 {
		return nil
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil
	}
	model := ctx.Semantics()
	var names []string
	// A feature is read from the outermost object carrying it; its own nested
	// objects are of other types and are not searched again.
	s.walkObjects(nestedObjectsIn(ctx), func(cur carrier) bool {
		if !carriesDeclaration(model, cur.inst.Type, declaring.Decl) {
			return true
		}
		names = append(names, cur.name)
		return false
	})
	sort.SliceStable(names, func(i, j int) bool { return carrierLess(names[i], names[j]) })
	return names
}

// walkObjects visits the session's objects and, while visit reports true, the
// objects nested yields for them, breadth-first in carrierLess order and within
// carrierLimit.
func (s *Session) walkObjects(nested func(carrier) []carrier, visit func(carrier) bool) {
	s.walk(nested, visit, carrierLimit)
}

// walkHeldObjects visits every object the session holds: its roots and, while
// visit reports true, what their materialized feature values hold. Nothing is
// materialized, so the walk ends with the objects that exist and needs no bound.
func (s *Session) walkHeldObjects(ctx *runtime.Context, visit func(carrier) bool) {
	s.walk(materializedObjectsIn(ctx), visit, 0)
}

// walk is walkObjects within limit objects visited, or unbounded for a limit of 0.
func (s *Session) walk(nested func(carrier) []carrier, visit func(carrier) bool, limit int) {
	walkFrom(s.rootCarriers(), nested, visit, limit)
}

// walkFrom visits roots and, while visit reports true, the objects nested yields
// for them, breadth-first, each object once, within limit visits or unbounded for 0.
func walkFrom(roots []carrier, nested func(carrier) []carrier, visit func(carrier) bool, limit int) {
	seen := make(map[int64]bool, len(roots))
	queue := roots
	for visited := 0; len(queue) > 0 && (limit == 0 || visited < limit); visited++ {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur.inst.ID] {
			continue
		}
		seen[cur.inst.ID] = true
		if visit(cur) {
			queue = append(queue, nested(cur)...)
		}
	}
}

// carrier is an object reachable from the session's objects, under the label
// it is reached by.
type carrier struct {
	name string
	inst *runtime.Instance
}

// rootCarriers is every object the session holds: the named ones by name, then
// the displaced ones as `#<id>`, in carrierLess order.
func (s *Session) rootCarriers() []carrier {
	roots := make([]carrier, 0, s.heldObjects())
	for name, inst := range s.instances {
		if inst != nil {
			roots = append(roots, carrier{name: s.declaredName(name), inst: inst})
		}
	}
	for _, u := range s.unnamed {
		if u.obj != nil {
			roots = append(roots, carrier{name: fmt.Sprintf("#%d", u.obj.ID), inst: u.obj})
		}
	}
	sort.Slice(roots, func(i, j int) bool { return carrierLess(roots[i].name, roots[j].name) })
	return roots
}

// carrierLess orders labels: named objects alphabetically before displaced
// ones, which go by id; indexed elements go by index, so wheels[2] precedes
// wheels[10].
func carrierLess(a, b string) bool {
	aRef, bRef := parseLabel(a), parseLabel(b)
	switch {
	case (aRef.ID > 0) != (bRef.ID > 0):
		return aRef.ID == 0
	case aRef.ID != bRef.ID:
		return aRef.ID < bRef.ID
	}
	for i := 0; i < len(aRef.Segments) && i < len(bRef.Segments); i++ {
		aSeg, bSeg := aRef.Segments[i], bRef.Segments[i]
		if aSeg.Name != bSeg.Name {
			return aSeg.Name < bSeg.Name
		}
		if aSeg.Index != bSeg.Index {
			return aSeg.Index < bSeg.Index
		}
	}
	return len(aRef.Segments) < len(bRef.Segments)
}

// parseLabel reads a label back as the reference it spells. A label is built
// from names the notation quotes as needed, so it always reads; text that does
// not is one nameless segment, ordered by its spelling.
func parseLabel(label string) objectRef {
	ref, err := objref.Parse(label)
	if err != nil {
		return objectRef{Text: label, Segments: []objectSegment{{Text: label, Name: label}}}
	}
	return ref
}

// carrierObject is the object a carrier label denotes, and the label it is
// reported under.
func (s *Session) carrierObject(label string) (*runtime.Instance, string) {
	inst, owner, err := s.resolveObject(label)
	if err != nil {
		return nil, ""
	}
	return inst, owner
}

// nestedObjectsIn yields the objects held in an object's feature values. A part
// feature value holds its object only once it is asked for, so asking
// materializes it.
func nestedObjectsIn(ctx *runtime.Context) func(carrier) []carrier {
	return func(of carrier) []carrier {
		return nestedObjects(ctx, of, false, func(name string) (*runtime.FeatureValue, bool) {
			fv, err := of.inst.GetFeatureValue(ctx, name)
			return fv, err == nil && fv != nil
		})
	}
}

// heldByID finds the object with id among those the session holds, materializing
// nothing; keeper is the held object that kept id for a connector set aside by a carry-over.
func (s *Session) heldByID(id int64) (found, keeper *runtime.Instance) {
	s.walkHeldObjects(s.rtCtx, func(cur carrier) bool {
		if found != nil {
			return false
		}
		if cur.inst.ID == id {
			found = cur.inst
		} else if keeper == nil && slices.Contains(cur.inst.KeptConnectorIDs(), id) {
			keeper = cur.inst
		}
		return found == nil
	})
	return found, keeper
}

// heldLabel is the label the session reaches the held object with id by, false
// for an object it holds nowhere.
func (s *Session) heldLabel(id int64) (string, bool) {
	var label string
	found := false
	s.walkHeldObjects(s.rtCtx, func(cur carrier) bool {
		if cur.inst.ID == id {
			label, found = cur.name, true
		}
		return !found
	})
	return label, found
}

// heldIDs lists the ids of the objects the session holds, ascending, the
// connectors a carry-over set aside included.
func (s *Session) heldIDs() []int64 {
	var ids []int64
	s.walkHeldObjects(s.rtCtx, func(cur carrier) bool {
		ids = append(ids, cur.inst.ID)
		ids = append(ids, cur.inst.KeptConnectorIDs()...)
		return true
	})
	slices.Sort(ids)
	return ids
}

// materializedObjectsIn yields only the objects an object already holds — in its
// materialized feature values, and its anonymous connectors once `%features` has
// shown them, reachable by id alone — so a walk leaves the runtime as it found it.
func materializedObjectsIn(ctx *runtime.Context) func(carrier) []carrier {
	return func(of carrier) []carrier {
		out := nestedObjects(ctx, of, true, func(name string) (*runtime.FeatureValue, bool) {
			fv := of.inst.FeatureValues[name]
			return fv, fv != nil && fv.Materialized
		})
		for _, conn := range of.inst.MaterializedConnectors(ctx) {
			out = append(out, carrier{name: fmt.Sprintf("#%d", conn.ID), inst: conn})
		}
		return out
	}
}

// nestedObjects returns the objects held in the feature values read yields, each
// once, in feature-value-name order, under the label it is reached by: the first
// single-valued feature holding it, else its 1-based place in a multi-valued
// one, `.wheels[2]`. With made, only the objects already made are yielded; else at
// most carrierLimit of a collection's, the objects past it never reached by a walk.
func nestedObjects(ctx *runtime.Context, of carrier, made bool, read func(string) (*runtime.FeatureValue, bool)) []carrier {
	fvs := make([]string, 0, len(of.inst.FeatureValues))
	for name := range of.inst.FeatureValues {
		fvs = append(fvs, name)
	}
	sort.Strings(fvs)
	type held struct {
		child   *runtime.Instance
		segment string
		indexed bool
	}
	var order []int64
	reached := make(map[int64]*held)
	reach := func(val runtime.Value, segment string, indexed bool) {
		id, isObject := val.Object()
		if !isObject {
			return
		}
		child, ok := ctx.Instance(id)
		if !ok || child == nil {
			return
		}
		h := reached[id]
		if h == nil {
			h = &held{child: child, segment: segment, indexed: indexed}
			reached[id] = h
			order = append(order, id)
		} else if h.indexed && !indexed {
			h.segment, h.indexed = segment, false
		}
	}
	// An unread implied collection is not a path of its own; a materialized one
	// is read last, so only objects no declared feature carries are labelled by it.
	var declared, implied []string
	for _, name := range fvs {
		fv := of.inst.FeatureValues[name]
		if ctx.ImpliedCollection(of.inst, name) {
			if fv != nil && fv.Materialized {
				implied = append(implied, name)
			}
			continue
		}
		declared = append(declared, name)
	}
	fvs = append(declared, implied...)
	for _, name := range fvs {
		fv, ok := read(name)
		if !ok {
			continue
		}
		if fv.Values.Kind == runtime.ValInvalid {
			reach(fv.Value, source.NameText(name), false)
			continue
		}
		if fv.Values.Kind != runtime.ValSequence && fv.Values.Kind != runtime.ValSet {
			continue
		}
		if made {
			positions, elements := ctx.MadeElements(fv.Values)
			for i, val := range elements {
				reach(val, fmt.Sprintf("%s[%d]", source.NameText(name), positions[i]+1), true)
			}
			continue
		}
		for i := range int(min(runtime.ElementCount(fv.Values), carrierLimit)) {
			if val, err := ctx.ElementAt(fv.Values, i); err == nil {
				reach(val, fmt.Sprintf("%s[%d]", source.NameText(name), i+1), true)
			}
		}
	}
	out := make([]carrier, 0, len(order))
	for _, id := range order {
		h := reached[id]
		out = append(out, carrier{name: of.name + "." + h.segment, inst: h.child})
	}
	return out
}

// AmbiguousSubjectError reports a feature or condition several of the session's
// objects carry, so which one an answer would be about is a question.
type AmbiguousSubjectError struct {
	Name     string
	Carriers []string
}

func (e *AmbiguousSubjectError) Error() string {
	return fmt.Sprintf("%s is carried by more than one object of this session (%s): name one of them, or start a session holding the one you mean",
		e.Name, strings.Join(e.Carriers, ", "))
}

// subjectFor is the object an answer about sym is about: the one
// instantiated under the name it was reached by, else the single carrier. Several
// carriers are an AmbiguousSubjectError; none leaves the answer about declared
// defaults. name is the spelling to report, fqn the resolved one.
func (s *Session) subjectFor(name, fqn string, sym *symbols.Symbol) (*runtime.Instance, string, error) {
	if inst, owner := s.owningInstance(fqn); inst != nil {
		return inst, owner, nil
	}
	carriers := s.carrierInstances(sym)
	switch len(carriers) {
	case 0:
		return nil, "", nil
	case 1:
		// A carrier may be nested, so it is reached the way any object name is.
		inst, owner := s.carrierObject(carriers[0])
		if inst == nil {
			return nil, "", nil
		}
		return inst, owner, nil
	default:
		return nil, "", &AmbiguousSubjectError{Name: name, Carriers: carriers}
	}
}

// walkFeatureValues follows a chain of feature names from inst, labelled label.
// An unwalkable segment yields no object, since binding to an ancestor would
// answer about the wrong one.
func (s *Session) walkFeatureValues(inst *runtime.Instance, label string, names []string) (*runtime.Instance, string) {
	if len(names) == 0 {
		return inst, label
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, ""
	}
	inst, label, err = s.walker(ctx).Walk(inst, label, pathSegments(names))
	if err != nil {
		return nil, ""
	}
	return inst, label
}

// pathSegments spells feature names as the segments of a path walked through them.
func pathSegments(names []string) []objectSegment {
	path := make([]objectSegment, 0, len(names))
	for _, name := range names {
		path = append(path, objectSegment{Text: source.NameText(name), Name: name})
	}
	return path
}

// An object reference is how every command that takes an object names one:
//
//	#<id>                     the id %instantiate printed (#3)
//	<name>                    a declared name an object was created under (car, Demo::car)
//	<object>.<feature>...     the object a feature of it holds (car.fl, #3.fl.hub)
//	<object>.<feature>[<n>]   the n-th object of a multi-valued feature, counted from 1
//
// `.` and `::` separate segments alike, so `Demo::car::fl` and `Demo::car.fl` name
// one object. The leading segments are the declared name — the longest run of them
// a declaration answers to and an object was created under — and the rest are
// features walked through that object's feature values.
//
// The REPL reports an object under a label: its declared name or id with the
// walked features each after a `.`, every name spelled as the notation writes
// it. A label is thus a reference that reads back to the object — a `.` segment
// is only ever a feature, so no declaration can capture it — and one a name
// alone cannot forge: an object named '#3' or a feature named 'wheels[2]' is
// quoted, where a generated id or index is not.

// UnknownObjectIDError reports an id no object of the session has, with the
// ids that do exist so the reader can pick one.
type UnknownObjectIDError struct {
	ID    int64
	Known []int64
	// Err is what kept the connector a carry-over set aside under ID from being
	// materialized again, nil when no object was ever there.
	Err error
}

// unknownIDListed bounds the ids an UnknownObjectIDError spells out.
const unknownIDListed = 20

func (e *UnknownObjectIDError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("no object #%d in this session: the connector that had that identity cannot be materialized again: %v", e.ID, e.Err)
	}
	if len(e.Known) == 0 {
		return fmt.Sprintf("no object #%d in this session: nothing materialized has that identity (no objects have been created)", e.ID)
	}
	listed := e.Known
	more := ""
	if len(listed) > unknownIDListed {
		listed = listed[:unknownIDListed]
		more = fmt.Sprintf(" … (%d in all)", len(e.Known))
	}
	ids := make([]string, len(listed))
	for i, id := range listed {
		ids[i] = fmt.Sprintf("#%d", id)
	}
	return fmt.Sprintf("no object #%d in this session: nothing materialized has that identity (the objects are %s%s)", e.ID, strings.Join(ids, ", "), more)
}

func (e *UnknownObjectIDError) Unwrap() error { return e.Err }

// NotInstantiatedError reports a declared name no object has been created
// under. When objects of the definition that name is typed by (or, for a
// definition, objects of usages typed by it) exist, it says so and names what
// to instantiate.
type NotInstantiatedError struct {
	Name string // the name asked for, as the prompt prints names
	// Definition is the definition the objects in Objects are of, "" when none.
	Definition string
	// Objects are the related objects, in carrier order.
	Objects []RelatedObject
	// UsageAsked reports that Name is a usage, so Objects are of its definition
	// rather than of the usage; otherwise Name is a definition Objects are typed by.
	UsageAsked bool
	// sym declares Name and fqn is the name its object would be held under.
	sym *symbols.Symbol
	fqn string
}

// RelatedObject names an object the session holds, by id and by the label it is
// reached under — "" for one only its id reaches.
type RelatedObject struct {
	ID    int64
	Label string
}

// relatedObjectsListed bounds the objects a NotInstantiatedError spells out.
const relatedObjectsListed = 5

func (e *NotInstantiatedError) Error() string {
	if len(e.Objects) == 0 {
		return fmt.Sprintf("no instance of %q (use %%instantiate first)", e.Name)
	}
	listed := e.Objects
	more := ""
	if len(listed) > relatedObjectsListed {
		listed = listed[:relatedObjectsListed]
		more = fmt.Sprintf(" … (%d in all)", len(e.Objects))
	}
	mentions := make([]string, len(listed))
	labels := make([]string, len(listed))
	for i, o := range listed {
		mentions[i] = fmt.Sprintf("#%d", o.ID)
		labels[i] = mentions[i]
		if o.Label != "" {
			mentions[i] = fmt.Sprintf("#%d of %q", o.ID, o.Label)
			labels[i] = o.Label
		}
	}
	objects, is := "object "+mentions[0]+" is", "it"
	if len(e.Objects) > 1 {
		objects, is = "objects "+strings.Join(mentions, ", ")+more+" are", "one of them"
	}
	if e.UsageAsked {
		return fmt.Sprintf("no instance of the usage %q: %s of its definition %q, not of the usage — use %%instantiate %s to create the usage's object, or name %s to address %s",
			e.Name, objects, e.Definition, e.Name, strings.Join(labels, " or "), is)
	}
	return fmt.Sprintf("no instance of the definition %q itself: %s typed by it — name %s to address %s, or use %%instantiate %s to create an object of the definition",
		e.Name, objects, strings.Join(labels, " or "), is, e.Name)
}

// notInstantiated reports that nothing is materialized under fqn, declared by
// sym, and — when objects of the definition the name is typed by, or typed by
// the definition it names, exist — what to instantiate instead.
func (s *Session) notInstantiated(sym *symbols.Symbol, fqn string) error {
	e := &NotInstantiatedError{Name: s.declaredName(fqn), sym: sym, fqn: fqn}
	if sym == nil || sym.Decl == nil || s.heldObjects() == 0 {
		return e
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return e
	}
	model := ctx.Semantics()
	var definition *symbols.Symbol
	switch sym.Decl.(type) {
	case *ast.Usage:
		e.UsageAsked = true
		for _, sup := range model.AllSupertypes(sym) {
			if _, isDef := sup.Decl.(*ast.Definition); isDef {
				definition = sup
				break
			}
		}
	case *ast.Definition:
		definition = sym
	}
	if definition == nil || definition.Decl == nil {
		return e
	}
	e.Definition = declarationNotation(definition)
	// An error names what exists; it materializes nothing to find it.
	s.walkHeldObjects(ctx, func(cur carrier) bool {
		if carriesDeclaration(model, cur.inst.Type, definition.Decl) {
			related := RelatedObject{ID: cur.inst.ID}
			if !objref.IsID(cur.name) {
				related.Label = cur.name
			}
			e.Objects = append(e.Objects, related)
		}
		return true
	})
	return e
}

// An object reference is read and walked by objref; the REPL's own names for
// its parts and errors are kept, since every command reports them.
type (
	objectSegment   = objref.Segment
	objectRef       = objref.Ref
	ObjectRefError  = objref.RefError
	ObjectPathError = objref.PathError
)

// resolveObject is the one path every object-taking command resolves its
// argument through: the object the reference denotes and the label the REPL
// reports it under, or why it denotes none.
func (s *Session) resolveObject(text string) (*runtime.Instance, string, error) {
	ref, err := objref.Parse(text)
	if err != nil {
		var bad *ObjectRefError
		if errors.As(err, &bad) && bad.Named != "" {
			bad.Hint = suggest.Hint("", bad.Named, nil, s.unquotedNames(bad.Named, nil))
		}
		return nil, "", err
	}
	if ref.ID > 0 {
		// No runtime is no object at all, so none is built only to say so.
		if s.rtCtx == nil {
			return nil, "", &UnknownObjectIDError{ID: ref.ID}
		}
		inst, keeper := s.heldByID(ref.ID)
		if inst == nil && keeper != nil {
			conn, err := keeper.RestoreConnector(s.rtCtx, ref.ID)
			if err != nil && conn == nil {
				return nil, "", &UnknownObjectIDError{ID: ref.ID, Err: err}
			}
			if err != nil {
				return nil, "", fmt.Errorf("#%d is materialized again, but an older object's behavior failed: %w", ref.ID, err)
			}
			inst = conn
		}
		if inst == nil {
			return nil, "", &UnknownObjectIDError{ID: ref.ID, Known: s.heldIDs()}
		}
		return s.walker(s.rtCtx).Walk(inst, fmt.Sprintf("#%d", ref.ID), ref.Segments)
	}
	return s.resolveNamedObject(ref)
}

// resolveNamedObject resolves a reference rooted at a declared name: the
// longest run of leading segments that names an object is that object, and what
// follows is walked through its feature values. A run that only reaches a
// declaration is reported as an uninstantiated one, and one that reaches nothing
// as the unresolved name it is.
func (s *Session) resolveNamedObject(ref objectRef) (*runtime.Instance, string, error) {
	inst, fqn, rest, err := s.namedRoot(ref)
	if err != nil {
		return nil, "", err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, "", err
	}
	return s.walker(ctx).Walk(inst, s.declaredName(fqn), rest)
}

// walker walks object paths through ctx's objects, spelling the values it
// reports as the prompt does.
func (s *Session) walker(ctx *runtime.Context) objref.Walker {
	return objref.Walker{
		Runtime: ctx,
		Index:   s.idx,
		Format:  func(val runtime.Value) string { return formatValue(ctx, val) },
	}
}

// namedRoot finds the object a name-rooted reference starts from: the object,
// its qualified name and the segments left to walk from it.
func (s *Session) namedRoot(ref objectRef) (*runtime.Instance, string, []objectSegment, error) {
	head := objref.Head(ref.Segments)
	var (
		noInstance    string
		noInstanceSym *symbols.Symbol
		unresolved    error
		enclosed      bool
	)
	for i := head; i > 0; i-- {
		name := objref.JoinTyped(ref.Segments[:i])
		sym, fqn, err := s.lookupSymbol(name)
		if err != nil {
			var ambiguous *AmbiguousNameError
			if errors.As(err, &ambiguous) {
				return nil, "", nil, err
			}
			if i == head {
				unresolved = err
			}
			continue
		}
		if inst, ok := s.instances[fqn]; ok {
			return inst, fqn, ref.Segments[i:], nil
		}
		if i == head && head < len(ref.Segments) && objref.IsNamespace(sym) {
			shown := declarationNotation(sym)
			return nil, "", nil, &ObjectRefError{Ref: ref.Text, Detail: fmt.Sprintf("%s is a %s, not an object: its member is written %s::%s", shown, objref.NamespaceKind(sym), shown, ref.Segments[head].Text)}
		}
		// A namespace short of the whole name only encloses what failed to resolve:
		// past it a held object is still walked from, but nothing lacks an instance.
		enclosed = enclosed || i < head && objref.IsNamespace(sym)
		if noInstance == "" && !enclosed {
			noInstance, noInstanceSym = fqn, sym
		}
	}
	if noInstance != "" {
		return nil, "", nil, s.notInstantiated(noInstanceSym, noInstance)
	}
	if unresolved == nil {
		_, _, unresolved = s.lookupSymbol(objref.JoinTyped(ref.Segments[:head]))
	}
	return nil, "", nil, unresolved
}

// heldObject is the object the session holds under a label it reported — a
// declared name, an id or a path — if it still holds one.
func (s *Session) heldObject(label string) (*runtime.Instance, bool) {
	inst, _, err := s.resolveObject(label)
	return inst, err == nil && inst != nil
}

// relabelByID respells a label rooted at the object fqn currently names with the
// object's id, `Obj::Monitor.modes` → `#1.modes`, so the label still reaches it
// once the name denotes another object. Other labels are returned unchanged.
func (s *Session) relabelByID(label, fqn string) string {
	ref := parseLabel(label)
	if ref.ID > 0 {
		return label
	}
	inst, root, rest, err := s.namedRoot(ref)
	if err != nil || root != fqn {
		return label
	}
	relabelled := fmt.Sprintf("#%d", inst.ID)
	for _, seg := range rest {
		relabelled += "." + seg.Text
	}
	return relabelled
}

// unresolvedError reports a name nothing declares, in the wording every surface
// uses for it: the parser's diagnostic and the runtime's sentinel.
func unresolvedError(name string) error {
	return fmt.Errorf("%w: %s", runtime.ErrUnresolvedReference, name)
}

// AmbiguousNameError reports a name that matched more than one declaration. It
// is distinct from a name found nowhere: a command may look elsewhere for the
// latter, but must never answer about one of several candidates.
type AmbiguousNameError struct {
	Name string
	FQNs []string
}

func (e *AmbiguousNameError) Error() string {
	return fmt.Sprintf("symbol %q is ambiguous: %s (use a qualified name)", e.Name, strings.Join(e.FQNs, ", "))
}

// ambiguousError reports a name that matched more than one declaration, listing
// the candidates' fully-qualified names rather than picking one of them.
func ambiguousError(name string, matches []*symbols.Symbol) error {
	fqns := make([]string, 0, len(matches))
	seen := make(map[string]bool, len(matches))
	for _, sym := range matches {
		fqn := declarationNotation(sym)
		if !seen[fqn] {
			seen[fqn] = true
			fqns = append(fqns, fqn)
		}
	}
	sort.Strings(fqns)
	return &AmbiguousNameError{Name: notationName(name), FQNs: fqns}
}

// nameTable maps every simple name the session documents declare outside a body
// to its declarations in scope-tree order, so a lookup costs nothing of the model's size.
type nameTable struct {
	scopes []*symbols.Scope // the trees the table was built from
	byName map[string][]*symbols.Symbol
	roots  map[string][]*symbols.Symbol // the declarations of the documents' root namespaces, by name
}

// nameTable returns the table over the session's current documents, rebuilt
// when a submission or reset has replaced a scope tree.
func (s *Session) nameTable() *nameTable {
	scopes := s.docScopes()
	if s.names == nil || !slices.Equal(s.names.scopes, scopes) {
		s.names = buildNameTable(scopes)
	}
	return s.names
}

// buildNameTable tabulates every scope tree in turn, a scope's own members before
// its children's; a body-local scope is skipped with everything nested in it.
func buildNameTable(scopes []*symbols.Scope) *nameTable {
	t := &nameTable{scopes: scopes, byName: make(map[string][]*symbols.Symbol), roots: make(map[string][]*symbols.Symbol)}
	for _, scope := range scopes {
		t.collect(scope)
		for _, name := range scope.MemberNames() {
			t.roots[name] = append(t.roots[name], declaredUnder(scope, name)...)
		}
	}
	return t
}

func (t *nameTable) collect(scope *symbols.Scope) {
	if scope == nil || scope.BodyLocal() {
		return
	}
	for _, name := range scope.MemberNames() {
		t.byName[name] = append(t.byName[name], declaredUnder(scope, name)...)
	}
	for _, child := range scope.Children() {
		t.collect(child)
	}
}

// declaredUnder returns the declarations scope itself holds under name, each once
// although one whose short and primary names coincide is registered under both.
func declaredUnder(scope *symbols.Scope, name string) []*symbols.Symbol {
	syms := symbols.PreferDeclared(scope.LookupLocalAll(name))
	out := syms[:0:0]
	for _, sym := range syms {
		if !slices.Contains(out, sym) {
			out = append(out, sym)
		}
	}
	return out
}

// lookup returns every declaration of name in scope-tree order. The slice is
// the table's own and must not be modified.
func (t *nameTable) lookup(name string) []*symbols.Symbol {
	syms := t.byName[name]
	return syms[:len(syms):len(syms)]
}

// sorted returns every declared name, sorted.
func (t *nameTable) sorted() []string {
	out := make([]string, 0, len(t.byName))
	for name := range t.byName {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// docScopes returns syntax-tree-backed scopes for the session's documents,
// hydrating any file held as its record.
func (s *Session) docScopes() []*symbols.Scope {
	var out []*symbols.Scope
	for _, doc := range s.hydratedDocs() {
		if doc.Scope != nil {
			out = append(out, doc.Scope)
		}
	}
	return out
}

// scopeSymbolForAny is scopeSymbolFor over several scope trees, first hit wins.
func scopeSymbolForAny(scopes []*symbols.Scope, decl ast.Node) *symbols.Symbol {
	for _, scope := range scopes {
		if sym := scopeSymbolFor(scope, decl); sym != nil {
			return sym
		}
	}
	return nil
}

// scopeSymbolFor returns the symbol in scope's tree declared by decl, or nil.
func scopeSymbolFor(scope *symbols.Scope, decl ast.Node) *symbols.Symbol {
	if scope == nil || decl == nil {
		return nil
	}
	for _, sym := range scope.Members() {
		if sym.Decl == decl {
			return sym
		}
	}
	for _, child := range scope.Children() {
		if sym := scopeSymbolFor(child, decl); sym != nil {
			return sym
		}
	}
	return nil
}

// actionKinds are the kinds the action debugger runs: actions, and use cases, which
// are actions whose body runs as one (SysML v2 §7.19).
var actionKinds = []symbols.SymbolKind{
	symbols.SymbolActionUsage, symbols.SymbolActionDef,
	symbols.SymbolAcceptActionUsage, symbols.SymbolAssignmentActionUsage, symbols.SymbolPerformActionUsage,
	symbols.SymbolIfActionUsage, symbols.SymbolWhileLoopActionUsage, symbols.SymbolForLoopActionUsage,
	symbols.SymbolTerminateActionUsage, symbols.SymbolSendActionUsage,
	symbols.SymbolUseCaseUsage, symbols.SymbolUseCaseDef,
}
