package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ConnectorEnd is one end of a materialized connector: the name of the end
// feature it occupies, empty for an end the model leaves unnamed, and the value
// the end attaches to. The value is the connected feature itself — an object
// held at an end is the very object the connected feature holds, not a copy of
// it (KerML 1.0 §7.4.6) — so writing through one is read through the other.
type ConnectorEnd struct {
	Name string
	// Feature is the end's own declaration, when the model registers one: through
	// it the end's value is a value of every feature the end subsets.
	Feature *symbols.Symbol
	Value   Value
}

// participantEndName is the feature the ends of a connector occupy when they
// have no names of their own: `Links::Link::participant`, the ordered
// `[2..*]` feature every link's ends subset. A binary connector's `source` and
// `target` subset it in turn, so an object of a connector with any other arity
// holds its ends there.
const participantEndName = "participant"

// materializeConnectorFeatureValue fills a feature value that holds a connector usage: the
// objects it denotes, each with its ends attached to the features the `connect` clause names,
// resolved against the instance that owns the connector — one for a scalar usage, as many as
// the lower bound of its multiplicity for a collection (none for `[0..*]`).
func (ctx *Context) materializeConnectorFeatureValue(owner *Instance, fv *FeatureValue, name string) error {
	kept := owner.keptConnectors[fv]
	keep := func() {
		if len(kept) == 0 {
			return
		}
		// A probe discards the objects, so the identities are kept for the ones materialized after it.
		ctx.noteProbeUndo(func() { owner.keptConnectors[fv] = kept })
		delete(owner.keptConnectors, fv)
	}
	if !fv.Feature.Scalar() {
		return ctx.materializeConnectorCollection(owner, fv, name, kept, keep)
	}
	if held, err := owner.holdLedValue(ctx, fv, name); err != nil || held {
		return err
	}
	if held, err := owner.holdSubsetterObjects(ctx, fv, name); err != nil || held {
		return err
	}
	var id int64
	if len(kept) > 0 {
		id = kept[0]
	}
	err := ctx.materializeConnectorAs(owner, fv.Feature.Symbol, ctx.connectorBaseOf(fv.Feature), id, func(conn *Instance) {
		keep()
		fv.Value = Value{Kind: ValInstance, Instance: conn.ID}
		fv.Materialized = true
	})
	if err != nil {
		return err
	}
	return owner.holdSubsettersBeside(ctx, fv, name)
}

// materializeConnectorCollection fills a connector usage of collection multiplicity as a composite
// collection is filled: the connectors of the usages subsetting it are members, optional subsetters
// are filled before it makes connectors of its own for the rest of its lower bound (KerML 1.1
// §7.4.12), each attached as a scalar one is; held whole before any starts, abandoned whole on failure.
func (ctx *Context) materializeConnectorCollection(owner *Instance, fv *FeatureValue, name string, kept []int64, keep func()) error {
	mult := fv.Feature.Multiplicity
	release := ctx.elementScope()
	contributed, err := ctx.subsettingContributions(owner, name)
	if err != nil {
		release()
		return err
	}
	count, err := ctx.lowerBoundCount(mult, len(contributed), fmt.Sprintf("connector %q", name))
	if err != nil {
		release()
		return err
	}
	if err := ctx.chargeElements(count); err != nil {
		release()
		return err
	}
	mark := len(ctx.created)
	commit, rollback := ctx.beginJournal()
	endBoundary := ctx.beginRunBoundary()
	filled, undoFills, err := ctx.fillOptionalConnectorSubsetters(owner, name, int(count))
	fail := func(err error) error {
		fv.Values, fv.Materialized = Value{}, false
		undoFills()
		endBoundary()
		rollback()
		release()
		return err
	}
	if err != nil {
		return fail(err)
	}
	elements := append(make([]Value, 0, int64(len(contributed))+count), contributed...)
	conns := append(make([]*Instance, 0, count), filled...)
	for _, conn := range filled {
		elements = append(elements, Value{Kind: ValInstance, Instance: conn.ID})
	}
	own := ownKeptIdentities(kept, elements)
	base := ctx.connectorBaseOf(fv.Feature)
	for i := 0; i < int(count)-len(filled); i++ {
		var id int64
		if i < len(own) {
			id = own[i]
		}
		var conn *Instance
		if err := ctx.materializeConnectorStarting(owner, fv.Feature.Symbol, base, id, false, func(c *Instance) { conn = c }); err != nil {
			return fail(err)
		}
		conns = append(conns, conn)
		elements = append(elements, Value{Kind: ValInstance, Instance: conn.ID})
	}
	val := sequenceOf(elements)
	if err := ctx.checkDefault(owner, fv, name, &val, admitDeclared); err != nil {
		return fail(err)
	}
	keep()
	fv.Values = ctx.collectionOf(fv.Feature, elements)
	fv.Materialized = true
	fv.Assumed = count > 0 && mult.AdmitsMore(int64(len(elements)))
	fv.intrinsic = ctx.subsettersDeclared(owner, name)
	if err := ctx.startClassifierBehaviorsOf(conns, mark); err != nil {
		return fail(err)
	}
	endBoundary()
	commit()
	return ctx.runAttachedBehaviors()
}

