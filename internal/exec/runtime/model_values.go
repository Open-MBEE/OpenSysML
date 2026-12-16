package runtime

import (
	"slices"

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
	return ctx.withModelObject(root, func(object Value) {
		walk := modelWalk{ctx: ctx, root: root, object: object, visit: visit}
		walk.features(root, nil, []*symbols.Symbol{root})
	})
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
			value, found = read, true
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
	if err != nil || !found {
		return Value{}, err != nil, err
	}
	return read.Value, true, read.Err
}

// modelObjectRoot reports whether a root is read through an object: a definition,
// or a usage naming objects, as against a namespace-level attribute read by its value.
func (ctx *Context) modelObjectRoot(root *symbols.Symbol) bool {
	return root.Kind.IsDefinition() || ctx.namesOneObject(root) || ctx.namesObjects(root)
}

// modelFeatureAt is the valued attribute path names through root's structure, or nil.
func (ctx *Context) modelFeatureAt(root *symbols.Symbol, path []string) *symbols.Symbol {
	walk := modelWalk{ctx: ctx, root: root}
	typ := root
	for i, name := range path {
		feat, kind, ok := walk.member(typ, name)
		if !ok {
			return nil
		}
		composite := ctx.CompositeTypeOf(feat)
		if i == len(path)-1 {
			if composite == nil && valueUsage(kind) && feat.statesValue() {
				return feat.Symbol
			}
			return nil
		}
		if composite == nil || !structureUsage(kind) {
			return nil
		}
		typ = composite
	}
	return nil
}

// withModelObject runs read over the object root is read through: what a usage
// denotes, or for a definition an object made for the read and abandoned after it.
func (ctx *Context) withModelObject(root *symbols.Symbol, read func(object Value)) error {
	if !root.Kind.IsDefinition() {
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
}

// member is the feature of typ's shape read under name with the kind of usage it
// was first declared as; not ok for a library feature or one no usage declares.
func (w *modelWalk) member(typ *symbols.Symbol, name string) (*EffectiveFeature, ast.UsageKind, bool) {
	features := w.ctx.FeaturesOf(typ)
	for i := range features {
		feat := &features[i]
		if feat.Name != name {
			continue
		}
		kind, ok := w.declared(feat, typ)
		if !ok {
			continue
		}
		// A redefined feature is read under the name of what redefines it.
		if named, _ := w.ctx.shapeMember(typ, feat.Name); named == feat.Symbol {
			return feat, kind, true
		}
	}
	return nil, 0, false
}

// features visits the valued attributes of typ, reached from the root by path, and
// those of the structure typ composes; onPath are the types walked, none entered twice.
func (w *modelWalk) features(typ *symbols.Symbol, path []string, onPath []*symbols.Symbol) {
	for _, feat := range w.ctx.FeaturesOf(typ) {
		if w.stopped {
			return
		}
		usage, ok := w.declared(&feat, typ)
		if !ok {
			continue
		}
		// A redefined feature is read under the name of what redefines it.
		if named, _ := w.ctx.shapeMember(typ, feat.Name); named != feat.Symbol {
			continue
		}
		at := append(slices.Clone(path), feat.Name)
		if composite := w.ctx.CompositeTypeOf(&feat); composite != nil {
			if structureUsage(usage) && !slices.Contains(onPath, composite) {
				w.features(composite, at, append(slices.Clone(onPath), composite))
			}
			continue
		}
		if valueUsage(usage) && feat.statesValue() {
			w.read(at, feat.Symbol)
		}
	}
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

// read evaluates the feature at path as a feature chain from the root's object.
func (w *modelWalk) read(path []string, feature *symbols.Symbol) {
	segments := make([]ast.NameSegment, len(path))
	for i, name := range path {
		segments[i] = ast.NameSegment{Text: name, Chained: true}
	}
	end := w.ctx.beginRun()
	val, err := newEvalContext(w.ctx, DeclScope(w.root)).chainMemberValue(w.object, segments, w.ctx.QualifiedName(w.root))
	end()
	w.stopped = !w.visit(ModelValue{Path: path, Feature: feature, Value: val, Err: err})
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
