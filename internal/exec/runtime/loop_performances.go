package runtime

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A loop an action body reaches is a LoopAction performance of its own, held under the
// performing action's `loops` (Actions.sysml `loops : LoopAction[0..*] :> subactions`),
// and each iteration performs the loop's body as an occurrence held under the loop's
// `body` (`LoopAction::body`; ControlPerformances.kerml `LoopPerformance::body`).
const (
	loopsFQN           = "Actions::Action::loops"
	loopBodyFQN        = "Actions::LoopAction::body"
	whileLoopActionFQN = "Actions::WhileLoopAction"
	forLoopActionFQN   = "Actions::ForLoopAction"
)

// loopPerformer is a statement host whose loops are performances: an action body's,
// where the loop and each iteration of its body are objects of the run.
type loopPerformer interface {
	beginLoop(stmt lower.Loop, within *Instance) (*Instance, error)
}

// beginLoopPerformance begins the loop stmt reaches in frame as a performance held by within, the
// iteration of the loop it is nested in, else by the object around it; nil where neither holds one.
func (e *performances) beginLoopPerformance(frame *actionFrame, stmt lower.Loop, within *Instance) (*Instance, error) {
	// A loop node of a flow performs nothing but its loop: the frame is the loop's.
	_, loopNode := frame.decl().(*ast.WhileLoopActionNode)
	around := frame
	if loopNode {
		around = frame.parent
	}
	holder, err := e.performanceHolder(around, within)
	if holder == nil || err != nil {
		return nil, err
	}
	inst, err := e.ctx.holdLoop(holder, stmt)
	if inst == nil || err != nil {
		return nil, err
	}
	if loopNode {
		frame.occurrence = inst
	}
	return inst, nil
}

// performanceHolder is the object holding a performance begun in around: within, the
// iteration of the loop a statement reached it in, else the object around runs as.
func (e *performances) performanceHolder(around *actionFrame, within *Instance) (*Instance, error) {
	if within != nil {
		return within, nil
	}
	return e.frameObject(around)
}

// holdLoop begins the loop stmt as a performance holder holds under its `loops`, its
// `body` held empty until the first iteration; nil where holder has no such member.
func (ctx *Context) holdLoop(holder *Instance, stmt lower.Loop) (*Instance, error) {
	fqn := whileLoopActionFQN
	if stmt.Kind == ast.LoopFor {
		fqn = forLoopActionFQN
	}
	typ := ctx.librarySymbol(fqn)
	if typ == nil {
		return nil, nil
	}
	inst, err := ctx.holdKernelMember(holder, loopsFQN, typ)
	if inst == nil || err != nil {
		return nil, err
	}
	// The body is held from the start: `[]` until the first iteration, never refused.
	if _, err := ctx.kernelMemberHolding(inst, loopBodyFQN); err != nil {
		return nil, err
	}
	ctx.beginPerformanceLife(inst, ctx.newActivation())
	return inst, nil
}

// frameObject is the object the performance frame runs as: the occurrence the run
// performs for the root (none for a definition run on its own), the object held for a
// loop or a loop body, for a named node the occurrence its name holds on the object
// around it, and for any other node — a control node, a branch — the object around it.
func (e *performances) frameObject(frame *actionFrame) (*Instance, error) {
	switch {
	case frame == nil:
		return nil, nil
	case frame.occurrence != nil:
		return frame.occurrence, nil
	case frame == e.root || frame.parent == nil:
		return e.rootObject()
	}
	owner, err := e.frameObject(frame.parent)
	if owner == nil || err != nil {
		return nil, err
	}
	if _, ok := frame.decl().(*ast.Usage); !ok || frame.body {
		return owner, nil
	}
	// A named node begun before the run had an object takes its own now.
	if err := e.holdNodeOccurrence(frame, nil); err != nil {
		return nil, err
	}
	return frame.occurrence, nil
}

// rootObject is the occurrence the run performs, made now for a definition run on
// its own that has not denoted `this` yet and kept as the run's; nil where it has none to make.
func (e *performances) rootObject() (*Instance, error) {
	if e.occurrence != nil || e.thisOccurrence == nil {
		return e.occurrence, nil
	}
	occurrence, err := e.thisOccurrence()
	if err != nil {
		return nil, err
	}
	e.occurrence = occurrence
	return occurrence, nil
}

// kernelMemberHolding is the feature value owner holds the objects of the library
// member fqn under — a collection the object's type inherits (`loops`, `body`) — made
// empty, bound by the run, when the object holds none yet; nil where the type has no such member.
func (ctx *Context) kernelMemberHolding(owner *Instance, fqn string) (*FeatureValue, error) {
	lib := ctx.librarySymbol(fqn)
	if lib == nil {
		return nil, nil
	}
	sym, found := ctx.model.semantics.LookupMember(owner.Type, lib.Name)
	if !found || sym == nil || !sym.IsFeature() {
		return nil, nil
	}
	name := lib.Name
	if fv, ok := owner.FeatureValues[name]; ok {
		return fv, nil
	}
	feat := ctx.effectiveFeature(name, sym, owner.Type)
	fv := &FeatureValue{Feature: &feat, Values: ctx.collectionOf(&feat, nil), Materialized: true, Written: true}
	owner.FeatureValues[name] = fv
	ctx.indexFeatureSlot(owner, name, fv)
	ctx.noteProbeUndo(func() { delete(owner.FeatureValues, name) })
	return fv, nil
}