// ownKeptIdentities is the identities a carried connector collection kept that none of the
// connectors it already holds took back: the subsetters' took theirs, these are its own, in order.
func ownKeptIdentities(kept []int64, held []Value) []int64 {
	own := make([]int64, 0, len(kept))
	for _, id := range kept {
		taken := false
		for _, v := range held {
			if held, ok := v.Object(); ok && held == id {
				taken = true
				break
			}
		}
		if !taken {
			own = append(own, id)
		}
	}
	return own
}

// connectorFillsFromSubsetted reports whether an optional connector usage holds connectors
// the collection it subsets makes up for its lower bound, as an optional part does.
func (ctx *Context) connectorFillsFromSubsetted(feat *EffectiveFeature) bool {
	lower := feat.Multiplicity.Lower
	return lower.Known && !lower.Infinite && lower.Value == 0 && ctx.model.semantics.IsConnectorObjectUsage(feat.Symbol)
}

// fillOptionalConnectorSubsetters gives the optional connector usages subsetting the collection
// `name` that state no value of their own and were not written up to n of the connectors it is short
// of, each attached by the subsetter's own clause and taking back the identity the subsetter kept;
// undo puts the subsetters' values back.
func (ctx *Context) fillOptionalConnectorSubsetters(owner *Instance, name string, n int) (made []*Instance, undo func(), err error) {
	type filled struct {
		fv     *FeatureValue
		before FeatureValue
		held   []Value
	}
	var fills []filled
	undo = func() {
		for _, fill := range fills {
			*fill.fv = fill.before
		}
	}
	for _, feat := range ctx.subsettingFeaturesOf(owner, name) {
		if n == 0 {
			break
		}
		if !ctx.connectorFillsFromSubsetted(&feat) {
			continue
		}
		fv, ok := owner.FeatureValues[feat.Name]
		if !ok || fv.Written || fv.BindingDerived || ctx.valueBinds(&feat) {
			continue
		}
		spare := n
		if upper := feat.Multiplicity.Upper; upper.Known && !upper.Infinite {
			if spare = int(upper.Value - ElementCount(fv.HeldValue())); spare > n {
				spare = n
			}
		}
		if spare <= 0 {
			continue
		}
		held, err := ctx.HeldElements(fv.HeldValue())
		if err != nil {
			return made, undo, err
		}
		kept, hadKept := owner.keptConnectors[fv]
		base := ctx.connectorBaseOf(&feat)
		for i := 0; i < spare; i++ {
			var id int64
			if i < len(kept) {
				id = kept[i]
			}
			var conn *Instance
			if err := ctx.materializeConnectorStarting(owner, feat.Symbol, base, id, false, func(c *Instance) { conn = c }); err != nil {
				return made, undo, err
			}
			made = append(made, conn)
			held = append(held, Value{Kind: ValInstance, Instance: conn.ID})
		}
		if hadKept {
			ctx.noteProbeUndo(func() { owner.keptConnectors[fv] = kept })
			delete(owner.keptConnectors, fv)
		}
		fills = append(fills, filled{fv: fv, before: *fv, held: held})
		n -= spare
	}
	for _, fill := range fills {
		ctx.noteProbeWrite(fill.fv)
		if fill.fv.Feature.Scalar() {
			fill.fv.Value = fill.held[0]
		} else {
			fill.fv.Values = ctx.collectionOf(fill.fv.Feature, fill.held)
		}
		fill.fv.Materialized, fill.fv.intrinsic = true, false
		ctx.invalidateDependents(fill.fv)
	}
	return made, undo, nil
}

// connectorBaseOf returns the type an object of a connector usage is
// materialized from: the definition it names, or the usage itself when it names
// none — an implicitly typed `interface iface connect a.p to b.q` (SysML v2
// §8.3.13) specializes a library connector whose declaration is indexed without
// a body, so the object carries the usage's own features and its ends.
func (ctx *Context) connectorBaseOf(feat *EffectiveFeature) *symbols.Symbol {
	if base := ctx.CompositeTypeOf(feat); base != nil {
		return base
	}
	return feat.Symbol
}

// connectorEndFeatures returns the end features an object of the connector
// usage typeSym carries beyond the ones declared, whose names declared holds.
// The ends of an implicitly typed connector are declared by the library
// connector it specializes, whose declaration is indexed without a body, so
// they are answered from the ends the usage attaches: `source` and `target` for
// a binary connector, `participant` for any other arity.
func (ctx *Context) connectorEndFeatures(typeSym *symbols.Symbol, declared map[string]bool) []EffectiveFeature {
	ends := ctx.model.semantics.ConnectorObjectEnds(typeSym)
	if len(ends) == 0 {
		return nil
	}
	var out []EffectiveFeature
	for _, end := range ends {
		name, mult := end.Name, singleValue()
		if name == "" {
			name, mult = participantEndName, participants(len(ends))
		}
		if declared[name] {
			continue
		}
		declared[name] = true
		out = append(out, EffectiveFeature{
			Name:         name,
			Symbol:       end.EndFeature,
			OwnerType:    typeSym,
			Multiplicity: mult,
		})
	}
	return out
}

