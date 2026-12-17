package runtime

import (
	"errors"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ModelValue is one valued feature of the model, read where a root holds it.
type ModelValue struct {
	// Path names the features walked from the root, the last the feature read;
	// empty for a root that is itself the valued feature.
	Path []string
	// Feature is the declaration the value was read from.
	Feature *symbols.Symbol
	Value   Value
	// Err is why the value could not be evaluated; an undetermined Value is no error.
	Err error
}

// ModelRoot reports whether sym is a context ReadModelValues reads values in: a
// structure definition, or a structure or attribute usage a namespace declares.
func (ctx *Context) ModelRoot(sym *symbols.Symbol) bool {
	if sym == nil || sym.Decl == nil || ctx.libraryDeclared(sym) {
		return false
	}
	if sym.Kind.IsDefinition() {
		def, ok := sym.Decl.(*ast.Definition)
		return ok && structureDefinition(def.Kind)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || sym.OwnerScope == nil || !namespaceScope(sym.OwnerScope) {
		return false
	}
	return valueUsage(usage.Kind) || structureUsage(usage.Kind)
}

// DeclaredObjectUsage reports whether sym is a structure usage a namespace declares:
// one an object is made of, which holds the usages nested in it.
func (ctx *Context) DeclaredObjectUsage(sym *symbols.Symbol) bool {
	if !ctx.ModelRoot(sym) {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && structureUsage(usage.Kind)
}

// BoundObjects returns the objects a declared structure usage denotes when they are
// not one object made of its own: those its value binds, or the several a collection
// multiplicity holds, each required member made. Not bound for any other usage. open
// spells what the model leaves undetermined or what is no object: nothing can be
// validated of it, while objs are still the objects the usage certainly denotes.
func (ctx *Context) BoundObjects(sym *symbols.Symbol) (objs []*Instance, open string, bound bool, err error) {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Value == nil && !ctx.namesObjects(sym) {
		return nil, "", false, nil
	}
	val, err := ctx.EvalDeclaredValue(sym)
	if err != nil {
		return nil, "", true, err
	}
	var elements []Value
	if u := val.Undetermined(); u != nil {
		elements, open = u.knownValues(), FormatValue(val)
	} else {
		if val, err = ctx.heldInFull(val); err != nil {
			return nil, "", true, err
		}
		elements = elementsOf(val)
	}
	for _, elem := range elements {
		if elem.Kind != ValInstance {
			open = FormatValue(elem)
			continue
		}
		inst, held, err := ctx.reachedObject(elem.Instance)
		if err != nil {
			return nil, "", true, err
		}
		if !held {
			open = FormatValue(elem)
			continue
		}
		objs = append(objs, inst)
	}
	return objs, open, true, nil
}

// ModelRootNamed is the context sym names, itself or as an alias of one.
func (ctx *Context) ModelRootNamed(sym *symbols.Symbol) (*symbols.Symbol, bool) {
	if sym != nil && sym.Kind == symbols.SymbolAlias {
		if target, ok := ctx.resolveAliasTarget(sym); ok && target != nil {
			sym = target
		}
	}
	return sym, ctx.ModelRoot(sym)
}

// ReadModelValues visits, in declaration order, every valued attribute root holds at
// model level, itself or through its parts, until visit returns false.
func (ctx *Context) ReadModelValues(root *symbols.Symbol, visit func(ModelValue) bool) error {
	if !ctx.ModelRoot(root) {
		return nil
	}
	if !ctx.modelObjectRoot(root) {
		if usage, ok := root.Decl.(*ast.Usage); ok && usage.Value != nil && valueUsage(usage.Kind) {
			val, err := ctx.EvalDeclaredValue(root)
			visit(ModelValue{Feature: root, Value: val, Err: err})
		}
		return nil
	}
	var ended error
	err := ctx.withModelObject(root, func(object Value) {
		walk := modelWalk{ctx: ctx, root: root, object: object, visit: visit}
		walk.features(root, nil, []*symbols.Symbol{root}, nil)
		ended = walk.err
	})
	return errors.Join(err, ended)
}

// ReadModelValue reads the one valued attribute path names from root, as
// ReadModelValues visits it; not found when root's structure holds none there.
func (ctx *Context) ReadModelValue(root *symbols.Symbol, path []string) (value ModelValue, found bool, err error) {
	if len(path) == 0 || !ctx.ModelRoot(root) || !ctx.modelObjectRoot(root) {
		return ModelValue{}, false, nil
	}
	feature := ctx.modelFeatureAt(root, path)
	if feature == nil {
		return ModelValue{}, false, nil
	}
	err = ctx.withModelObject(root, func(object Value) {
		walk := modelWalk{ctx: ctx, root: root, object: object, visit: func(read ModelValue) bool {
			// An object is no value: one made for the read does not outlast it.
			value, found = read, read.Err != nil || !slices.ContainsFunc(elementsOf(read.Value), func(v Value) bool { return v.Kind == ValInstance })
			return false
		}}
		walk.read(path, feature)
	})
	return value, found, err
}

// modelMemberValue reads qn and the members chained after it as the model root
// qualifying it holds them, redefinitions applied. Not ok for an object's feature.
func (ec *EvalContext) modelMemberValue(at *program.Expr, qn *ast.QualifiedName, chained []ast.NameSegment) (Value, bool, error) {
	if !ec.modelLevel() || at == nil || qn.Global || len(qn.Parts) < 2 {
		return Value{}, false, nil
	}
	named, ok := partOf(at, len(qn.Parts)-2)
	if !ok {
		return Value{}, false, nil
	}
	root, ok := ec.ctx.ModelRootNamed(named)
	if !ok || !ec.ctx.modelObjectRoot(root) {
		return Value{}, false, nil
	}
	path := []string{qn.Parts[len(qn.Parts)-1].Text}
	for _, part := range chained {
		path = append(path, part.Text)
	}
	read, found, err := ec.ctx.ReadModelValue(root, path)
	// A context no object can be made of leaves the member to its own declaration.
	if err != nil || !found {
		return Value{}, false, nil
	}
	return read.Value, true, read.Err
}

// modelObjectRoot reports whether a root is read through an object: a definition,
// or a usage naming objects, as against a namespace-level attribute read by its value.
func (ctx *Context) modelObjectRoot(root *symbols.Symbol) bool {
	return root.Kind.IsDefinition() || ctx.namesOneObject(root) || ctx.namesObjects(root)
}

// modelFeatureAt is the valued attribute path names through root's structure, or nil.
// Below a feature holding a bound object the names are read from that object.
func (ctx *Context) modelFeatureAt(root *symbols.Symbol, path []string) *symbols.Symbol {
	walk := modelWalk{ctx: ctx, root: root}
	typ, pending := root, []pendingRedefinition(nil)
	for i, name := range path {
		members, carry := walk.members(typ, pending)
		at := slices.IndexFunc(members, func(m modelMember) bool { return m.feat.Name == name })
		if at < 0 {
			return nil
		}
		member := members[at]
		last := i == len(path)-1
		switch {
		case member.valued() && last && valueUsage(member.usage):
			return member.feat.Symbol
		case member.valued() && !last:
			// What it is bound to holds the rest, when its type has members to hold.
			if held, _ := walk.members(member.feat.Type, nil); member.feat.Type != nil && len(held) > 0 {
				return member.feat.Symbol
			}
			return nil
		case last || !member.composes():
			return nil
		}
		typ, pending = member.composite, pendingBelow(carry, &member)
	}
	return nil
}

// withModelObject runs read over the object root is read through: what a usage
// denotes, or for a definition an object made for the read and abandoned after it.
func (ctx *Context) withModelObject(root *symbols.Symbol, read func(object Value)) error {
	if !root.Kind.IsDefinition() {
		// One run, so every value read from the root spends the same step budget.
		defer ctx.beginRun()()
		object, err := ctx.denotedValue(root)
		if err != nil {
			return err
		}
		read(object)
		return nil
	}
	// A probe restores the objects made, their identities and the behaviors started.
	defer ctx.beginRun()()
	defer ctx.beginProbe()()
	prior, hadPrior := ctx.occurrences[root]
	defer func() {
		if hadPrior {
			ctx.occurrences[root] = prior
		} else {
			delete(ctx.occurrences, root)
		}
	}()
	mark := len(ctx.created)
	inst, err := ctx.materialize(root, 0, nil, "")
	if err != nil {
		return err
	}
	// Registered as an occurrence nothing asked for by name, so its features are
	// read through the model as a declared usage's are.
	ctx.occurrences[root] = []int64{inst.ID}
	if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
		return err
	}
	object, err := ctx.objectValue(inst)
	if err != nil {
		return err
	}
	read(object)
	return nil
}

// modelWalk reads the valued attributes of one root's structure.
type modelWalk struct {
	ctx     *Context
	root    *symbols.Symbol
	object  Value
	visit   func(ModelValue) bool
	stopped bool
	// err is why the walk ended before the structure was read through.
	err error
	// only names the one member read of the types the walk starts at, when not all.
	only string
	// seen are the paths read so far by a walk starting at objects of different
	// shapes, which reads each once across them; nil for any other walk.
	seen map[string]struct{}
}

// alreadyRead reports, and records, that path was read from another shape of the
// objects the walk starts at.
func (w *modelWalk) alreadyRead(path []string) bool {
	if w.seen == nil {
		return false
	}
	key := strings.Join(path, "\x00")
	_, seen := w.seen[key]
	w.seen[key] = struct{}{}
	return seen
}

// modelMember is one feature of a type on the walk, as the object reached there holds it.
type modelMember struct {
	// feat is the feature with the nested redefinitions reaching it applied.
	feat EffectiveFeature
	// redefines are the names feat is also read under, which a nested redefinition may name.
	redefines []string
	usage     ast.UsageKind
	composite *symbols.Symbol
}

// valued reports a feature holding the value bound to it rather than an object of its own.
func (m *modelMember) valued() bool {
	return m.composite == nil && m.feat.statesValue() && (valueUsage(m.usage) || structureUsage(m.usage))
}

// composes reports a feature holding an object of its own, whose features the walk
// reads below it: structure, or an attribute of a structured type.
func (m *modelMember) composes() bool {
	return m.composite != nil && (structureUsage(m.usage) || valueUsage(m.usage))
}

// members are the features of typ a model declares, each once under the name read,
// as an object of typ reached with the pending nested redefinitions holds them;
// carry are the redefinitions reaching below them (see Context.materialize).
func (w *modelWalk) members(typ *symbols.Symbol, pending []pendingRedefinition) (members []modelMember, carry []pendingRedefinition) {
	sem := w.ctx.model.semantics
	pending = slices.Clone(pending)
	for _, src := range append([]*symbols.Symbol{typ}, sem.MemberSources(typ)...) {
		for _, nr := range sem.NestedRedefinitionsOf(src) {
			if len(nr.Path) > 1 {
				pending = append(pending, pendingRedefinition{rest: nr.Path, sym: nr.Feature})
			}
		}
	}
	declared := w.ctx.FeaturesOf(typ)
	held := declared
	if len(pending) > 0 {
		held, carry = w.ctx.applyNestedRedefinitions(typ, declared, pending)
	}
	for i := range declared {
		usage, ok := w.declared(&declared[i], typ)
		if !ok {
			continue
		}
		// A redefined feature is read under the name of what redefines it.
		if named, _ := w.ctx.shapeMember(typ, declared[i].Name); named != declared[i].Symbol {
			continue
		}
		member := modelMember{feat: held[i], usage: usage, composite: w.ctx.CompositeTypeOf(&held[i])}
		for _, redefined := range w.ctx.redefinedFeatures(declared[i].Symbol, typ) {
			member.redefines = append(member.redefines, redefined.Name)
		}
		members = append(members, member)
	}
	return members, carry
}

// pendingBelow are the nested redefinitions carried to typ that apply to the object
// member holds: those naming it, each less that first segment.
func pendingBelow(carry []pendingRedefinition, member *modelMember) []pendingRedefinition {
	var out []pendingRedefinition
	for _, p := range carry {
		if len(p.rest) > 0 && (p.rest[0] == member.feat.Name || slices.Contains(member.redefines, p.rest[0])) {
			out = append(out, pendingRedefinition{rest: p.rest[1:], sym: p.sym})
		}
	}
	return out
}

// features visits the valued attributes of typ, reached from the root by path, and
// those of the structure typ composes; onPath are the types walked, none entered twice.
func (w *modelWalk) features(typ *symbols.Symbol, path []string, onPath []*symbols.Symbol, pending []pendingRedefinition) {
	// Charged to the root's run, so a structure too large to read ends the walk.
	if err := w.ctx.incrementStep(); err != nil {
		w.err, w.stopped = err, true
		return
	}
	members, carry := w.members(typ, pending)
	for i := range members {
		if w.stopped {
			return
		}
		member := &members[i]
		if len(path) == 0 && w.only != "" && member.feat.Name != w.only {
			continue
		}
		at := append(slices.Clone(path), member.feat.Name)
		below := func(typ *symbols.Symbol, pending []pendingRedefinition) {
			if !slices.Contains(onPath, typ) {
				w.features(typ, at, append(slices.Clone(onPath), typ), pending)
			}
		}
		switch {
		case member.valued():
			if w.alreadyRead(at) {
				continue
			}
			w.bound(at, onPath, member, below)
		case member.composes():
			if w.seen != nil && w.composed(at, onPath, member, below) {
				continue
			}
			below(member.composite, pendingBelow(carry, member))
		}
	}
}

// bound reads the value bound to member at path: an attribute's is visited, and the
// objects it is bound to, an attribute's or a part's, are read through by below.
func (w *modelWalk) bound(path []string, onPath []*symbols.Symbol, member *modelMember, below func(*symbols.Symbol, []pendingRedefinition)) {
	read, spent := w.eval(path, member.feat.Symbol)
	if read.Err == nil && w.boundObjects(path, onPath, read.Value, below) {
		return
	}
	// A part is no value to report: only what failed to bind it is.
	if valueUsage(member.usage) || read.Err != nil {
		w.stopped = !w.visit(read) || spent
	}
}

// composed reads through the objects member holds at path on a walk starting at
// objects of different shapes, whose own objects there may differ in turn: by those
// objects rather than by the type member declares, once for all the shapes holding
// member. Not read when they are not objects to read through, which leaves the type
// each shape declares to read by.
func (w *modelWalk) composed(path []string, onPath []*symbols.Symbol, member *modelMember, below func(*symbols.Symbol, []pendingRedefinition)) bool {
	key := strings.Join(path, "\x00")
	if _, read := w.seen[key]; read {
		return true
	}
	read, spent := w.eval(path, member.feat.Symbol)
	if read.Err != nil {
		w.seen[key] = struct{}{}
		w.stopped = !w.visit(read) || spent
		return true
	}
	if !w.boundObjects(path, onPath, read.Value, below) {
		return false
	}
	w.seen[key] = struct{}{}
	return true
}

// boundShape is one shape among the objects a feature is bound to: a type and the
// nested redefinitions reaching it, with the members an object of it holds.
type boundShape struct {
	typ     *symbols.Symbol
	pending []pendingRedefinition
	members []modelMember
}

// boundObjects reads through the objects value holds, reached by path, a chain
// reading across them: by their own features when they hold the same ones, else
// feature by feature, each read once across the objects holding it. Not read when
// value holds anything but objects, or objects with no member to read.
func (w *modelWalk) boundObjects(path []string, onPath []*symbols.Symbol, value Value, below func(*symbols.Symbol, []pendingRedefinition)) bool {
	var shapes []boundShape
	elems := elementsOf(value)
	// shaped is the shape of each object, by its place among shapes.
	shaped := make([]int, len(elems))
	held := false
	for i, elem := range elems {
		inst := w.ctx.instances[elem.Instance]
		if elem.Kind != ValInstance || inst == nil {
			return false
		}
		at := slices.IndexFunc(shapes, func(shape boundShape) bool { return sameShape(shape, inst) })
		if at < 0 {
			shape := boundShape{typ: inst.Type, pending: inst.nested}
			if shape.typ != nil {
				shape.members, _ = w.members(shape.typ, shape.pending)
			}
			held = held || len(shape.members) > 0
			shapes = append(shapes, shape)
			at = len(shapes) - 1
		}
		shaped[i] = at
	}
	if !held {
		return false
	}
	if len(shapes) == 1 {
		below(shapes[0].typ, shapes[0].pending)
		return true
	}
	var read []string
	for i := range shapes {
		for j := range shapes[i].members {
			name := shapes[i].members[j].feat.Name
			if w.stopped {
				return true
			}
			if slices.Contains(read, name) {
				continue
			}
			read = append(read, name)
			w.acrossHolders(path, onPath, shapes, elems, shaped, name)
		}
	}
	return true
}

// acrossHolders reads the feature called name, and what it composes, from the
// objects that hold it, in their order, each value named by the path reaching them;
// objects[i] is of shapes[shaped[i]].
func (w *modelWalk) acrossHolders(path []string, onPath []*symbols.Symbol, shapes []boundShape, objects []Value, shaped []int, name string) {
	holds := func(shape boundShape) bool {
		return slices.ContainsFunc(shape.members, func(m modelMember) bool { return m.feat.Name == name })
	}
	var holders []boundShape
	for _, shape := range shapes {
		if holds(shape) {
			holders = append(holders, shape)
		}
	}
	objects = slices.Clone(objects)
	kept := 0
	for i, object := range objects {
		if holds(shapes[shaped[i]]) {
			objects[kept] = object
			kept++
		}
	}
	objects = objects[:kept]
	object := sequenceOf(objects)
	if len(objects) == 1 {
		object = objects[0]
	}
	sub := modelWalk{ctx: w.ctx, root: w.root, object: object, only: name, seen: map[string]struct{}{}, visit: func(read ModelValue) bool {
		read.Path = append(slices.Clone(path), read.Path...)
		return w.visit(read)
	}}
	for _, shape := range holders {
		if sub.stopped {
			break
		}
		if !slices.Contains(onPath, shape.typ) {
			sub.features(shape.typ, nil, append(slices.Clone(onPath), shape.typ), shape.pending)
		}
	}
	w.stopped, w.err = sub.stopped, sub.err
}

// sameShape reports inst holding the features of shape: its type, reached by the
// same nested redefinitions.
func sameShape(shape boundShape, inst *Instance) bool {
	return shape.typ == inst.Type && slices.EqualFunc(shape.pending, inst.nested, func(x, y pendingRedefinition) bool {
		return x.sym == y.sym && slices.Equal(x.rest, y.rest)
	})
}

// declared is the kind of usage feat was first declared as, through the features
// it redefines; not ok for a library feature or one no usage declares.
func (w *modelWalk) declared(feat *EffectiveFeature, typ *symbols.Symbol) (ast.UsageKind, bool) {
	if feat.Symbol == nil || w.ctx.libraryDeclared(feat.Symbol) {
		return 0, false
	}
	usage, ok := feat.Symbol.Decl.(*ast.Usage)
	if !ok {
		return 0, false
	}
	kind := usage.Kind
	for _, redefined := range w.ctx.redefinedFeatures(feat.Symbol, typ) {
		if w.ctx.libraryDeclared(redefined) {
			return 0, false
		}
		if base, ok := redefined.Decl.(*ast.Usage); ok {
			kind = base.Kind
		}
	}
	return kind, true
}

// read evaluates the feature at path and visits its value.
func (w *modelWalk) read(path []string, feature *symbols.Symbol) {
	read, spent := w.eval(path, feature)
	w.stopped = !w.visit(read) || spent
}

// eval evaluates the feature at path as a feature chain from the root's object;
// spent when the run's budget is, which fails every later read alike.
func (w *modelWalk) eval(path []string, feature *symbols.Symbol) (read ModelValue, spent bool) {
	segments := make([]ast.NameSegment, len(path))
	for i, name := range path {
		segments[i] = ast.NameSegment{Text: name, Chained: true}
	}
	end := w.ctx.beginRun()
	val, err := newEvalContext(w.ctx, DeclScope(w.root)).chainMemberValue(w.object, segments, w.ctx.QualifiedName(w.root))
	end()
	spent = errors.Is(err, ErrStepLimitExceeded) || errors.Is(err, ErrInterrupted)
	return ModelValue{Path: path, Feature: feature, Value: val, Err: err}, spent
}

// valueUsage reports a usage kind that holds a data value rather than an object.
func valueUsage(kind ast.UsageKind) bool {
	return kind == ast.UsageAttribute || kind == ast.UsageEnumeration
}

// structureUsage reports a usage kind whose object composes features to read:
// structure, as against a behavior, whose features hold values only while it runs.
func structureUsage(kind ast.UsageKind) bool {
	switch kind {
	case ast.UsagePart, ast.UsageItem, ast.UsageOccurrence, ast.UsageIndividual, ast.UsagePort,
		ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation:
		return true
	}
	return false
}

// structureDefinition reports a definition kind whose objects are structure.
func structureDefinition(kind ast.DefinitionKind) bool {
	switch kind {
	case ast.DefPart, ast.DefItem, ast.DefOccurrence, ast.DefIndividual, ast.DefPort,
		ast.DefConnection, ast.DefInterface, ast.DefAllocation, ast.DefStruct, ast.DefClass, ast.DefAssoc:
		return true
	}
	return false
}