// holdKernelMember materializes an object of typ held by owner under the library member
// fqn names, appending it to what the member already holds; nil where the type has no
// such member.
func (ctx *Context) holdKernelMember(owner *Instance, fqn string, typ *symbols.Symbol) (*Instance, error) {
	fv, err := ctx.kernelMemberHolding(owner, fqn)
	if fv == nil || err != nil {
		return nil, err
	}
	name := fv.Feature.Name
	inst, err := ctx.materialize(typ, 0, owner, name)
	if err != nil {
		return nil, fmt.Errorf("hold %s of object #%d: %w", name, owner.ID, err)
	}
	return inst, ctx.appendHeld(fv, Value{Kind: ValInstance, Instance: inst.ID})
}

// appendHeld writes elem after what fv holds, as one write. A sequence grows into its
// spare storage, so a run appending one element at a time spends linear time and memory.
func (ctx *Context) appendHeld(fv *FeatureValue, elem Value) error {
	var held Value
	if fv.Materialized {
		held = fv.HeldValue()
	}
	var next Value
	if seq := held.Sequence(); seq != nil && seq.required == nil && !fv.Feature.HoldsSet {
		next = NewSequenceValue(seq.appended(elem))
	} else {
		elements, err := ctx.HeldElements(held)
		if err != nil {
			return err
		}
		next = ctx.collectionOf(fv.Feature, append(elements, elem))
	}
	ctx.noteProbeWrite(fv)
	endWrite := ctx.beginFeatureWrite(fv)
	before := ctx.beforeWrite(fv)
	fv.Value, fv.Values, fv.Materialized, fv.Written = Value{}, next, true, true
	ctx.afterWrite(fv, before)
	endWrite()
	return nil
}

// beginLoopPerformance begins the loop stmt as a performance of the host's, where
// the host performs its loops.
func (e *stmtEngine) beginLoopPerformance(stmt lower.Loop) (*Instance, error) {
	host, ok := e.host.(loopPerformer)
	if !ok {
		return nil, nil
	}
	return host.beginLoop(stmt, e.loopBody())
}

// beginLoopBody begins one iteration of the loop's body as an occurrence held under
// the loop performance's `body`, typed by the body action the loop declares, else
// by the library's body parameter; it begins at activation, with the iteration.
func (e *stmtEngine) beginLoopBody(loop *Instance, stmt lower.Loop, activation int64) (*Instance, error) {
	typ := e.loopBodySymbol(stmt)
	if typ == nil {
		return nil, nil
	}
	inst, err := e.ctx.holdKernelMember(loop, loopBodyFQN, typ)
	if inst == nil || err != nil {
		return nil, err
	}
	if stmt.BodyAction == nil {
		e.ctx.holdLoopBodyFeatures(inst, stmt)
	}
	e.ctx.beginPerformanceLife(inst, activation)
	return inst, nil
}

// holdLoopBodyFeatures holds on the body object of an unnamed loop body the steps that
// body declares: it is an action usage either way (SysML.xtext ActionBodyParameter).
func (ctx *Context) holdLoopBodyFeatures(body *Instance, stmt lower.Loop) {
	features := ctx.loopBodyFeatures(body.Type, stmt)
	for i := range features {
		feat := &features[i]
		if _, held := body.FeatureValues[feat.Name]; !held {
			fv := ctx.newFeatureValue(body, feat)
			body.FeatureValues[feat.Name] = fv
			ctx.indexFeatureSlot(body, feat.Name, fv)
		}
	}
}

// loopBodyFeatures are the steps the unnamed body of stmt declares, as members of typ; what
// else it declares stays in the frame the body's statements write, which the object would only copy.
func (ctx *Context) loopBodyFeatures(typ *symbols.Symbol, stmt lower.Loop) []EffectiveFeature {
	scope := stmt.Body.Scope
	if scope == nil {
		return nil
	}
	if cached, ok := ctx.model.bodyFeatures[scope]; ok {
		return cached
	}
	var features []EffectiveFeature
	seen := make(map[*symbols.Symbol]bool)
	scope.ForEachNamedMember(func(name string, sym *symbols.Symbol) bool {
		// A step registered under a short and a primary name is one feature, as in a type's
		// shape, held under the primary name where it declares one.
		if seen[sym] {
			return true
		}
		seen[sym] = true
		if sym.Decl != stmt.Node && sym.Kind.IsPerformance() && !ctx.model.semantics.FrameFeature(sym) {
			if sym.Name != "" {
				name = sym.Name
			}
			features = append(features, ctx.effectiveFeature(name, sym, typ))
		}
		return true
	})
	ctx.model.bodyFeatures[scope] = features
	return features
}

// loopBodySymbol is the action usage a loop declares as its body (`loop action body
// { … }`), else the library's `LoopAction::body` for a body declared without one.
func (e *stmtEngine) loopBodySymbol(stmt lower.Loop) *symbols.Symbol {
	if stmt.BodyAction != nil {
		return stmt.BodyAction
	}
	return e.ctx.librarySymbol(loopBodyFQN)
}

// loopBody is the object of the body iteration the engine's innermost loop is
// performing, nil where the loop runs without one.
func (e *stmtEngine) loopBody() *Instance {
	if n := len(e.loops); n > 0 {
		return e.loops[n-1].body
	}
	return nil
}