// materializeConnector builds the object the connector usage connSym denotes in
// the context of owner, the instance whose features its ends name. base is the
// type the object is materialized from; keep receives the object once it is created whole.
func (ctx *Context) materializeConnector(owner *Instance, connSym, base *symbols.Symbol, keep func(*Instance)) error {
	return ctx.materializeConnectorAs(owner, connSym, base, 0, keep)
}

// materializeConnectorAs materializes a connector under the given identity, 0 for
// the next one the context hands out. The connector is created whole or not at
// all: a failure through the start of its behaviors undoes every write and
// message, and keep never sees it. Once kept, the older behaviors it woke answer;
// one of them failing is reported as its own, with the connector kept.
func (ctx *Context) materializeConnectorAs(owner *Instance, connSym, base *symbols.Symbol, id int64, keep func(*Instance)) error {
	return ctx.materializeConnectorStarting(owner, connSym, base, id, true, keep)
}

// connectorFeatureName returns the name owner holds the connector usage connSym
// under, so the nested redefinitions written on owner reach the connector's object.
func connectorFeatureName(owner *Instance, connSym *symbols.Symbol) string {
	if owner == nil {
		return ""
	}
	if fv := owner.FeatureValues[connSym.Name]; fv != nil && fv.Feature != nil && fv.Feature.Symbol == connSym {
		return connSym.Name
	}
	name := ""
	for held, fv := range owner.FeatureValues {
		if fv.Feature != nil && fv.Feature.Symbol == connSym && (name == "" || held < name) {
			name = held
		}
	}
	return name
}

// ownerFeatureValue is the feature value owner holds under feature, nil when it holds none.
func ownerFeatureValue(owner *Instance, feature string) *FeatureValue {
	if owner == nil || feature == "" {
		return nil
	}
	return owner.FeatureValues[feature]
}

// materializeConnectorStarting is materializeConnectorAs, its classifier behaviors started only
// when start is set: a namespace path records what the usage denotes first, then starts them.
func (ctx *Context) materializeConnectorStarting(owner *Instance, connSym, base *symbols.Symbol, id int64, start bool, keep func(*Instance)) error {
	attach := func(end semantics.ConnectorEndAttachment) (Value, error) {
		return ctx.attachConnectorEnd(owner, connSym, end)
	}
	return ctx.materializeConnectorAttaching(owner, connSym, base, id, start, attach, keep)
}

// materializeConnectorAttaching is materializeConnectorStarting with each end read by attach.
func (ctx *Context) materializeConnectorAttaching(owner *Instance, connSym, base *symbols.Symbol, id int64, start bool,
	attach func(semantics.ConnectorEndAttachment) (Value, error), keep func(*Instance)) error {
	ends := ctx.model.semantics.ConnectorObjectEnds(connSym)
	if len(ends) == 0 {
		return fmt.Errorf("%w: %s declares no end to attach", errConnectorEnd, connectorName(connSym))
	}

	// An end may name the connector itself, or another connector that names this
	// one back, which would attach ends forever.
	ownerID := int64(0)
	if owner != nil {
		ownerID = owner.ID
	}
	key := connectorRef{owner: ownerID, connector: connSym}
	if ctx.materializingConnectors[key] {
		return fmt.Errorf("%w: connector %s attaches to itself", ErrCyclicFeatureValue, connectorName(connSym))
	}
	ctx.materializingConnectors[key] = true
	defer delete(ctx.materializingConnectors, key)

	mark := len(ctx.created)
	commit, rollback := ctx.beginJournal()
	endBoundary := ctx.beginRunBoundary()
	abandon := func() {
		endBoundary()
		rollback()
	}
	feature := connectorFeatureName(owner, connSym)
	inst, err := ctx.materialize(base, id, owner, feature)
	if err != nil {
		abandon()
		return err
	}
	// Only a composite usage makes owner the object's home: a `ref connection` takes the
	// nested redefinitions written on owner, and is no portion that ends with it.
	if fv := ownerFeatureValue(owner, feature); fv == nil || fv.Feature == nil || !ctx.ownsHeld(fv.Feature) {
		inst.owner, inst.ownerFeature = nil, ""
	}

	var unnamed []Value
	ctx.behaviorRunDepth++
	for _, end := range ends {
		val, err := attach(end)
		if err != nil {
			ctx.behaviorRunDepth--
			abandon()
			return err
		}
		inst.Ends = append(inst.Ends, ConnectorEnd{Name: end.Name, Feature: end.Declared, Value: val})
		if !end.Named {
			unnamed = append(unnamed, val)
			continue
		}
		ctx.bindEndFeatureValue(inst, end, val)
	}
	ctx.behaviorRunDepth--
	if len(unnamed) > 0 {
		ctx.bindParticipants(inst, inst.Ends)
	}
	if start {
		if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
			abandon()
			return err
		}
	}
	endBoundary()
	commit()
	keep(inst)
	return ctx.runAttachedBehaviors()
}

