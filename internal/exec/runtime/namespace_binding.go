package runtime

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A namespace-level binding connector (`bind a = b;` owned by a package or
// namespace rather than a type) requires its ends to have the same values
// (KerML 1.0 §7.4.6.3): every usage the run's namespace-owned bindings join —
// a member of one equivalence class — denotes the class's one value. That value
// is the one a member declares or a chain end evaluates to (several, pairwise
// equal or refused), or one object materialized for the earliest-declared
// member and classified by every member's types when none declares one. A chain
// end whose last feature the model gives no value takes the class's value.

// namespaceModelIndex is the model's namespace-owned bindings walked once: which usages
// a binding joins (its equivalence class), in document-name then declaration order.
type namespaceModelIndex struct {
	// reaching is, per namespace usage, the subsetters of a feature reached through a
	// chain starting at it (subsetting_reaching.go).
	reaching    map[*symbols.Symbol][]reachingSubsetter
	classes     map[*symbols.Symbol]*namespaceClass
	memberDecls map[ast.Node]*symbols.Symbol
	// chainEnds is, per name of a chain's last feature, the whole-feature chain ends a class binds.
	chainEnds map[string][]namespaceChainEnd
}

// namespaceChainEnd is one end of a namespace-owned binding written as a feature chain,
// with a usage of the class the binding joins it to.
type namespaceChainEnd struct {
	scope    *symbols.Scope
	segments []string
	member   *symbols.Symbol
}

// namespaceClass is one equivalence class of namespace usages joined by
// bindings: its members, the ends carrying a value of their own (a valued
// member or an end that names no usage, evaluated where its binding was
// written), and the bindings for their multiplicity refusal.
type namespaceClass struct {
	members  []*symbols.Symbol
	sources  []namespaceSource
	bindings []lower.Binding
}

// namespaceSource is one end carrying a value into its class: a valued usage
// end (usage non-nil) or an end written any other way (usage nil).
type namespaceSource struct {
	binding lower.Binding
	end     int
	usage   *symbols.Symbol
}

// namespaceModelIndex builds the index once per Model, on first need.
func (ctx *Context) namespaceModelIndex() *namespaceModelIndex {
	if ctx.model.namespaceUsageIndex != nil {
		return ctx.model.namespaceUsageIndex
	}
	out := &namespaceModelIndex{
		reaching:    make(map[*symbols.Symbol][]reachingSubsetter),
		classes:     make(map[*symbols.Symbol]*namespaceClass),
		memberDecls: make(map[ast.Node]*symbols.Symbol),
		chainEnds:   make(map[string][]namespaceChainEnd),
	}
	classOf := func(sym *symbols.Symbol) *namespaceClass {
		if class, ok := out.classes[sym]; ok {
			return class
		}
		class := &namespaceClass{}
		out.classes[sym] = class
		return class
	}
	merge := func(a, b *symbols.Symbol) *namespaceClass {
		ca, cb := classOf(a), classOf(b)
		if ca == cb {
			return ca
		}
		ca.members = append(ca.members, cb.members...)
		ca.sources = append(ca.sources, cb.sources...)
		ca.bindings = append(ca.bindings, cb.bindings...)
		for _, member := range cb.members {
			out.classes[member] = ca
		}
		out.classes[b] = ca
		return ca
	}
	ctx.eachNamespaceUsage(func(member *symbols.Symbol) {
		ctx.indexNamespaceReaching(out, member, nil)
	}, func(scope *symbols.Scope) {
		for _, binding := range lower.NamespaceBindings(scope) {
			binding.Intern(ctx.model.exprs)
			var class *namespaceClass
			for end := range binding.Ends {
				if u, ok := ctx.namespaceEndUsage(binding, end); ok {
					if class == nil {
						class = classOf(u)
					} else {
						class = merge(class.members[len(class.members)-1], u)
					}
					if !slices.Contains(class.members, u) {
						class.members = append(class.members, u)
					}
				}
			}
			if class == nil {
				continue
			}
			class.bindings = append(class.bindings, binding)
			for end := range binding.Ends {
				u, named := ctx.namespaceEndUsage(binding, end)
				if named {
					if decl, isUsage := u.Decl.(*ast.Usage); isUsage && decl.Value != nil {
						class.sources = append(class.sources, namespaceSource{binding: binding, end: end, usage: u})
					}
				} else {
					class.sources = append(class.sources, namespaceSource{binding: binding, end: end})
					if segments, chain := namespaceChainSegments(binding.Ends[end]); chain {
						last := segments[len(segments)-1]
						out.chainEnds[last] = append(out.chainEnds[last], namespaceChainEnd{scope: binding.Scope, segments: segments, member: class.members[0]})
					}
				}
			}
		}
	})
	for _, class := range out.classes {
		sort.SliceStable(class.members, func(i, j int) bool { return declaredBefore(class.members[i], class.members[j]) })
		// A member's own value is read before a chain, whichever binding is declared first.
		sort.SliceStable(class.sources, func(i, j int) bool { return class.sources[i].usage != nil && class.sources[j].usage == nil })
		for _, member := range class.members {
			if member.Decl != nil {
				out.memberDecls[member.Decl] = member
			}
		}
	}
	ctx.model.namespaceUsageIndex = out
	return out
}

// namespaceSubsetters is the usages subsetting each namespace usage, in declaration order;
// built once per Model, apart from the index: only a subsetted namespace usage reads it.
func (ctx *Context) namespaceSubsetters() map[*symbols.Symbol][]*symbols.Symbol {
	if ctx.model.namespaceSubsetters != nil {
		return ctx.model.namespaceSubsetters
	}
	out := make(map[*symbols.Symbol][]*symbols.Symbol)
	ctx.eachNamespaceUsage(func(member *symbols.Symbol) {
		for _, rel := range ctx.relationshipsOfKind(member, ast.RelSubsets) {
			if target := ctx.model.semantics.RelationshipTarget(member, rel); target != nil {
				out[target] = append(out[target], member)
			}
		}
	}, nil)
	for _, subs := range out {
		sort.SliceStable(subs, func(i, j int) bool { return declaredBefore(subs[i], subs[j]) })
	}
	ctx.model.namespaceSubsetters = out
	return out
}

// eachNamespaceUsage walks every document's namespace scopes in declaration order: usage
// sees each usage that is a member of one, as declared, and scope each scope once its members are seen.
func (ctx *Context) eachNamespaceUsage(usage func(*symbols.Symbol), scope func(*symbols.Scope)) {
	if ctx.model.resolver == nil {
		return
	}
	idx := ctx.model.resolver.Index()
	if idx == nil {
		return
	}
	var walk func(in *symbols.Scope)
	walk = func(in *symbols.Scope) {
		in.ForEachMember(func(member *symbols.Symbol) bool {
			if member.Scope != nil && member.Scope != in && namespaceScope(member.Scope) {
				walk(member.Scope)
				return true
			}
			member = ctx.declaredSymbol(member)
			if _, ok := member.Decl.(*ast.Usage); ok {
				usage(member)
			}
			return true
		})
		if scope != nil {
			scope(in)
		}
	}
	for _, doc := range idx.Documents() {
		walk(idx.DocumentRoot(doc))
	}
}

// namespaceEndUsage resolves a binding end written as a name to the usage it
// declares; an end written any other way names no usage at namespace level.
func (ctx *Context) namespaceEndUsage(binding lower.Binding, end int) (*symbols.Symbol, bool) {
	expr := treeOf(ctx.model.exprs, binding.Ends[end].ExprID)
	if expr == nil {
		return nil, false
	}
	qn := ast.AsQualifiedName(expr)
	if qn == nil {
		return nil, false
	}
	sym, ok := ctx.resolveQualified(binding.Scope, qn)
	if !ok || sym == nil {
		return nil, false
	}
	if _, ok := sym.Decl.(*ast.Usage); !ok {
		return nil, false
	}
	return sym, true
}

// namespaceBoundObjects is the objects a namespace usage joined by a namespace-owned
// binding denotes. bound reports whether a binding governs the usage at all.
func (ctx *Context) namespaceBoundObjects(sym *symbols.Symbol) (objs []*Instance, bound bool, err error) {
	if val, ok := ctx.namespaceBindings[sym]; ok {
		return ctx.liveInstances(boundPrefixObjects(val)), true, nil
	}
	class, member := ctx.namespaceClassMember(sym)
	if class == nil {
		if live, ok := ctx.liveOccurrences(sym); ok {
			return live, true, nil
		}
		return nil, false, nil
	}
	written := ctx.classChainWritten(class)
	fresh := slices.DeleteFunc(slices.Clone(class.members), func(m *symbols.Symbol) bool {
		_, held := ctx.namespaceBindings[m]
		_, made := ctx.occurrences[m]
		// A member with a value of its own keeps the object that value made, unless the value
		// is a chain: that is read again.
		return held || made || slices.ContainsFunc(class.sources, func(src namespaceSource) bool {
			_, chain := m.Decl.(*ast.Usage).Value.(*ast.FeatureChainExpr)
			return src.usage == m && !chain
		})
	})
	release := ctx.holdStarts(member)
	objs, bound, err = ctx.resolveNamespaceClass(class, member)
	if started := release(); err == nil && started != nil {
		return nil, true, started
	}
	if (err != nil && !errors.Is(err, errBindingConflict)) || written || !ctx.classChainWritten(class) {
		return objs, bound, err
	}
	// A part this read started assigned a bound chain's end: the members it bound hold that.
	for _, m := range fresh {
		delete(ctx.occurrences, m)
		ctx.unbindNamespace(m)
	}
	return ctx.resolveNamespaceClass(class, member)
}

// classChainWritten reports whether a behavior assigned a feature on a chain the class binds.
func (ctx *Context) classChainWritten(class *namespaceClass) bool {
	return slices.ContainsFunc(class.sources, func(src namespaceSource) bool {
		end := src.binding.Ends[src.end]
		return src.usage == nil && end.Path != "" && !end.Selects() &&
			ctx.chainWritten(src.binding.Scope, strings.Split(end.Path, "."))
	})
}

// namespaceClassMember is the binding class sym belongs to and its member
// declaring sym: a reader may hold a different scope tree's symbol for one
// declaration than the index's tree built the class of, so a missed symbol
// match is retried on the declaration.
func (ctx *Context) namespaceClassMember(sym *symbols.Symbol) (*namespaceClass, *symbols.Symbol) {
	nmi := ctx.namespaceModelIndex()
	if class := nmi.classes[sym]; class != nil {
		return class, sym
	}
	member := nmi.memberDecls[sym.Decl]
	if member == nil {
		return nil, nil
	}
	return nmi.classes[member], member
}

// liveInstances is the live objects ids names, in order.
func (ctx *Context) liveInstances(ids []int64) []*Instance {
	out := make([]*Instance, 0, len(ids))
	for _, id := range ids {
		if inst, live := ctx.instances[id]; live {
			out = append(out, inst)
		}
	}
	return out
}

// resolveNamespaceClass makes every member of a binding's equivalence class denote
// the class's one value, reporting the objects the member asking for (want)
// denotes. A second call for the class under way answers not-bound so a member
// being evaluated resolves as usual — its declared value cycles through the
// binding stack — while a chain end reading a member of its own class is the
// cyclic dependency cyclicBindingError reports.
func (ctx *Context) resolveNamespaceClass(class *namespaceClass, want *symbols.Symbol) ([]*Instance, bool, error) {
	if ctx.resolvingNamespaceClasses[class] {
		if ctx.namespaceChainReads[class] {
			return nil, true, &cyclicBindingError{Usage: want, Stated: ctx.QualifiedName(want)}
		}
		return nil, false, nil
	}
	for _, binding := range class.bindings {
		if err := ctx.namespaceBindingCounts(binding); err != nil {
			return nil, true, err
		}
	}
	ctx.resolvingNamespaceClasses[class] = true
	defer delete(ctx.resolvingNamespaceClasses, class)
	drain := func() error { return nil }

	type held struct {
		val  Value
		text string
	}
	var vals []held
	// stated is the value each valued member's own declaration gave.
	stated := make(map[*symbols.Symbol]Value)
	// required is the most values a chain end taking the class's value requires of it.
	var required int64
	seen := make(map[*symbols.Symbol]bool)
	recorded := func() {
		for _, member := range class.members {
			if seen[member] {
				continue
			}
			if val, ok := ctx.namespaceBindings[member]; ok {
				vals = append(vals, held{val, SymbolText(member)})
				seen[member] = true
				continue
			}
			if live, ok := ctx.liveOccurrences(member); ok {
				elements := make([]Value, 0, len(live))
				for _, inst := range live {
					val, err := ctx.objectValue(inst)
					if err != nil {
						return
					}
					elements = append(elements, val)
				}
				val := sequenceOf(elements)
				if len(elements) == 1 {
					val = elements[0]
				}
				vals = append(vals, held{val, SymbolText(member)})
				seen[member] = true
			}
		}
	}
	recorded()
	for _, src := range class.sources {
		if src.usage != nil {
			if seen[src.usage] {
				continue
			}
			seen[src.usage] = true
			decl := src.usage.Decl.(*ast.Usage)
			val, err := newEvalContext(ctx, src.usage.OwnerScope).declaredValue(src.usage, decl.Value)
			if err != nil {
				return nil, true, err
			}
			vals = append(vals, held{val, ctx.bindingEndpointText(src.binding, src.end)})
			stated[src.usage] = val
			continue
		}
		ctx.namespaceChainReads[class] = true
		val, err := newEvalContext(ctx, src.binding.Scope).reading(ctx.model.exprs).evalPayload(src.binding.Ends[src.end].ExprID)
		delete(ctx.namespaceChainReads, class)
		lower, taken := ctx.namespaceChainTakes[class]
		delete(ctx.namespaceChainTakes, class)
		// A chain end the model states no value for carries none into the class: it takes the
		// class's, which holds at least as many objects as the end requires.
		if taken {
			required = max(required, lower)
			continue
		}
		if err != nil {
			return nil, true, err
		}
		vals = append(vals, held{val, ctx.bindingEndpointText(src.binding, src.end)})
	}
	// Members a source's evaluation denoted contribute their value to the class.
	recorded()
	for i := range vals {
		for j := i + 1; j < len(vals); j++ {
			if !ctx.equalValues(vals[i].val, vals[j].val) {
				return nil, true, &bindingConflictError{
					Left:       vals[i].text,
					Right:      vals[j].text,
					LeftValue:  vals[i].val,
					RightValue: vals[j].val,
				}
			}
		}
	}
	if len(vals) == 0 {
		// A class whose members denote no objects has nothing to materialize:
		// a valueless scalar binding leaves each member undetermined.
		objectBearing := false
		for _, member := range class.members {
			if ctx.namesOneObject(member) || ctx.namesObjects(member) ||
				isOccurrenceUsage(member) || objectFeature(member) {
				objectBearing = true
				break
			}
		}
		if !objectBearing {
			return nil, false, nil
		}
		// The class's one value is what the members' own denotations would
		// materialize: the largest lower bound among them, made the way
		// occurrencesOf makes them, so which member is read first does not
		// change it.
		earliest := class.members[0]
		count := required
		for _, member := range class.members {
			n, err := ctx.lowerBoundCount(ctx.featureMultiplicity(member, ctx.findOwnerType(member)), 0, SymbolText(member))
			if err != nil {
				return nil, true, fmt.Errorf("usage %s: %w", SymbolText(member), err)
			}
			if n > count {
				count = n
			}
		}
		// A class of collections bigger than eagerLowerBound shares one required
		// population rather than materializing its count, as occurrencesOf does —
		// only while every member names objects of the earliest's type held
		// lazily, so no member classifies the shared objects another way.
		lazy := true
		for _, member := range class.members {
			if !ctx.namesObjects(member) || !ctx.holdsLazily(member, count) {
				lazy = false
				break
			}
			if member != earliest && !ctx.classifiesAlike(member, earliest) {
				lazy = false
				break
			}
		}
		if lazy {
			seq, err := ctx.withRequired(nil, earliest, nil, "", count)
			if err != nil {
				return nil, true, err
			}
			r := seq.required
			val := NewSequenceValue(seq)
			text := SymbolText(earliest)
			if len(class.bindings) > 0 {
				text = ctx.bindingText(class.bindings[0])
			}
			fail := func(err error) ([]*Instance, bool, error) {
				for _, member := range class.members {
					delete(ctx.occurrences, member)
					ctx.unbindNamespace(member)
					delete(ctx.occurrenceTails, member)
				}
				ctx.required = slices.DeleteFunc(ctx.required, func(e *requiredMembers) bool { return e == r })
				return nil, true, err
			}
			for _, member := range class.members {
				if msg := ctx.featureMultiplicity(member, ctx.findOwnerType(member)).CountViolation(int64(seq.Size())); msg != "" {
					return fail(fmt.Errorf("%w: `%s`: %s", errBindingConflict, text, msg))
				}
				ctx.occurrences[member] = []int64{}
				ctx.bindNamespace(member, val)
				ctx.recordOccurrenceTail(member, r)
			}
			if val, ok := ctx.namespaceBindings[want]; ok {
				return ctx.liveInstances(boundPrefixObjects(val)), true, nil
			}
			if live, ok := ctx.liveOccurrences(want); ok {
				return live, true, nil
			}
			return nil, true, nil
		}
		release := ctx.elementScope()
		if err := ctx.chargeElements(count); err != nil {
			release()
			return nil, true, err
		}
		mark := len(ctx.created)
		var commit, rollback func()
		commit, rollback, drain = ctx.connectorJournal(earliest)
		members, err := ctx.materializeMembers(earliest, int(count), nil, "")
		if err != nil {
			rollback()
			ctx.abandonInstancesSince(mark)
			release()
			return nil, true, fmt.Errorf("usage %s: %w", SymbolText(earliest), err)
		}
		elements := make([]Value, 0, len(members))
		for _, inst := range members {
			obj, err := ctx.objectValue(inst)
			if err != nil {
				rollback()
				ctx.abandonInstancesSince(mark)
				release()
				return nil, true, err
			}
			elements = append(elements, obj)
		}
		val := sequenceOf(elements)
		if len(elements) == 1 {
			val = elements[0]
		}
		text := SymbolText(earliest)
		if len(class.bindings) > 0 {
			text = ctx.bindingText(class.bindings[0])
		}
		// Recorded before the conform checks, which can start classifier
		// behaviors of the shared objects: one of them reading a member reaches
		// the objects the class already names rather than materializing another.
		for _, member := range class.members {
			ctx.occurrences[member] = boundPrefixObjects(val)
			ctx.bindNamespace(member, val)
		}
		fail := func(err error) ([]*Instance, bool, error) {
			for _, member := range class.members {
				delete(ctx.occurrences, member)
				ctx.unbindNamespace(member)
			}
			rollback()
			ctx.abandonInstancesSince(mark)
			release()
			return nil, true, err
		}
		count64 := int64(len(members))
		for _, member := range class.members {
			if msg := ctx.featureMultiplicity(member, ctx.findOwnerType(member)).CountViolation(count64); msg != "" {
				return fail(fmt.Errorf("%w: `%s`: %s", errBindingConflict, text, msg))
			}
			// A member typed another way classifies the shared objects first,
			// so its declared-value check admits them.
			if member != earliest {
				if err := ctx.classifyHeld(member, val); err != nil {
					return fail(err)
				}
				if err := ctx.checkBoundConnectorEnds(member, members); err != nil {
					return fail(fmt.Errorf("%w: `%s`: %v", errBindingConflict, text, err))
				}
			}
			v, err := newEvalContext(ctx, member.OwnerScope).conformDeclared(member, val)
			if err != nil {
				return fail(fmt.Errorf("%w: `%s`: %v", errBindingConflict, text, err))
			}
			ctx.occurrences[member] = boundPrefixObjects(v)
			ctx.bindNamespace(member, v)
		}
		if err := ctx.startClassifierBehaviorsOf(members, mark); err != nil {
			return fail(err)
		}
		commit()
		release()
	} else {
		val := vals[0].val
		text := SymbolText(class.members[0])
		if len(class.bindings) > 0 {
			text = ctx.bindingText(class.bindings[0])
		}
		// A value the class took can end in required members its source holds
		// lazily: each member shares them through the tail recorded for it, so
		// its occurrences see every object the value denotes. The tail belongs
		// to the source's population, so a failure only undoes these records.
		var recorded, taken []*symbols.Symbol
		fail := func(err error) ([]*Instance, bool, error) {
			for _, member := range recorded {
				delete(ctx.occurrenceTails, member)
			}
			// A member that cannot take the value leaves none of the others holding it.
			for _, member := range taken {
				delete(ctx.occurrences, member)
				ctx.unbindNamespace(member)
			}
			return nil, true, err
		}
		for _, member := range class.members {
			if seen[member] {
				if seq := requiredTail(val); seq != nil && ctx.occurrenceTails[member] == nil {
					ctx.recordOccurrenceTail(member, seq.required)
					recorded = append(recorded, member)
				}
				// A valued member naming no object keeps the value it states, equal to the class's,
				// for a read through the binding.
				if own, ok := stated[member]; ok && !namespaceObjectUsage(member) {
					if _, bound := ctx.namespaceBindings[member]; !bound {
						ctx.bindNamespace(member, own)
						taken = append(taken, member)
					}
				}
				continue
			}
			ec := newEvalContext(ctx, member.OwnerScope)
			v, err := ec.conformDeclared(member, val)
			if err != nil {
				return fail(fmt.Errorf("%w: `%s`: %v", errBindingConflict, text, err))
			}
			if err := ctx.checkBoundConnectorEnds(member, ctx.liveInstances(boundPrefixObjects(v))); err != nil {
				return fail(fmt.Errorf("%w: `%s`: %v", errBindingConflict, text, err))
			}
			ctx.occurrences[member] = boundPrefixObjects(v)
			if seq := requiredTail(v); seq != nil {
				ctx.recordOccurrenceTail(member, seq.required)
				recorded = append(recorded, member)
			}
			ctx.bindNamespace(member, v)
			taken = append(taken, member)
		}
	}
	// The class is resolved and recorded: the older behaviors a connector it made woke may
	// answer now, and read its members.
	delete(ctx.resolvingNamespaceClasses, class)
	if err := drain(); err != nil {
		return nil, true, err
	}
	if val, ok := ctx.namespaceBindings[want]; ok {
		return ctx.liveInstances(boundPrefixObjects(val)), true, nil
	}
	if live, ok := ctx.liveOccurrences(want); ok {
		return live, true, nil
	}
	return nil, true, nil
}

// namespaceChainSegments is the names of an end written as a chain to a whole feature.
func namespaceChainSegments(end lower.BindingEnd) ([]string, bool) {
	if end.Path == "" || end.Selects() {
		return nil, false
	}
	segments := strings.Split(end.Path, ".")
	return segments, len(segments) > 1
}

// holdNamespaceClassValue gives a feature stating no value, the last of a chain a namespace-owned
// binding ends at, the value of the binding's class: the binding is all the model states of it.
func (inst *Instance) holdNamespaceClassValue(ctx *Context, fv *FeatureValue, name string) (bool, error) {
	ends := ctx.namespaceModelIndex().chainEnds[name]
	for _, end := range ends {
		if !ctx.chainOwnerHeld(end, inst) {
			continue
		}
		if class, _ := ctx.namespaceClassMember(end.member); class != nil && ctx.namespaceChainReads[class] {
			return ctx.takeNamespaceChainRead(class, fv, name)
		}
		val, bound, err := ctx.namespaceBoundValue(end.member)
		if err != nil || !bound {
			return false, err
		}
		val, err = inst.holdFirstAdmitted(ctx, fv, name, ctx.namespaceClassCandidates(end.member, val))
		if err != nil {
			return false, fmt.Errorf("%w: %v", errBindingConflict, err)
		}
		if fv.Feature.Scalar() {
			fv.Value = val
		} else {
			fv.Values = val
		}
		fv.Materialized = true
		return true, nil
	}
	return false, nil
}

// takeNamespaceChainRead counts fv's lower bound toward the values class is being read for: an unknown
// bound requires no count of the class, and an infinite one no finite value can meet.
func (ctx *Context) takeNamespaceChainRead(class *namespaceClass, fv *FeatureValue, name string) (bool, error) {
	var lower int64
	if bound := fv.Feature.Multiplicity.Lower; bound.Known {
		if bound.Infinite {
			return false, fmt.Errorf("%w for feature %q: a lower bound of * requires no finite number of values (KerML 1.0 §7.4.12 Multiplicities)", errInfiniteLowerBound, name)
		}
		lower = bound.Value
	}
	ctx.namespaceChainTakes[class] = max(ctx.namespaceChainTakes[class], lower)
	return true, nil
}

// namespaceClassCandidates are the forms of val a chain end bound to member may take, val first: valued members
// can state the class's value in types of their own (1 and 1.0), while a required object has one form.
func (ctx *Context) namespaceClassCandidates(member *symbols.Symbol, val Value) []Value {
	candidates := []Value{val}
	if class, _ := ctx.namespaceClassMember(member); class != nil && requiredTail(val) == nil {
		for _, member := range class.members {
			if own, ok := ctx.namespaceBindings[member]; ok && requiredTail(own) == nil && ctx.equalValues(val, own) {
				candidates = append(candidates, own)
			}
		}
	}
	return candidates
}

// holdFirstAdmitted holds the first of candidates fv admits and answers the value held, or
// the refusal of the first candidate when it admits none.
func (inst *Instance) holdFirstAdmitted(ctx *Context, fv *FeatureValue, name string, candidates []Value) (Value, error) {
	var refused error
	for _, candidate := range candidates {
		err := ctx.checkDefault(inst, fv, name, &candidate, admitDeclared)
		if err == nil {
			var held Value
			if held, err = ctx.holdDeclared(inst, fv, candidate); err == nil {
				return held, nil
			}
		}
		if refused == nil {
			refused = err
		}
	}
	return Value{}, refused
}

// chainOwnerHeld reports whether inst is an object the chain reaches before its last feature,
// through the objects its leading usage denotes and the values they hold now.
func (ctx *Context) chainOwnerHeld(end namespaceChainEnd, inst *Instance) bool {
	head, ok := ctx.pathSymbol(end.scope, end.segments[:1])
	if !ok {
		return false
	}
	head = ctx.declaredSymbol(head)
	owners := ctx.liveInstances(ctx.occurrences[head])
	// A leading usage whose value names objects denotes those rather than objects of its own;
	// one being evaluated now has yet to name any, and one whose value fails names none.
	if usage, _ := head.Decl.(*ast.Usage); usage != nil && usage.Value != nil && namespaceObjectUsage(head) && !ctx.binding(head) {
		val, err := newEvalContext(ctx, head.OwnerScope).reading(ctx.model.exprs).declaredValue(head, usage.Value)
		if err != nil {
			return false
		}
		owners = ctx.liveInstances(boundPrefixObjects(val))
	}
	for _, name := range end.segments[1 : len(end.segments)-1] {
		var next []*Instance
		for _, owner := range owners {
			if fv := owner.FeatureValues[name]; fv != nil && fv.Materialized {
				next = append(next, ctx.liveInstances(heldObjects(fv.HeldValue()))...)
			}
		}
		owners = next
	}
	return slices.Contains(owners, inst)
}

// classifiesAlike reports whether member classifies the class's shared objects as
// earliest does: the same type, no members of its own to confer, and no
// relationship but typing — anything else the eager path classifies objects by.
func (ctx *Context) classifiesAlike(member, earliest *symbols.Symbol) bool {
	if ctx.extractType(member) != ctx.extractType(earliest) {
		return false
	}
	if member.Scope != nil && len(member.Scope.Members()) > 0 {
		return false
	}
	for _, rel := range semantics.RelationshipsOf(member) {
		if rel == nil || rel.Kind == ast.RelTyping {
			continue
		}
		return false
	}
	return true
}

// boundPrefixObjects is the made objects a binding's value denotes as the positions
// before any required members it ends in: a made required member is reached at its
// reserved position through the tail, not as the next denoted object.
func boundPrefixObjects(val Value) []int64 {
	if seq := requiredTail(val); seq != nil {
		var out []int64
		for _, element := range seq.elements {
			if id, ok := element.Object(); ok {
				out = append(out, id)
			}
		}
		return out
	}
	return heldObjects(val)
}

// namespaceBoundValue is the value a usage a binding connector governs reads as:
// the value resolving its class recorded for it when one was kept, else the live
// objects it denotes — as a read through the binding answers.
func (ctx *Context) namespaceBoundValue(sym *symbols.Symbol) (Value, bool, error) {
	objs, bound, err := ctx.namespaceBoundObjects(sym)
	if err != nil || !bound {
		return Value{}, bound, err
	}
	if val, ok := ctx.namespaceBindings[sym]; ok {
		return val, true, nil
	}
	if _, member := ctx.namespaceClassMember(sym); member != sym {
		if val, ok := ctx.namespaceBindings[member]; ok {
			return val, true, nil
		}
	}
	elements := make([]Value, 0, len(objs))
	for _, inst := range objs {
		obj, err := ctx.objectValue(inst)
		if err != nil {
			return Value{}, true, err
		}
		elements = append(elements, obj)
	}
	val := sequenceOf(elements)
	if len(elements) == 1 {
		val = elements[0]
	}
	return val, true, nil
}

// namespaceBindingCounts refuses an end or connector multiplicity other than the one
// link a binding connector declares, as a binding between object features is refused.
func (ctx *Context) namespaceBindingCounts(binding lower.Binding) error {
	for end := range binding.Ends {
		if r, ok := ctx.model.semantics.RangeIn(binding.Scope, binding.Ends[end].Multiplicity); ok {
			if n, exact := r.Exactly(); !exact || n != 1 {
				return &undeterminedBindingError{
					Target:   ctx.bindingText(binding),
					Binding:  ctx.bindingText(binding),
					Endpoint: ctx.bindingEndpointText(binding, end),
					Other:    ctx.bindingEndpointText(binding, 1-end),
				}
			}
		}
	}
	if r, ok := ctx.model.semantics.RangeIn(binding.Scope, binding.Multiplicity); ok {
		if n, exact := r.Exactly(); !exact || n != 1 {
			return fmt.Errorf("%w: `%s` declares %s link(s) but joins namespace usages, each of which denotes one value",
				errBindingEnd, ctx.bindingText(binding), r.Text())
		}
	}
	return nil
}

// namespacedSubsetObjects is the objects a namespace usage takes from the usages
// subsetting it, as a composite collection takes its subsetting features' values
// (KerML 1.0 §7.3.4.4): their objects are members, optional subsetters with room and
// then anonymous objects make up the lower bound, and an abstract usage holds its
// concrete specializations' values alone. ok reports whether any usage subsets sym.
func (ctx *Context) namespacedSubsetObjects(sym *symbols.Symbol) ([]*Instance, bool, error) {
	if sym == nil || sym.OwnerScope == nil || !namespaceScope(sym.OwnerScope) {
		return nil, false, nil
	}
	decl, ok := sym.Decl.(*ast.Usage)
	if !ok || decl.Value != nil || ctx.model.semantics.IsVariationFeature(sym) {
		return nil, false, nil
	}
	if !isOccurrenceUsage(sym) && !objectFeature(sym) {
		return nil, false, nil
	}
	subs := ctx.namespaceSubsetters()[sym]
	if len(subs) == 0 {
		return nil, false, nil
	}
	if live, ok := ctx.liveOccurrences(sym); ok {
		return live, true, nil
	}
	if ctx.namespaceCollecting[sym] {
		return nil, true, fmt.Errorf("%w: usage %s subsets itself", ErrCyclicFeatureValue, SymbolText(sym))
	}
	ctx.namespaceCollecting[sym] = true
	defer delete(ctx.namespaceCollecting, sym)

	release := ctx.elementScope()
	var ids []int64
	var tail *requiredMembers
	fail := func(err error) ([]*Instance, bool, error) {
		if tail != nil {
			delete(ctx.occurrenceTails, sym)
			ctx.required = slices.DeleteFunc(ctx.required, func(e *requiredMembers) bool { return e == tail })
		}
		release()
		return nil, true, err
	}

	var contributed []*Instance
	var optional []*symbols.Symbol
	for _, sub := range subs {
		// A reference nothing supplies holds no object to contribute, and none is made for it.
		if unsupplied, err := ctx.unsuppliedReference(sub); err != nil {
			return fail(fmt.Errorf("subsetting usage %s of %s: %w", SymbolText(sub), SymbolText(sym), err))
		} else if unsupplied {
			continue
		}
		objs, err := ctx.denotedSubsetObjects(sub)
		// A valueless optional subsetter holding nothing of its own may still be filled.
		if err == nil && len(objs) == 0 && ctx.optionalValueless(sub) {
			optional = append(optional, sub)
			continue
		}
		if err != nil {
			return fail(fmt.Errorf("subsetting usage %s of %s: %w", SymbolText(sub), SymbolText(sym), err))
		}
		for _, inst := range objs {
			if !slices.ContainsFunc(contributed, func(o *Instance) bool { return o.ID == inst.ID }) {
				contributed = append(contributed, inst)
				ids = append(ids, inst.ID)
			}
		}
	}

	mult, _, defaulted := ctx.featureRange(sym, ctx.findOwnerType(sym))
	abstract := symbols.IsAbstract(sym)
	commit, rollback, drain := noJournal()
	// A reference holds the objects supplied to it alone: none is made to fill its lower bound.
	if !abstract && !decl.IsReference {
		count, err := ctx.lowerBoundCount(mult, len(contributed), fmt.Sprintf("usage %s", SymbolText(sym)))
		if err != nil {
			return fail(err)
		}
		// The collection's own fill is charged and made eagerly, or held as
		// required members past eagerLowerBound, as occurrencesOf holds them.
		lazy := ctx.holdsLazily(sym, count)
		if !lazy {
			if err := ctx.chargeElements(count); err != nil {
				return fail(err)
			}
		}
		mark := len(ctx.created)
		commit, rollback, drain = ctx.connectorJournal(sym)
		failWhole := func(err error) ([]*Instance, bool, error) {
			rollback()
			return fail(err)
		}
		var newObjs []*Instance
		for _, sub := range optional {
			if count == 0 {
				break
			}
			upper := ctx.featureMultiplicity(sub, ctx.findOwnerType(sub)).Upper
			spare := count
			if upper.Known && !upper.Infinite && upper.Value < spare {
				spare = upper.Value
			}
			// A lazily held fill is uncharged until now, so its optional subsetters
			// charge what they are about to make — an open upper bound refuses whole.
			if lazy {
				if err := ctx.chargeElements(spare); err != nil {
					ctx.abandonInstancesSince(mark)
					return failWhole(err)
				}
			}
			var filled []int64
			for i := int64(0); i < spare; i++ {
				inst, err := ctx.materialize(sub, 0, nil, "")
				if err != nil {
					ctx.abandonInstancesSince(mark)
					return failWhole(err)
				}
				filled = append(filled, inst.ID)
				newObjs = append(newObjs, inst)
				count--
			}
			if len(filled) > 0 {
				ctx.occurrences[sub] = filled
			}
		}
		if lazy {
			if count > 0 {
				seq, err := ctx.withRequired(nil, sym, nil, "", count)
				if err != nil {
					ctx.abandonInstancesSince(mark)
					return failWhole(err)
				}
				tail = seq.required
				ctx.recordOccurrenceTail(sym, tail)
				count = 0
			}
		}
		made, err := ctx.materializeMembers(sym, int(count), nil, "")
		if err != nil {
			ctx.abandonInstancesSince(mark)
			return failWhole(err)
		}
		newObjs = append(newObjs, made...)
		for _, inst := range newObjs {
			contributed = append(contributed, inst)
			ids = append(ids, inst.ID)
		}
		if err := ctx.startClassifierBehaviorsOf(newObjs, mark); err != nil {
			ctx.abandonInstancesSince(mark)
			return failWhole(err)
		}
	}
	var tailCount int64
	if tail != nil {
		tailCount = tail.count
	}
	// A usage stating and inheriting no multiplicity is held to one representative value,
	// against which the count its subsetters contribute is not judged (featureRange).
	if msg := mult.CountViolation(int64(len(contributed)) + tailCount); msg != "" && !defaulted {
		rollback()
		return fail(fmt.Errorf("usage %s: %w: %s", SymbolText(sym), ErrMultiplicityViolation, msg))
	}
	ctx.occurrences[sym] = ids
	commit()
	release()
	// Recorded and no longer collecting: the older behaviors a connector it made woke may
	// answer now, and read the usage.
	delete(ctx.namespaceCollecting, sym)
	if err := drain(); err != nil {
		return nil, true, err
	}
	return contributed, true, nil
}

// unsuppliedReference reports whether a namespace usage is a reference that no value,
// binding or subsetting supplies: it holds no object, and none is made for its bound.
func (ctx *Context) unsuppliedReference(sym *symbols.Symbol) (bool, error) {
	u, isUsage := sym.Decl.(*ast.Usage)
	if !isUsage || !u.IsReference || !isOccurrenceUsage(sym) {
		return false, nil
	}
	if ctx.namespaceValued(sym) || ctx.extractDefaultValue(sym) != nil {
		return false, nil
	}
	// An object an earlier read made for the reference is no supply: only what subsets it is.
	_, subsetted, err := ctx.namespacedSubsetObjects(sym)
	return err == nil && !subsetted, err
}

// namespaceValued reports whether a binding connector or a class of bound usages
// gives a namespace usage its value, so the model fixes what it holds.
func (ctx *Context) namespaceValued(sym *symbols.Symbol) bool {
	if _, ok := ctx.namespaceBindings[sym]; ok {
		return true
	}
	class, member := ctx.namespaceClassMember(sym)
	if class != nil {
		return true
	}
	_, ok := ctx.namespaceBindings[member]
	return member != nil && ok
}

// openDenotedValue reads a namespace usage of open count nothing binds as its subsetters'
// contributions (KerML 1.0 §7.3.4.4): closed where they meet the lower bound, else undetermined.
func (ctx *Context) openDenotedValue(sym *symbols.Symbol, mult semantics.Range) (val Value, decided bool, err error) {
	if _, exact := mult.Exactly(); exact || ctx.namespaceValued(sym) {
		return Value{}, false, nil
	}
	if ctx.namespaceCollecting[sym] {
		return Value{}, false, fmt.Errorf("%w: usage %s subsets itself", ErrCyclicFeatureValue, SymbolText(sym))
	}
	ctx.namespaceCollecting[sym] = true
	defer delete(ctx.namespaceCollecting, sym)
	var contributed []Value
	var ids []int64
	var atLeast int64
	add := func(insts []*Instance) error {
		for _, inst := range insts {
			if slices.Contains(ids, inst.ID) {
				continue
			}
			obj, err := ctx.objectValue(inst)
			if err != nil {
				return err
			}
			ids = append(ids, inst.ID)
			contributed = append(contributed, obj)
		}
		return nil
	}
	contribute := func(sym *symbols.Symbol) error {
		for _, sub := range ctx.namespaceSubsetters()[sym] {
			// A valueless optional usage nothing binds contributes what subsets it in turn, within
			// its own multiplicity: subsetting is transitive, and no object is made up for it.
			if ctx.optionalValueless(sub) && !ctx.namesObjects(sub) && !ctx.namespaceValued(sub) {
				objs, _, err := ctx.namespacedSubsetObjects(sub)
				if err != nil {
					return fmt.Errorf("subsetting usage %s: %w", SymbolText(sub), err)
				}
				if err := add(objs); err != nil {
					return err
				}
				continue
			}
			val, err := ctx.denotedValue(sub)
			if err != nil {
				return fmt.Errorf("subsetting usage %s: %w", SymbolText(sub), err)
			}
			if val.Kind == ValUndetermined {
				atLeast = max(atLeast, fewestOf(ctx.featureMultiplicity(sub, ctx.findOwnerType(sub))))
				val = sequenceOf(knownElementsOf(val))
			}
			if err := add(ctx.liveInstances(heldObjects(val))); err != nil {
				return err
			}
		}
		return nil
	}
	if err := contribute(sym); err != nil {
		return Value{}, false, err
	}
	// The count is closed only where both bounds are known and the contributions meet the lower one.
	if held := int64(len(contributed)); mult.Upper.Known && mult.Lower.Known && !mult.Lower.Infinite && max(atLeast, fewestOf(mult)) <= held {
		return Value{}, false, nil
	}
	feature := &EffectiveFeature{Name: sym.Name, Symbol: sym, Multiplicity: mult}
	open := &openPopulation{Stopped: true, Contributed: contributed, AtLeast: atLeast}
	return openCollectionValue(ctx.QualifiedName(sym), feature, open), true, nil
}

// denotedSubsetObjects is the objects a usage subsetting a namespace usage
// contributes: what it denotes, or what its declared value binds it to.
func (ctx *Context) denotedSubsetObjects(sym *symbols.Symbol) ([]*Instance, error) {
	if namespaceObjectUsage(sym) {
		val, err := ctx.namespaceObjectValue(sym)
		if err != nil {
			return nil, err
		}
		return ctx.liveInstances(heldObjects(val)), nil
	}
	return ctx.denotedObjects(sym)
}

// namespaceObjectValue is what the declared value of sym, a namespace usage of objects stating one, binds it to.
func (ctx *Context) namespaceObjectValue(sym *symbols.Symbol) (Value, error) {
	return newEvalContext(ctx, sym.OwnerScope).declaredValue(sym, sym.Decl.(*ast.Usage).Value)
}