// noJournal stands for a journal nothing opened: committing or rolling back has nothing to
// make durable or undo, and no behavior was woken that a drain could let answer.
func noJournal() (commit, rollback func(), drain func() error) {
	nothing := func() {
		// Nothing was opened, so there is nothing to commit or undo.
	}
	return nothing, nothing, func() error { return nil }
}

// connectorJournal opens a journal and a run boundary when sym is a connector usage, so what a
// namespace path does for it — attach, record, start — is undone whole on failure as a nested
// connector's is. commit makes it durable; drain, once the path's own guards are cleared, lets the
// older behaviors it woke answer, a failure of theirs their own. For any other usage all are no-ops.
func (ctx *Context) connectorJournal(sym *symbols.Symbol) (commit, rollback func(), drain func() error) {
	if !ctx.model.semantics.IsConnectorObjectUsage(sym) {
		return noJournal()
	}
	endBoundary := ctx.beginRunBoundary()
	commitJournal, rollbackJournal := ctx.beginJournal()
	commit = func() {
		endBoundary()
		commitJournal()
	}
	rollback = func() {
		endBoundary()
		rollbackJournal()
	}
	return commit, rollback, ctx.runAttachedBehaviors
}

// checkBoundConnectorEnds checks that the objects a binding makes the connector usage connSym
// denote attach as its own `connect` clause says; bound connectors attached differently conflict.
func (ctx *Context) checkBoundConnectorEnds(connSym *symbols.Symbol, objs []*Instance) error {
	if !ctx.model.semantics.IsConnectorObjectUsage(connSym) {
		return nil
	}
	ends := ctx.model.semantics.ConnectorObjectEnds(connSym)
	for _, inst := range objs {
		if len(inst.Ends) != len(ends) {
			return fmt.Errorf("%s attaches %d ends, the object bound to it holds %d", connectorName(connSym), len(ends), len(inst.Ends))
		}
		for i, end := range ends {
			val, err := ctx.attachConnectorEnd(nil, connSym, end)
			if err != nil {
				return err
			}
			if !valueIdentical(val, inst.Ends[i].Value) {
				name := end.Name
				if name == "" {
					name = fmt.Sprintf("#%d", i+1)
				}
				return fmt.Errorf("end %s of %s attaches to another feature than the object bound to it", name, connectorName(connSym))
			}
		}
	}
	return nil
}

// attachConnectorEnd evaluates what one end attaches to against the instance
// owning the connector, so the end holds the connected feature of that very
// object. An end naming nothing reachable is reported with its location: a
// connector that cannot be attached is no connector.
func (ctx *Context) attachConnectorEnd(owner *Instance, connSym *symbols.Symbol, end semantics.ConnectorEndAttachment) (Value, error) {
	if end.Attachment == nil {
		return Value{}, ctx.connectorEndError(connSym, end, errors.New("names no feature"))
	}
	// An inherited end names features where the redefined usage declares it.
	scope := connSym.OwnerScope
	if origin := ctx.model.semantics.ConnectorEndsOrigin(connSym); origin != nil {
		scope = origin.OwnerScope
	}
	if owner == nil && (scope == nil || !namespaceScope(scope)) {
		return Value{}, ctx.connectorEndError(connSym, end, errors.New("no object owns the connector"))
	}
	if scope == nil {
		scope = owner.Type.OwnerScope
	}
	return ctx.readConnectorEnd(NewEvalContextIn(ctx, scope, owner), connSym, end)
}

// readConnectorEnd evaluates what one end attaches to in ec, the environment its names are read in.
func (ctx *Context) readConnectorEnd(ec *EvalContext, connSym *symbols.Symbol, end semantics.ConnectorEndAttachment) (Value, error) {
	defer ec.beginStep()()
	// An indexed end holds the one element its index selects, read as the
	// `#(` expression it was written as, so an index that selects nothing
	// is the expression's error.
	read := end.Attachment
	if end.Selection != nil {
		read = end.Selection
	}
	val, err := ec.Eval(read)
	if err != nil {
		return Value{}, ctx.connectorEndError(connSym, end, err)
	}
	if val.Kind == ValInvalid {
		return Value{}, ctx.connectorEndError(connSym, end, errors.New("holds no value"))
	}
	return val, nil
}

// bindEndFeatureValue writes an attached end into the feature value named after the end feature,
// adding the feature value when the object carries none: the ends of an implicitly typed
// connector are declared by a library connector, indexed without its body.
func (ctx *Context) bindEndFeatureValue(inst *Instance, end semantics.ConnectorEndAttachment, val Value) {
	fv, ok := inst.FeatureValues[end.Name]
	if !ok {
		fv = &FeatureValue{Feature: &EffectiveFeature{
			Name:         end.Name,
			Symbol:       end.EndFeature,
			OwnerType:    inst.Type,
			Multiplicity: singleValue(),
		}}
		inst.FeatureValues[end.Name] = fv
		ctx.indexFeatureSlot(inst, end.Name, fv)
	}
	ctx.noteProbeWrite(fv)
	fv.Value = val
	fv.Values = Value{}
	fv.Materialized = true
}

// bindParticipants writes every end into the participant feature value, in declaration
// order, for a connector whose ends have no names of their own: that feature is
// where a link holds the things it relates.
func (ctx *Context) bindParticipants(inst *Instance, ends []ConnectorEnd) {
	seq := NewSequence()
	for _, end := range ends {
		seq.Append(end.Value)
	}
	fv, ok := inst.FeatureValues[participantEndName]
	if !ok {
		fv = &FeatureValue{Feature: &EffectiveFeature{
			Name:         participantEndName,
			OwnerType:    inst.Type,
			Multiplicity: participants(len(ends)),
		}}
		inst.FeatureValues[participantEndName] = fv
	}
	ctx.noteProbeWrite(fv)
	fv.Value = Value{}
	fv.Values = NewSequenceValue(seq)
	fv.Materialized = true
}

// singleValue is the multiplicity of a feature holding one value, which an end
// of a connector does.
func singleValue() semantics.Range {
	return semantics.Range{
		Lower: semantics.Bound{Value: 1, Known: true},
		Upper: semantics.Bound{Value: 1, Known: true},
	}
}

// participants is the multiplicity of the participant feature of a connector
// with n ends: the ends it has, and no upper bound, as the library declares.
func participants(n int) semantics.Range {
	return semantics.Range{
		Lower: semantics.Bound{Value: int64(n), Known: true},
		Upper: semantics.Bound{Known: true, Infinite: true},
	}
}

// OwnedConnectors returns the connectors the instance owns that no feature names —
// an anonymous `connect a.p to b.q` member — materializing each once, in
// declaration order. A named connector is reached through its feature value instead.
func (inst *Instance) OwnedConnectors(ctx *Context) ([]*Instance, error) {
	defer ctx.beginRun()()
	members := ctx.anonymousConnectorsOf(inst.types())
	keys := anonymousKeys(members)
	inst.holdAnonymous(ctx, len(members))
	for i, member := range members {
		if inst.anonymous[i] != 0 {
			continue
		}
		if _, err := inst.materializeAnonymousConnector(ctx, i, member, keys[i]); err != nil {
			return nil, err
		}
	}
	return inst.anonymousConnectors(ctx)
}

// ownedConnection is a connection, interface or allocation an object owns that no
// feature names, by its place among the object's anonymous connectors.
type ownedConnection struct {
	owner  *Instance
	index  int
	member *symbols.Symbol
	key    anonymousKey
}

// ownedConnections lists the connections, interfaces and allocations the instance owns
// that no feature names, in declaration order, making none. A binding or succession is
// no object whose type asserts anything: what it states is checked where it is declared.
func (inst *Instance) ownedConnections(ctx *Context) []ownedConnection {
	members := ctx.anonymousConnectorsOf(inst.types())
	keys := anonymousKeys(members)
	inst.holdAnonymous(ctx, len(members))
	var out []ownedConnection
	for i, member := range members {
		if usage, ok := member.Decl.(*ast.Usage); ok && structureUsage(usage.Kind) {
			out = append(out, ownedConnection{owner: inst, index: i, member: member, key: keys[i]})
		}
	}
	return out
}

// made reports whether the connection is already materialized.
func (c ownedConnection) made() bool {
	return c.owner.anonymous[c.index] != 0
}

// object is the connection's object, materialized once.
func (c ownedConnection) object(ctx *Context) (*Instance, error) {
	defer ctx.beginRun()()
	if !c.made() {
		return c.owner.materializeAnonymousConnector(ctx, c.index, c.member, c.key)
	}
	conn, ok := ctx.Instance(c.owner.anonymous[c.index])
	if !ok {
		return nil, fmt.Errorf("the unnamed %s no longer exists", c.member.Notation())
	}
	return conn, nil
}

// materializeAnonymousConnector materializes the instance's i-th anonymous
// connector, member, under the identity a carry-over kept for its declaration, key,
// if any. The connector is returned along with the failure of an older behavior answering it.
func (inst *Instance) materializeAnonymousConnector(ctx *Context, i int, member *symbols.Symbol, key anonymousKey) (*Instance, error) {
	kept := inst.keptIdentity(key)
	var conn *Instance
	err := ctx.materializeConnectorAs(inst, member, member, kept, func(c *Instance) {
		conn = c
		// A probe discards the object, so the identity is kept for the one materialized after it.
		ctx.noteProbeUndo(func() {
			if i < len(inst.anonymous) {
				inst.anonymous[i] = 0
			}
			if kept != 0 {
				inst.keepAnonymousIdentity(key, kept)
			}
		})
		inst.anonymous[i] = conn.ID
		inst.dropKeptIdentity(key)
	})
	return conn, err
}

// anonymousKey identifies an anonymous connector declaration across re-analyses:
// how it is written, and its rank among siblings written identically.
type anonymousKey struct {
	decl string
	rank int
}

// keptAnonymous is the identity the object of an anonymous connector declaration
// had before a carry-over, which the one materialized again takes back.
type keptAnonymous struct {
	key anonymousKey
	id  int64
}

// anonymousKeys keys the anonymous connector declarations, in their order.
func anonymousKeys(members []*symbols.Symbol) []anonymousKey {
	keys := make([]anonymousKey, len(members))
	ranks := make(map[string]int, len(members))
	for i, member := range members {
		decl := ast.Dump(member.Decl)
		keys[i] = anonymousKey{decl: decl, rank: ranks[decl]}
		ranks[decl]++
	}
	return keys
}

// MaterializedConnectors returns the anonymous connectors the instance has
// already materialized, none when they were never asked for; it materializes nothing.
func (inst *Instance) MaterializedConnectors(ctx *Context) []*Instance {
	if inst.anonymous == nil {
		return nil
	}
	conns, _ := inst.anonymousConnectors(ctx)
	return conns
}

// KeptConnectorIDs returns the identities of the connectors a carry-over set
// aside for the instance to materialize again, anonymous and named, ascending.
func (inst *Instance) KeptConnectorIDs() []int64 {
	ids := make([]int64, 0, len(inst.keptAnonymous)+len(inst.keptConnectors))
	for _, kept := range inst.keptAnonymous {
		ids = append(ids, kept.id)
	}
	for _, kept := range inst.keptConnectors {
		ids = append(ids, kept...)
	}
	slices.Sort(ids)
	return ids
}

// RestoreConnector materializes again the connector a carry-over set aside under id,
// which takes that identity back; nil when the instance kept no such identity. A
// connector returned along with an error is kept: an older behavior failed answering it.
func (inst *Instance) RestoreConnector(ctx *Context, id int64) (*Instance, error) {
	if id == 0 {
		return nil, nil
	}
	for _, kept := range inst.keptAnonymous {
		if kept.id == id {
			return inst.restoreAnonymousConnector(ctx, kept.key)
		}
	}
	for name, fv := range inst.FeatureValues {
		if !slices.Contains(inst.keptConnectors[fv], id) {
			continue
		}
		_, err := inst.GetFeatureValue(ctx, name)
		conn, _ := ctx.Instance(id)
		return conn, err
	}
	return nil, nil
}

// restoreAnonymousConnector materializes the instance's anonymous connector
// declared as key alone, leaving its siblings and the identities kept for them as
// they are; nil when the declarations as they are now have no such one.
func (inst *Instance) restoreAnonymousConnector(ctx *Context, key anonymousKey) (*Instance, error) {
	defer ctx.beginRun()()
	members := ctx.anonymousConnectorsOf(inst.types())
	i := slices.Index(anonymousKeys(members), key)
	if i < 0 {
		return nil, nil
	}
	inst.holdAnonymous(ctx, len(members))
	return inst.materializeAnonymousConnector(ctx, i, members[i], key)
}

// holdAnonymous gives the instance a slot per anonymous connector declared, n of
// them, 0 standing for one not materialized yet. A probe leaves the slots as found.
func (inst *Instance) holdAnonymous(ctx *Context, n int) {
	if inst.anonymous != nil && len(inst.anonymous) >= n {
		return
	}
	prior := inst.anonymous
	ctx.noteProbeUndo(func() { inst.anonymous = prior })
	inst.anonymous = make([]int64, n)
	copy(inst.anonymous, prior)
}

// keepAnonymous sets aside, for a carry-over from prev where the instance was of prevTypes,
// the anonymous connector identities by declaration; one whose declaration is gone is dropped.
func (inst *Instance) keepAnonymous(ctx, prev *Context, prevTypes []*symbols.Symbol) {
	if inst.anonymous == nil && len(inst.keptAnonymous) == 0 {
		return
	}
	prevKeys := anonymousKeys(prev.anonymousConnectorsOf(prevTypes))
	for i, id := range inst.anonymous {
		if id != 0 && i < len(prevKeys) {
			inst.keepAnonymousIdentity(prevKeys[i], id)
		}
	}
	inst.anonymous = nil
	now := anonymousKeys(ctx.anonymousConnectorsOf(inst.types()))
	inst.keptAnonymous = slices.DeleteFunc(inst.keptAnonymous, func(kept keptAnonymous) bool {
		return !slices.Contains(now, kept.key)
	})
}

// keepAnonymousIdentity sets id aside as the identity the anonymous connector
// declared as key had, replacing any kept for that declaration before.
func (inst *Instance) keepAnonymousIdentity(key anonymousKey, id int64) {
	inst.dropKeptIdentity(key)
	inst.keptAnonymous = append(inst.keptAnonymous, keptAnonymous{key: key, id: id})
}

// dropKeptIdentity forgets the identity kept for the anonymous connector declared as key.
func (inst *Instance) dropKeptIdentity(key anonymousKey) {
	inst.keptAnonymous = slices.DeleteFunc(inst.keptAnonymous, func(kept keptAnonymous) bool {
		return kept.key == key
	})
}

// keptIdentity returns the identity the anonymous connector declared as key had
// before a carry-over, 0 when it had none.
func (inst *Instance) keptIdentity(key anonymousKey) int64 {
	for _, kept := range inst.keptAnonymous {
		if kept.key == key {
			return kept.id
		}
	}
	return 0
}

// anonymousConnectors returns the objects the instance's anonymous connectors
// materialized to, skipping those not materialized yet and dropping any the
// context no longer holds.
func (inst *Instance) anonymousConnectors(ctx *Context) ([]*Instance, error) {
	out := make([]*Instance, 0, len(inst.anonymous))
	for _, id := range inst.anonymous {
		if id == 0 {
			continue
		}
		if conn, ok := ctx.Instance(id); ok {
			out = append(out, conn)
		}
	}
	return out, nil
}

// anonymousConnectors returns the connector usages an object of typeSym owns
// that declare no name, which are members of it all the same: `connect a.p to
// b.q;` joins its ends whether or not it is named. A usage is instantiated from
// what types it, so the declarations searched are typeSym's own and those of the
// types it specializes, most specific first.
func (ctx *Context) anonymousConnectors(typeSym *symbols.Symbol) []*symbols.Symbol {
	return ctx.anonymousConnectorsAs(typeSym, anonymousConnectorSymbol)
}

// anonymousConnectorsAs is anonymousConnectors with the symbol standing for each
// declaration given by symbolOf.
func (ctx *Context) anonymousConnectorsAs(typeSym *symbols.Symbol, symbolOf func(*symbols.Symbol, *ast.Usage) *symbols.Symbol) []*symbols.Symbol {
	if typeSym == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, decl := range append([]*symbols.Symbol{typeSym}, ctx.model.semantics.AllSupertypes(typeSym)...) {
		// A library supertype states the metamodel frame every element
		// specializes, not the model's own connections.
		if decl != typeSym && ctx.libraryDeclared(decl) {
			continue
		}
		for _, member := range lower.UnwrappedDeclMembers(decl.Decl) {
			usage, ok := member.(*ast.Usage)
			if !ok || usage.Ident.Declared() {
				continue
			}
			// A succession or transition carries ends too, and relates its ends in
			// time rather than joining them, so it is no connector to materialize.
			sym := symbolOf(decl, usage)
			if len(ctx.model.semantics.ConnectorObjectEnds(sym)) < 2 {
				continue
			}
			out = append(out, sym)
		}
	}
	return out
}

// anonymousConnectorSymbol returns a symbol standing for an anonymous connector
// declared in typeSym's body. An unnamed declaration is registered under no
// name, so the symbol is built here — it carries the declaration, the scope it
// was written in and the file it came from, which is what resolving its ends and
// reporting them needs.
func anonymousConnectorSymbol(typeSym *symbols.Symbol, usage *ast.Usage) *symbols.Symbol {
	kind := symbols.SymbolConnectionUsage
	switch usage.Kind {
	case ast.UsageInterface:
		kind = symbols.SymbolInterfaceUsage
	case ast.UsageAllocation:
		kind = symbols.SymbolAllocationUsage
	case ast.UsageFlow:
		kind = symbols.SymbolFlowUsage
		if usage.IsSuccessionFlow() {
			kind = symbols.SymbolSuccessionFlowUsage
		}
	case ast.UsageBinding:
		kind = symbols.SymbolBindingUsage
	}
	return &symbols.Symbol{
		Kind:       kind,
		Decl:       usage,
		OwnerScope: typeSym.Scope,
		DocName:    typeSym.DocName,
		DeclSpan:   usage.Span(),
	}
}

// connectorName names a connector for an error message: its declared name, or
// the kind of connector it is when it declares none.
func connectorName(sym *symbols.Symbol) string {
	if sym == nil {
		return "connector"
	}
	if sym.Named() {
		return sym.Name
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Keyword != "" {
		return "anonymous " + usage.Keyword
	}
	return "anonymous connector"
}

// connectorEndError reports a connector end that cannot be attached to what it
// names, carrying where the end was written so the model can be corrected.
type connectorEndError struct {
	Connector string // the connector as declared
	End       string // the feature the end names, as written
	Location  string // file and position of the end
	Err       error  // why the end could not be attached
}

func (e *connectorEndError) Error() string {
	where := ""
	if e.Location != "" {
		where = " at " + e.Location
	}
	return fmt.Sprintf("%s: %s end %q%s: %v", errConnectorEnd, e.Connector, e.End, where, e.Err)
}

func (e *connectorEndError) Unwrap() error { return e.Err }

// endText renders the feature an end names as it was written, for a message.
func endText(node ast.Node) string {
	if ix, ok := node.(*ast.IndexExpr); ok && !ix.Bracket {
		return endText(ix.Operand) + "#(" + exprText(ix.Index) + ")"
	}
	if chain, ok := node.(*ast.FeatureChainExpr); ok {
		return endText(chain.Operand) + "." + ast.SimpleName(chain.Member)
	}
	qn := ast.AsQualifiedName(node)
	if qn == nil {
		return ""
	}
	parts := make([]string, len(qn.Parts))
	for i, part := range qn.Parts {
		parts[i] = part.Text
	}
	return strings.Join(parts, ".")
}

// Is reports that this error is an errConnectorEnd, so a caller can test for
// the condition without knowing which end of which connector failed.
func (e *connectorEndError) Is(target error) bool { return target == errConnectorEnd }

// connectorEndError builds the diagnostic for an end that cannot be attached.
func (ctx *Context) connectorEndError(connSym *symbols.Symbol, end semantics.ConnectorEndAttachment, cause error) error {
	written := endText(end.Attachment)
	if end.Selection != nil {
		written = endText(end.Selection)
	}
	if written == "" {
		written = end.Name
	}
	file := ""
	if connSym != nil {
		file = connSym.DocName
	}
	span := source.Span{}
	if end.End != nil {
		span = end.End.Span()
	}
	return &connectorEndError{
		Connector: connectorName(connSym),
		End:       written,
		Location:  ctx.sourceLocation(file, span),
		Err:       cause,
	}
}

// performedConnector reads a connection usage a behavior being performed declares as the
// performance's own connectors, its lower bound attached on first read to what its ends name there.
func (ec *EvalContext) performedConnector(sym *symbols.Symbol) (Value, bool, error) {
	ctx := ec.ctx
	if sym == nil || sym.OwnerScope == nil || !ctx.model.semantics.IsConnectorObjectUsage(sym) {
		return Value{}, false, nil
	}
	var perf *actionFrame
	for i := len(ec.frames) - 1; i >= 0 && perf == nil; i-- {
		if f := ec.frames[i].perf; f != nil && ctx.performanceDeclares(f, sym) {
			perf = f
		}
	}
	if perf == nil {
		return Value{}, false, nil
	}
	// A performance run as an occurrence already holding the connection reads the occurrence's.
	if perf.parent == nil {
		if val, ok, err := ec.performanceFeatureOf(sym); ok || err != nil {
			return val, true, err
		}
	}
	// Held in the performance's own data, a parent's read of the step and a held image carry it.
	if val, ok, err := ctx.readBodyValue(perf.cells, perf.data, sym.Name); ok || err != nil {
		return val, true, err
	}
	mult := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym))
	scope := sym.OwnerScope
	if origin := ctx.model.semantics.ConnectorEndsOrigin(sym); origin != nil && origin.OwnerScope != nil {
		scope = origin.OwnerScope
	}
	attach := func(end semantics.ConnectorEndAttachment) (Value, error) {
		if end.Attachment == nil {
			return Value{}, ctx.connectorEndError(sym, end, errors.New("names no feature"))
		}
		return ctx.readConnectorEnd(ec.evalIn(scope), sym, end)
	}
	count, err := ctx.lowerBoundCount(mult, 0, SymbolText(sym))
	if err != nil {
		return Value{}, true, err
	}
	release := ctx.elementScope()
	if err := ctx.chargeElements(count); err != nil {
		release()
		return Value{}, true, err
	}
	mark := len(ctx.created)
	commit, rollback := ctx.beginJournal()
	fail := func(err error) (Value, bool, error) {
		rollback()
		ctx.abandonInstancesSince(mark)
		release()
		return Value{}, true, err
	}
	elements := make([]Value, 0, count)
	for range count {
		var conn *Instance
		if err := ctx.materializeConnectorAttaching(nil, sym, sym, 0, true, attach, func(c *Instance) { conn = c }); err != nil {
			return fail(err)
		}
		val, err := ctx.objectValue(conn)
		if err != nil {
			return fail(err)
		}
		elements = append(elements, val)
	}
	commit()
	val := sequenceOf(elements)
	if one, _ := mult.HasBounds(1, 1); one {
		val = elements[0]
	}
	ctx.writeBodyValue(perf.cells, perf.data, sym.Name, val)
	return val, true, nil
}

// performanceDeclares reports whether perf performs the behavior declaring sym, or one inheriting it.
func (ctx *Context) performanceDeclares(perf *actionFrame, sym *symbols.Symbol) bool {
	if perf.scope == nil || perf.scope == sym.OwnerScope {
		return perf.scope != nil
	}
	performed, declaring := perf.scope.Owner(), sym.OwnerScope.Owner()
	return performed != nil && declaring != nil && ctx.model.semantics.Conforms(performed, declaring)
}
