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
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// errUnroutableSend is returned when a `send … via p` reaches no end able to
// receive it: p is joined to nothing, or only to ends whose flow features carry
// outward. It lives here rather than in errors.go because routing is the only
// thing that raises it.
var errUnroutableSend = errors.New("send reaches no receiving port")

// errSendViaUnknownPort reports a routed send naming no sender port.
var errSendViaUnknownPort = errors.New("send via names no port of the sender")

// errSendPortTypeMismatch reports a typed receiving port rejecting a message.
var errSendPortTypeMismatch = errors.New("send message type is not carried by the receiving port")

// errUnreachableSendReceiver reports a routed receiver that cannot be resolved.
var errUnreachableSendReceiver = errors.New("send receiver is unreachable")

// errSendTargetNotObject reports an addressed send whose target holds no object:
// a binding of the sending behavior holding none, or a receiver expression
// yielding none.
var errSendTargetNotObject = errors.New("send target holds no object")

// sendTargetValueError gives the bound target that holds no object, and what it holds.
type sendTargetValueError struct {
	Target string // the target as written
	Name   string // the binding leading it
	Value  string // what the binding holds, formatted
}

func (e *sendTargetValueError) Error() string {
	return fmt.Sprintf("%s: %q holds %s, which is no object to address %q to",
		errSendTargetNotObject, e.Name, e.Value, e.Target)
}

func (e *sendTargetValueError) Unwrap() error { return errSendTargetNotObject }

// unboundViaReferenceError gives the reference feature leading a via or connector-end
// path that nothing gave a value, so the path names no port.
type unboundViaReferenceError struct {
	Path  string // the path as written
	Name  string // the reference leading it
	cause error
}

func (e *unboundViaReferenceError) Error() string {
	return fmt.Sprintf("%s: reference %q is bound to no object, so %q names no port",
		errUninitializedFeatureValue, e.Name, e.Path)
}

func (e *unboundViaReferenceError) Unwrap() error { return e.cause }

// sendReceiverValueError gives a receiver expression that yields no object, and what it yielded.
type sendReceiverValueError struct {
	Receiver string // the expression as written
	Value    string // what it yielded, formatted
}

func (e *sendReceiverValueError) Error() string {
	return fmt.Sprintf("%s: %q yields %s, which is no object to send to",
		errSendTargetNotObject, e.Receiver, e.Value)
}

func (e *sendReceiverValueError) Unwrap() error { return errSendTargetNotObject }

// errSendViaNotPort reports a via path that is a binding of the sending behavior
// holding an object which is no port.
var errSendViaNotPort = errors.New("send via holds no port")

// viaNotPortError gives the bound via path holding an object that is no port, and what it holds.
type viaNotPortError struct {
	Via   string // the via path as written
	Value string // the object the binding holds, formatted
}

func (e *viaNotPortError) Error() string {
	return fmt.Sprintf("%s: %q holds %s, which is no port to send via", errSendViaNotPort, e.Via, e.Value)
}

func (e *viaNotPortError) Unwrap() error { return errSendViaNotPort }

// unknownSendPortError gives the routed send's invalid port and receiver.
type unknownSendPortError struct {
	Port     string
	Receiver string
}

func (e *unknownSendPortError) Error() string {
	return fmt.Sprintf("%s: port %q names no port of the sender for receiver %q",
		errSendViaUnknownPort, e.Port, e.Receiver)
}

func (e *unknownSendPortError) Unwrap() error { return errSendViaUnknownPort }

// sendPortTypeMismatchError gives the routed send's incompatible type.
type sendPortTypeMismatchError struct {
	Port       string
	Receiver   string
	SignalType string
}

func (e *sendPortTypeMismatchError) Error() string {
	return fmt.Sprintf("%s: port %q carries no flow feature for message type %q to receiver %q",
		errSendPortTypeMismatch, e.Port, e.SignalType, e.Receiver)
}

func (e *sendPortTypeMismatchError) Unwrap() error { return errSendPortTypeMismatch }

// unreachableSendReceiverError gives the routed send's unresolved receiver.
type unreachableSendReceiverError struct {
	Port     string
	Receiver string
}

func (e *unreachableSendReceiverError) Error() string {
	return fmt.Sprintf("%s: receiver %q is not reachable through port %q",
		errUnreachableSendReceiver, e.Receiver, e.Port)
}

func (e *unreachableSendReceiverError) Unwrap() error { return errUnreachableSendReceiver }

// unroutableSendError reports a send that could not be delivered, naming the
// port it was sent through and the ends joined to it that refused it, so the
// model can be corrected. An addressed send names a target rather than a port it
// routes through, so it reports the path that reached no port of any object.
type unroutableSendError struct {
	Port     string   // the port or target the send named, as written
	Outbound []string // ends joined to Port that only carry outward
	Address  bool     // the send addressed a target rather than routing through a port
}

func (e *unroutableSendError) Error() string {
	if e.Address {
		return fmt.Sprintf("%s: %q names no port of an object the sender can address", errUnroutableSend, e.Port)
	}
	if len(e.Outbound) == 0 {
		return fmt.Sprintf("%s: port %q is joined to no port that can receive it", errUnroutableSend, e.Port)
	}
	return fmt.Sprintf(
		"%s: port %q is joined only to outbound ends (%s)",
		errUnroutableSend, e.Port, strings.Join(e.Outbound, ", "),
	)
}

func (e *unroutableSendError) Unwrap() error { return errUnroutableSend }

// ownerDelivery is where a connection of an object holding the sender delivers:
// the peer object reached and the port within it the message arrives at.
type ownerDelivery struct {
	object int64
	port   string
}

// ownerDeliveries answers where a `send … via p` arrives through the connectors
// of the objects holding the sender: a part's port joined by its owner to a
// sibling's port reaches that sibling on the sibling's own identity, since the
// owner writes its ends as paths from itself (SysML v2 §7.16). The second result
// reports an end refusing the message because its inward features are typed for
// another, which decides the error a send delivered nowhere gives.
func (ctx *Context) ownerDeliveries(
	self *Instance, send lower.Send, msg Message, typed bool,
) ([]ownerDelivery, bool, error) {
	var out []ownerDelivery
	mismatch := false
	seen := map[ownerDelivery]bool{}
	// scan adds where the connections conns, declared by owner or by the namespace
	// when owner is nil, deliver a message sent through sendingPaths.
	scan := func(owner *Instance, conns []lower.Connection, sendingPaths []string, targetSyms []*symbols.Symbol) error {
		for _, conn := range conns {
			if !ctx.joinsAnyTarget(conn, sendingPaths, targetSyms) {
				continue
			}
			for _, connEnd := range conn.Ends {
				end := connEnd.Path
				if slices.Contains(sendingPaths, end) {
					continue
				}
				var accepts bool
				if typed {
					var refused bool
					accepts, refused = ctx.endReceivesMessage(conn.Scope, end, msg)
					mismatch = mismatch || refused
				} else {
					accepts = ctx.endReceives(conn.Scope, end)
				}
				if !accepts {
					continue
				}
				segments := strings.Split(end, ".")
				var addrs []messageAddress
				var err error
				if owner == nil {
					addrs, err = ctx.namespaceEndAddresses(conn.Scope, segments)
				} else {
					addrs, err = ctx.featureAddresses(conn.Scope, owner, segments)
				}
				if err != nil {
					return err
				}
				for _, addr := range addrs {
					if addr.Delivery != deliverPort || addr.Object == 0 {
						continue
					}
					delivery := ownerDelivery{object: addr.Object, port: addr.Port}
					if seen[delivery] {
						continue
					}
					seen[delivery] = true
					out = append(out, delivery)
				}
			}
		}
		return nil
	}
	// A port is known by its path from each owner and by every path a
	// binding connector of that owner joins it to (SysML v2 §7.16).
	sendingPaths := []string{send.Target}
	targetSyms := []*symbols.Symbol{send.TargetSym}
	child := ctx.viaPortHolder(self, send)
	for child != nil {
		// An object a feature's constructor value made is joined as that feature's value.
		owner, feature := ctx.constructionHolder(child)
		var referred []string
		var referredSyms []*symbols.Symbol
		if owner == nil {
			if child.owner == nil || child.ownerFeature == "" {
				break
			}
			owner, feature = child.owner, child.ownerFeature
			var err error
			if referred, referredSyms, err = ctx.referredPortPaths(owner, child, sendingPaths, targetSyms); err != nil {
				return nil, mismatch, err
			}
		}
		sendingPaths, targetSyms = ctx.heldPortPaths(owner, feature, sendingPaths, targetSyms)
		sendingPaths, targetSyms = append(sendingPaths, referred...), append(targetSyms, referredSyms...)
		sendingPaths, targetSyms = ctx.boundPortPaths(owner, sendingPaths, targetSyms)
		conns := ctx.realizedConnections(nil, ctx.connectionsOf(owner), owner, func(conn lower.Connection) bool {
			return ctx.joinsAnyTarget(conn, sendingPaths, targetSyms)
		})
		if err := scan(owner, conns, sendingPaths, targetSyms); err != nil {
			return nil, mismatch, err
		}
		child = owner
	}
	// An object no other holds that a package's usage stands for is joined by the
	// connections packages declare, whose ends name that usage however they spell it.
	if usages := ctx.namespaceUsagesOf(child); len(usages) > 0 {
		// No object owns them: a variant's is realized by the selection made without one, and
		// none is read for the connector it holds, so an optional one routes (#2792).
		unread := func(lower.Connection) bool { return false }
		for _, conn := range ctx.realizedConnections(nil, ctx.namespaceConnections(), nil, unread) {
			paths, syms, err := ctx.namespaceSendingPaths(conn, child, usages, sendingPaths, targetSyms)
			if err != nil {
				return nil, mismatch, err
			}
			if len(paths) == 0 {
				continue
			}
			if err := scan(nil, []lower.Connection{conn}, paths, syms); err != nil {
				return nil, mismatch, err
			}
		}
	}
	return out, mismatch, nil
}

// constructionHolder is the object and feature whose constructor value made the ownerless
// object top and still holds it, or is taking it for its value now; nil where none does.
func (ctx *Context) constructionHolder(top *Instance) (*Instance, string) {
	if top.owner != nil {
		return nil, ""
	}
	for held := ctx.heldConstruction; held != nil; held = held.outer {
		if held.object == top && held.holder != nil {
			return held.holder, held.feature
		}
	}
	if holder := top.constructedFor; holder != nil {
		if fv := holder.FeatureValues[top.constructedFeature]; fv != nil && fv.Materialized {
			for _, v := range heldElements(fv.HeldValue()) {
				if v.Kind == ValInstance && v.Instance == top.ID {
					return holder, top.constructedFeature
				}
			}
		}
	}
	return nil, ""
}

// namespaceHeld reports whether the object top stands for a usage a package or
// namespace declares, rather than being held by another object or of no usage.
func namespaceHeld(top *Instance) bool {
	if top == nil || top.owner != nil || top.Type == nil {
		return false
	}
	if _, usage := top.Type.Decl.(*ast.Usage); !usage {
		return false
	}
	return top.Type.OwnerScope != nil && namespaceScope(top.Type.OwnerScope)
}

// namespaceUsagesOf is the usages of a package the object top stands for: the one it was
// made for, or the references whose value constructed it when it is of no usage.
func (ctx *Context) namespaceUsagesOf(top *Instance) []*symbols.Symbol {
	if namespaceHeld(top) {
		return []*symbols.Symbol{ctx.declaredSymbol(top.Type)}
	}
	if top == nil || top.owner != nil {
		return nil
	}
	var usages []*symbols.Symbol
	for held := ctx.heldConstruction; held != nil; held = held.outer {
		if held.object == top && held.usage != nil {
			usages = append(usages, held.usage)
		}
	}
	for sym, val := range ctx.namespaceBindings {
		if slices.Contains(usages, sym) {
			continue
		}
		if decl, ok := sym.Decl.(*ast.Usage); ok && val.Kind == ValInstance && val.Instance == top.ID {
			if _, constructed := decl.Value.(*ast.ConstructorExpr); constructed {
				usages = append(usages, sym)
			}
		}
	}
	return usages
}

// namespaceConnections returns the lowered connections every package or namespace declares
// at its own level, in document then declaration order. They are lowered once per model.
func (ctx *Context) namespaceConnections() []lower.Connection {
	if ctx.model.namespaceConnsBuilt {
		return ctx.model.namespaceConns
	}
	var conns []lower.Connection
	ctx.eachNamespaceUsage(func(*symbols.Symbol) {
		// Connections are read from the scopes, not from the usages themselves.
	}, func(scope *symbols.Scope) {
		if owner := scope.Owner(); owner != nil {
			conns = append(conns, lower.ToNamespaceConnections(owner.Decl, scope)...)
		}
	})
	ctx.model.namespaceConns, ctx.model.namespaceConnsBuilt = conns, true
	return conns
}

// namespaceEndLead splits an end a package's connection names into the usage leading it,
// past any package qualifying that usage, and the path walked from the usage's objects.
func (ctx *Context) namespaceEndLead(scope *symbols.Scope, segments []string) (*symbols.Symbol, []string, bool) {
	for n := 1; n < len(segments); n++ {
		sym, ok := ctx.pathSymbol(scope, segments[:n])
		if !ok {
			return nil, nil, false
		}
		if sym.Kind == symbols.SymbolAlias && ctx.model.resolver != nil {
			if target, aliased := ctx.model.resolver.ResolveAliasTarget(sym); aliased {
				sym = target
			}
		}
		// A usage given a value leads the end as well: it holds the objects of that value.
		if isOccurrenceUsage(sym) || namespaceObjectUsage(sym) && sym.Kind != symbols.SymbolPortUsage {
			return ctx.declaredSymbol(sym), segments[n:], true
		}
	}
	return nil, nil, false
}

// namespaceLeadObjects is the objects the usage leading a package connection's end holds:
// its occurrences, or what a value, binding or subsetting supplies to a reference.
func (ctx *Context) namespaceLeadObjects(lead *symbols.Symbol) ([]*Instance, error) {
	if unsupplied, err := ctx.unsuppliedReference(lead); err != nil || unsupplied {
		return nil, err
	}
	return ctx.denotedSubsetObjects(lead)
}

// namespaceEndAddresses resolves an end a package's connection names to one address
// per object its leading usage holds, as an end led by a part's feature resolves.
func (ctx *Context) namespaceEndAddresses(scope *symbols.Scope, segments []string) ([]messageAddress, error) {
	lead, rest, ok := ctx.namespaceEndLead(scope, segments)
	if !ok {
		return nil, nil
	}
	owners, err := ctx.namespaceLeadObjects(lead)
	if err != nil {
		return nil, err
	}
	return ctx.addressesFrom(owners, rest)
}

// namespaceSendingPaths is the ends of a package's connection, as written, that name a
// port of top known by one of paths: led by one of top's usages, or by a usage one supplies.
func (ctx *Context) namespaceSendingPaths(
	conn lower.Connection, top *Instance, usages []*symbols.Symbol, paths []string, targets []*symbols.Symbol,
) ([]string, []*symbols.Symbol, error) {
	var outPaths []string
	var outTargets []*symbols.Symbol
	for _, end := range conn.Ends {
		lead, rest, ok := ctx.namespaceEndLead(conn.Scope, strings.Split(end.Path, "."))
		if !ok || slices.Contains(outPaths, end.Path) {
			continue
		}
		i := slices.Index(paths, strings.Join(rest, "."))
		if i < 0 {
			continue
		}
		if !slices.Contains(usages, lead) {
			// Only a usage the model has top's usage supply is asked for its objects, which starts them.
			supply := &namespaceSupply{ctx: ctx}
			if !slices.ContainsFunc(usages, func(usage *symbols.Symbol) bool {
				supply.usage, supply.seen = usage, map[*symbols.Symbol]bool{}
				return supply.supplies(lead)
			}) {
				if err := ctx.namespaceShortfall(lead, supply, top); err != nil {
					return nil, nil, err
				}
				continue
			}
			if holds, err := ctx.namespaceLeadHolds(lead, usages, top); err != nil {
				return nil, nil, err
			} else if !holds {
				continue
			}
		}
		outPaths = append(outPaths, end.Path)
		outTargets = append(outTargets, targets[i])
	}
	return outPaths, outTargets, nil
}

// namespaceLeadHolds reports whether lead holds top. A collection still taking in its
// subsetters, one of which started top, is asked through them rather than read again;
// so is any lead while the usage constructing top is still taking its value.
func (ctx *Context) namespaceLeadHolds(lead *symbols.Symbol, usages []*symbols.Symbol, top *Instance) (bool, error) {
	return ctx.namespaceLeadHoldsVia(lead, usages, top, ctx.constructionPending(top), map[*symbols.Symbol]bool{})
}

func (ctx *Context) namespaceLeadHoldsVia(
	lead *symbols.Symbol, usages []*symbols.Symbol, top *Instance, pending bool, seen map[*symbols.Symbol]bool,
) (bool, error) {
	if slices.Contains(usages, lead) {
		return true, nil
	}
	if seen[lead] {
		return false, nil
	}
	seen[lead] = true
	if !pending && !ctx.namespaceCollecting[lead] {
		held, err := ctx.namespaceLeadObjects(lead)
		if err != nil || slices.Contains(held, top) || ctx.holdsDisplacedBy(lead, held, top) {
			return err == nil, err
		}
		return ctx.holdsAssigned(lead, top)
	}
	for _, sub := range ctx.namespaceSubsetters()[lead] {
		if holds, err := ctx.namespaceLeadHoldsVia(sub, usages, top, pending, seen); err != nil || holds {
			return holds, err
		}
	}
	return false, nil
}

// namespaceShortfall is the multiplicity violation of a sending reference top's type lets hold
// it, whose only supply is a chain ending at an unvalued reference that holds too few objects.
func (ctx *Context) namespaceShortfall(lead *symbols.Symbol, supply *namespaceSupply, top *Instance) error {
	if _, read := ctx.namespaceBindings[lead]; read || !supply.unheld || len(ctx.namespaceSubsetters()[lead]) != 0 {
		return nil
	}
	if slices.ContainsFunc(ctx.declaredTypes(lead), func(typ *symbols.Symbol) bool { return !ctx.canClassify(top, typ) }) {
		return nil
	}
	if msg := ctx.featureMultiplicity(lead, ctx.findOwnerType(lead)).CountViolation(supply.held); msg != "" {
		return fmt.Errorf("usage %s: %w: %s", SymbolText(lead), ErrMultiplicityViolation, msg)
	}
	return nil
}

// holdsDisplacedBy reports whether held has an object top displaced from the usage both were
// made of, which lead is declared to hold: lead then joins the object the usage denotes now.
func (ctx *Context) holdsDisplacedBy(lead *symbols.Symbol, held []*Instance, top *Instance) bool {
	if top.Type == nil || !ctx.registersOccurrence(top.Type) || !ctx.denotesOccurrence(top) {
		return false
	}
	return slices.ContainsFunc(held, func(inst *Instance) bool {
		return inst.Type == top.Type && ctx.displacedRoot(inst)
	}) && ctx.namespaceDeclaresSupply(lead, top.Type)
}

// holdsAssigned reports whether a feature chain lead is bound to ends at top now through a
// feature a behavior assigned: the binding holds though lead, once read, is not read again.
// A supply of lead that holds another object conflicts with it, as when lead is read.
func (ctx *Context) holdsAssigned(lead *symbols.Symbol, top *Instance) (bool, error) {
	h := &assignedHold{ctx: ctx, top: top}
	if err := h.readLead(lead); err != nil {
		return false, err
	}
	if class, _ := ctx.namespaceClassMember(lead); class != nil {
		if err := h.readSources(class); err != nil {
			return false, err
		}
		for _, member := range class.members {
			if member = ctx.declaredSymbol(member); member == lead {
				continue
			}
			if err := h.readMember(class, member); err != nil {
				return false, err
			}
		}
	}
	if h.chain == "" || h.apart == "" {
		return h.chain != "", nil
	}
	held := make([]Value, len(h.apartHeld))
	for i, inst := range h.apartHeld {
		held[i] = Value{Kind: ValInstance, Instance: inst.ID}
	}
	return false, &bindingConflictError{
		Left: h.chain, LeftValue: Value{Kind: ValInstance, Instance: top.ID},
		Right: h.apart, RightValue: sequenceOf(held).Sole(),
	}
}

// assignedHold is what holdsAssigned has found so far: the chain that ends at top through
// an assigned feature, and a supply that holds another object.
type assignedHold struct {
	ctx       *Context
	top       *Instance
	chain     string
	apart     string
	apartHeld []*Instance
}

// differs records a supply, spelled text, that holds held rather than top.
func (h *assignedHold) differs(text string, held []*Instance) {
	h.apart, h.apartHeld = text, held
}

// ends reads where the chain of segments, spelled text, ends in scope.
func (h *assignedHold) ends(text string, scope *symbols.Scope, segments []string) error {
	if len(segments) < 2 {
		// A chain not led by a plain or qualified name is not walked: it tells nothing.
		return nil
	}
	end, written, err := h.ctx.chainEnd(scope, segments, h.top)
	switch holds := slices.Contains(end, h.top); {
	case err != nil:
	case holds && written:
		h.chain = text
	case !holds:
		h.differs(text, end)
	}
	return err
}

// names reads the objects the usage a supply names holds.
func (h *assignedHold) names(usage *symbols.Symbol) {
	if held := h.ctx.liveInstances(h.ctx.occurrences[usage]); !slices.Contains(held, h.top) {
		h.differs(SymbolText(usage), held)
	}
}

// readLead reads the value lead itself declares: a feature chain, or a usage it names.
func (h *assignedHold) readLead(lead *symbols.Symbol) error {
	decl, ok := lead.Decl.(*ast.Usage)
	if !ok {
		return nil
	}
	if value, chained := decl.Value.(*ast.FeatureChainExpr); chained {
		return h.ends(SymbolText(lead), lead.OwnerScope, chainSegments(value))
	}
	if named, ok := h.ctx.namedByValue(lead); ok && decl.Value != nil && ast.AsQualifiedName(decl.Value) != nil {
		h.names(named)
	}
	return nil
}

// readSources reads the feature chains the class's bindings end at.
func (h *assignedHold) readSources(class *namespaceClass) error {
	for _, src := range class.sources {
		if end := src.binding.Ends[src.end]; src.usage == nil && end.Path != "" && !end.Selects() {
			if err := h.ends(end.Path, src.binding.Scope, strings.Split(end.Path, ".")); err != nil {
				return err
			}
		}
	}
	return nil
}

// readMember reads what another member of the class supplies.
func (h *assignedHold) readMember(class *namespaceClass, member *symbols.Symbol) error {
	ctx, top := h.ctx, h.top
	// A member whose type cannot hold top fails the binding, as reading it does.
	if h.chain != "" && slices.ContainsFunc(ctx.declaredTypes(member), func(typ *symbols.Symbol) bool { return !ctx.canClassify(top, typ) }) {
		return fmt.Errorf("%w: %s holds instance(%d), which %s, typed another way, cannot hold",
			errBindingConflict, h.chain, top.ID, SymbolText(member))
	}
	if isReferenceUsage(member) {
		return nil
	}
	// A part with no value of its own takes the class's value: it supplies none.
	valued := slices.ContainsFunc(class.sources, func(src namespaceSource) bool { return src.usage == member })
	if val, bound := ctx.namespaceBindings[member]; bound {
		if held := ctx.liveInstances(boundPrefixObjects(val)); valued && !slices.Contains(held, top) {
			h.differs(SymbolText(member), held)
		}
		return nil
	}
	if len(ctx.liveInstances(ctx.occurrences[member])) != 0 || !admitsNone(ctx.featureMultiplicity(member, ctx.findOwnerType(member))) {
		h.names(member)
	}
	return nil
}

// constructionPending reports whether top is the object a usage's value constructed
// that the usage is not yet bound to: reading that usage now would be a cyclic read.
func (ctx *Context) constructionPending(top *Instance) bool {
	for held := ctx.heldConstruction; held != nil; held = held.outer {
		if _, bound := ctx.namespaceBindings[held.usage]; held.object == top && held.usage != nil && !bound {
			return true
		}
	}
	return false
}

// namespaceDeclaresSupply reports whether the declarations have usage supply objects to lead: no
// value only reading would tell, such as a reference a behavior assigns, counts as a supply.
func (ctx *Context) namespaceDeclaresSupply(lead, usage *symbols.Symbol) bool {
	return (&namespaceSupply{ctx: ctx, usage: usage, seen: map[*symbols.Symbol]bool{}, declared: true}).supplies(lead)
}

// namespaceSupply is one walk from a leading usage to what the model has supply usage's objects.
type namespaceSupply struct {
	ctx   *Context
	usage *symbols.Symbol
	seen  map[*symbols.Symbol]bool
	// declared has a value only reading would tell count as no supply rather than as one.
	declared bool
	// unvalued is the objects the chain being followed ends at now, starting none.
	unvalued func() []*Instance
	// unheld records that a chain ended at an unvalued reference holding none of usage's
	// objects, and held how many objects it does hold.
	unheld bool
	held   int64
}

// supplies reports whether the model may have usage supply objects to lead: by subsetting
// it, as the usage its value names, or through a binding joining the two.
func (s *namespaceSupply) supplies(lead *symbols.Symbol) bool {
	if lead == s.usage {
		return true
	}
	if lead == nil || s.seen[lead] {
		return false
	}
	s.seen[lead] = true
	sources := slices.Clone(s.ctx.namespaceSubsetters()[lead])
	if class, _ := s.ctx.namespaceClassMember(lead); class != nil {
		if slices.ContainsFunc(class.sources, func(src namespaceSource) bool {
			return src.usage == nil && s.chainSupplies(src)
		}) {
			return true
		}
		sources = append(sources, class.members...)
	}
	if decl, ok := lead.Decl.(*ast.Usage); ok && decl.Value != nil {
		// A constructor value makes an object of its own, started by this usage alone, and a
		// feature chain binds as a binding to it does; any other value that is no plain name
		// may hold any object: only evaluating it tells.
		qn := ast.AsQualifiedName(decl.Value)
		switch value := decl.Value.(type) {
		case *ast.ConstructorExpr:
		case *ast.FeatureChainExpr:
			if s.pathSupplies(lead.OwnerScope, chainSegments(value)) {
				return true
			}
		default:
			if qn == nil && !s.declared {
				return true
			}
		}
		if qn != nil {
			if named, ok := s.ctx.resolveQualified(lead.OwnerScope, qn); ok && named != nil {
				sources = append(sources, named)
			}
		}
	}
	for _, source := range sources {
		if s.supplies(s.ctx.declaredSymbol(source)) {
			return true
		}
	}
	return false
}

// chainSupplies reports whether a binding end that names no usage may supply usage's objects:
// all but a feature chain whose last feature is valued with what is not usage's.
func (s *namespaceSupply) chainSupplies(src namespaceSource) bool {
	end := src.binding.Ends[src.end]
	if end.Path == "" || end.Selects() {
		return !s.declared
	}
	return s.pathSupplies(src.binding.Scope, strings.Split(end.Path, "."))
}

// pathSupplies is chainSupplies of the feature chain segments name in scope.
func (s *namespaceSupply) pathSupplies(scope *symbols.Scope, segments []string) bool {
	if len(segments) < 2 {
		return !s.declared
	}
	last := len(segments) - 1
	owner, owned := s.ctx.pathSymbol(scope, segments[:last])
	if !owned || s.ctx.chainWritten(scope, segments) {
		return !s.declared
	}
	// A reference on the way holds an object of what its value names, or else of any type.
	for n := range last {
		mid, ok := s.ctx.pathSymbol(scope, segments[:n+1])
		if !ok {
			return !s.declared
		}
		if !isReferenceUsage(mid) {
			continue
		}
		held, named := s.ctx.namedByValue(mid)
		if n != last-1 || !named {
			return !s.declared
		}
		owner = held
	}
	outer := s.unvalued
	defer func() { s.unvalued = outer }()
	s.unvalued = func() []*Instance {
		end, _, _ := s.ctx.chainEnd(scope, segments, nil)
		return end
	}
	return s.memberSupplies(owner, segments[last], map[*symbols.Symbol]bool{})
}

// memberSupplies reports whether the feature owner's objects hold under name may hold usage's
// objects, by the value owner gives it: a sibling it names is followed as owner redefines it.
func (s *namespaceSupply) memberSupplies(owner *symbols.Symbol, name string, walked map[*symbols.Symbol]bool) bool {
	member, ok := s.ctx.model.semantics.LookupMember(owner, name)
	if !ok || member == nil || walked[member] {
		return !s.declared
	}
	walked[member] = true
	decl, declared := member.Decl.(*ast.Usage)
	if !declared {
		return !s.declared
	}
	if decl.Value == nil {
		// A reference given no value holds what the sibling it references holds, or what an object
		// that exists was given there: no send starts its owner to learn it. A part holds its own.
		if !isReferenceUsage(member) {
			return false
		}
		if target := s.ctx.model.semantics.ReferencedFeature(member); target != nil && target != member {
			if sibling, ok := s.ctx.model.semantics.LookupMember(owner, target.Name); ok && sibling != nil &&
				(sibling == target || slices.Contains(s.ctx.redefinedFeatures(sibling, owner), target)) {
				return s.memberSupplies(owner, target.Name, walked)
			}
		}
		if s.declared || s.unvalued == nil {
			return false
		}
		end := s.unvalued()
		if slices.ContainsFunc(end, func(inst *Instance) bool { return inst.Type == s.usage }) {
			return true
		}
		s.unheld, s.held = true, int64(len(end))
		return false
	}
	if _, constructs := decl.Value.(*ast.ConstructorExpr); constructs {
		return false
	}
	qn := ast.AsQualifiedName(decl.Value)
	if qn == nil {
		return !s.declared
	}
	named, ok := s.ctx.resolveQualified(member.OwnerScope, qn)
	if !ok || named == nil {
		return !s.declared
	}
	if sibling, held := s.ctx.model.semantics.LookupMember(owner, named.Name); held && len(qn.Parts) == 1 &&
		(sibling == named || slices.Contains(s.ctx.redefinedFeatures(sibling, owner), named)) {
		return s.memberSupplies(owner, named.Name, walked)
	}
	return s.supplies(s.ctx.declaredSymbol(named))
}

// chainSegments is the names a feature chain led by a name is written with, a qualified
// leading name as one of them, else none.
func chainSegments(chain *ast.FeatureChainExpr) []string {
	base, parts := ast.FeatureChainBase(chain)
	qn := ast.AsQualifiedName(base)
	if qn == nil || qn.Global || ast.QualifiedNameHasChain(qn) {
		return nil
	}
	segments := []string{qn.Parts[0].Text}
	if len(qn.Parts) > 1 {
		segments[0] = ast.QualifiedNameText(qn)
	}
	for _, part := range parts {
		segments = append(segments, part.Text)
	}
	return segments
}

// namedByValue is what a reference's declared value has it hold the features of: the usage
// a plain name names, or the definition a constructor given no argument makes an object of.
func (ctx *Context) namedByValue(ref *symbols.Symbol) (*symbols.Symbol, bool) {
	decl, ok := ref.Decl.(*ast.Usage)
	if !ok || decl.Value == nil {
		return nil, false
	}
	if made, constructs := decl.Value.(*ast.ConstructorExpr); constructs {
		if made.Type == nil || len(made.Args) != 0 || len(made.NamedArgs) != 0 {
			return nil, false
		}
		typ, ok := ctx.resolveQualified(ref.OwnerScope, made.Type)
		return typ, ok && typ != nil
	}
	qn := ast.AsQualifiedName(decl.Value)
	if qn == nil {
		return nil, false
	}
	named, ok := ctx.resolveQualified(ref.OwnerScope, qn)
	if !ok || named == nil || isReferenceUsage(named) {
		return nil, false
	}
	return ctx.declaredSymbol(named), true
}

// chainWritten reports whether an object the chain's leading usage already denotes reaches
// the chain's last feature through a feature a behavior assigned, that feature included.
func (ctx *Context) chainWritten(scope *symbols.Scope, segments []string) bool {
	_, written, _ := ctx.chainEnd(scope, segments, nil)
	return written
}

// chainEnd is the objects a feature chain ends at now, from the objects its leading usage
// already denotes through the values they hold, and whether a behavior assigned one of those.
// For a sender, a value an assignment reopened is read again where a behavior assigned that
// feature or its declared value may hold the sender; else the walk stops at it, starting nothing.
func (ctx *Context) chainEnd(scope *symbols.Scope, segments []string, sender *Instance) ([]*Instance, bool, error) {
	if len(segments) < 2 {
		return nil, false, nil
	}
	head, ok := ctx.pathSymbol(scope, segments[:1])
	if !ok {
		return nil, false, nil
	}
	written := false
	owners := ctx.liveInstances(ctx.occurrences[ctx.declaredSymbol(head)])
	for n, name := range segments[1:] {
		var next []*Instance
		for _, owner := range owners {
			fv, held := owner.FeatureValues[name]
			if !held {
				continue
			}
			assigned := ctx.assigned(owner, name, map[string]bool{})
			written = written || assigned
			switch {
			case fv.Materialized:
				next = append(next, ctx.liveInstances(heldObjects(fv.HeldValue()))...)
			case sender != nil && (assigned || written && ctx.memberMayHold(owner, segments[n+1:], sender)):
				objects, err := ctx.fvObjects(owner, name)
				if err != nil {
					return nil, written, err
				}
				next = append(next, objects...)
			}
		}
		owners = next
	}
	return owners, written, nil
}

// memberMayHold reports whether the values owner's usage declares along the features names
// may end at sender, an object of a usage: a reference on the way holds what its value names.
func (ctx *Context) memberMayHold(owner *Instance, names []string, sender *Instance) bool {
	if owner.Type == nil || sender.Type == nil {
		return true
	}
	at, last := owner.Type, len(names)-1
	for _, name := range names[:last] {
		member, ok := ctx.model.semantics.LookupMember(at, name)
		if !ok || member == nil {
			return false
		}
		if at = member; isReferenceUsage(member) {
			if at, ok = ctx.namedByValue(member); !ok {
				return false
			}
		}
	}
	supply := &namespaceSupply{ctx: ctx, usage: sender.Type, seen: map[*symbols.Symbol]bool{}, declared: true}
	return supply.memberSupplies(at, names[last], map[*symbols.Symbol]bool{})
}

// assigned reports whether a behavior assigned the feature name of owner, or the
// feature of owner its value names or it reference-subsets.
func (ctx *Context) assigned(owner *Instance, name string, walked map[string]bool) bool {
	fv, held := owner.FeatureValues[name]
	if !held || walked[name] {
		return false
	}
	walked[name] = true
	if fv.Written || fv.Feature == nil {
		return fv.Written
	}
	if referenced := ctx.referencedFeatureName(owner, fv.Feature.Symbol); referenced != "" {
		return ctx.assigned(owner, referenced, walked)
	}
	qn := ast.AsQualifiedName(fv.Feature.DefaultValue)
	return qn != nil && len(qn.Parts) == 1 && ctx.assigned(owner, qn.Parts[0].Text, walked)
}

// heldPortPaths prefixes the paths a port is known by from a held object with each
// name the holder reads that object under, since a connector its type inherits
// names the part by the name it was declared with before redefinition.
func (ctx *Context) heldPortPaths(owner *Instance, feature string, paths []string, targets []*symbols.Symbol) ([]string, []*symbols.Symbol) {
	names := []string{feature}
	if owner.Type != nil {
		for alias := range ctx.redefinitionAliases(owner.Type, feature) {
			if alias != feature {
				names = append(names, alias)
			}
		}
	}
	sort.Strings(names[1:])
	var outPaths []string
	var outTargets []*symbols.Symbol
	for _, name := range names {
		for i, path := range paths {
			outPaths = append(outPaths, name+"."+path)
			outTargets = append(outTargets, targets[i])
		}
	}
	return outPaths, outTargets
}

// referredPortPaths is the paths a port of held is known by from owner through owner's
// references holding held: only one leading a connection end over that port is read.
func (ctx *Context) referredPortPaths(
	owner, held *Instance, paths []string, targets []*symbols.Symbol,
) ([]string, []*symbols.Symbol, error) {
	var outPaths []string
	var outTargets []*symbols.Symbol
	for _, conn := range ctx.connectionsOf(owner) {
		for _, end := range conn.Ends {
			lead, rest, nested := strings.Cut(end.Path, ".")
			i := slices.Index(paths, rest)
			if !nested || i < 0 || lead == held.ownerFeature || slices.Contains(outPaths, end.Path) {
				continue
			}
			fv := owner.FeatureValues[lead]
			if fv == nil || fv.Feature == nil || !isReferenceUsage(fv.Feature.Symbol) {
				continue
			}
			// An object a constructor value makes has no owner: unread, the reference holds no held.
			if _, constructs := fv.Feature.DefaultValue.(*ast.ConstructorExpr); constructs && fv.body == nil && !fv.Materialized {
				continue
			}
			objects, err := ctx.fvObjects(owner, lead)
			if err != nil {
				return nil, nil, err
			}
			if slices.Contains(objects, held) {
				outPaths = append(outPaths, end.Path)
				outTargets = append(outTargets, targets[i])
			}
		}
	}
	return outPaths, outTargets, nil
}

// joinsAnyTarget reports whether a connection has an end naming one of the
// paths a sending port is known by, each resolved against its own symbol.
func (ctx *Context) joinsAnyTarget(conn lower.Connection, paths []string, targets []*symbols.Symbol) bool {
	for i, path := range paths {
		if ctx.joinsTarget(conn, path, targets[i]) {
			return true
		}
	}
	return false
}

// boundPortPaths extends the paths a port is known by from owner with every
// path a binding connector of owner's types joins to one of them, transitively.
func (ctx *Context) boundPortPaths(owner *Instance, paths []string, targets []*symbols.Symbol) ([]string, []*symbols.Symbol) {
	for i := 0; i < len(paths); i++ {
		for _, binding := range ctx.bindingsOf(owner, paths[i]) {
			end := bindingEndForPath(binding, paths[i])
			if end < 0 {
				continue
			}
			other := binding.Ends[1-end].HolderPath()
			if other == "" || slices.Contains(paths, other) {
				continue
			}
			sym, ok := ctx.pathSymbol(binding.Scope, strings.Split(other, "."))
			if !ok || sym == nil || sym.Kind != symbols.SymbolPortUsage {
				continue
			}
			paths = append(paths, other)
			targets = append(targets, sym)
		}
	}
	return paths, targets
}

// viaPortHolder is the object whose feature a via send's resolved port is: the
// sender itself, or the nearest ancestor holding it when the behavior runs in a
// part nested inside — a suboccurrence or portion sends through its whole's port.
func (ctx *Context) viaPortHolder(self *Instance, send lower.Send) *Instance {
	segments := strings.Split(send.Target, ".")
	for inst := self; inst != nil; inst = inst.owner {
		if ctx.holdsViaPort(inst, segments, send.TargetSym) {
			return inst
		}
	}
	return self
}

// holdsViaPort reports whether the dotted via path, walked through the objects
// inst's features hold, ends at a port — the resolved one when the send has it.
func (ctx *Context) holdsViaPort(inst *Instance, segments []string, want *symbols.Symbol) bool {
	current := inst
	for _, segment := range segments[:len(segments)-1] {
		held, ok, err := ctx.fvObject(current, segment)
		if err != nil || !ok {
			return false
		}
		current = held
	}
	fv, held := current.FeatureValues[segments[len(segments)-1]]
	if !held || !isPortFeature(fv.Feature) {
		return false
	}
	return want == nil || fv.Feature.Symbol == want
}

// connectedDeliveries answers where a `send … via p` arrives through the
// connections the sender routes over, each receiving end resolved to the object
// holding the port it names (SysML v2 §7.16) — through the behavior's bindings in
// ec where the end starts at one. The later results are the ends that refused
// the message, which decide the error a send delivered nowhere gives.
func (ctx *Context) connectedDeliveries(
	ec *EvalContext, conns []lower.Connection, self *Instance, send lower.Send, msg Message, typed bool,
) ([]ownerDelivery, []string, bool, error) {
	if send.Target == "" {
		return nil, nil, false, nil
	}
	var out []ownerDelivery
	var outbound []string
	mismatch := false
	seen := map[ownerDelivery]bool{}
	seenEnd := map[string]bool{send.Target: true}
	for _, conn := range conns {
		one := []lower.Connection{conn}
		var receiving, refused []string
		if typed {
			var connMismatch bool
			receiving, refused, connMismatch = ctx.receivingEndsForMessage(one, send.Target, send.TargetSym, msg)
			mismatch = mismatch || connMismatch
		} else {
			receiving, refused = ctx.receivingEnds(one, send.Target, send.TargetSym)
		}
		for _, end := range refused {
			if !seenEnd[end] {
				seenEnd[end] = true
				outbound = append(outbound, end)
			}
		}
		for _, end := range receiving {
			if seenEnd[end] {
				continue
			}
			seenEnd[end] = true
			deliveries, err := ctx.endDeliveries(ec, conn, self, end)
			if err != nil {
				return nil, outbound, mismatch, err
			}
			for _, delivery := range deliveries {
				if seen[delivery] {
					continue
				}
				seen[delivery] = true
				out = append(out, delivery)
			}
		}
	}
	return out, outbound, mismatch, nil
}

// endDeliveries resolves the port an end names to the objects holding it: those a
// binding of the behavior declaring the connection leads to, else those reached
// from the sender. An end naming a port of a behavior, or one this run's instance
// graph does not reach, is delivered to the sender under the path as written.
func (ctx *Context) endDeliveries(ec *EvalContext, conn lower.Connection, self *Instance, end string) ([]ownerDelivery, error) {
	if conn.Owner == lower.OwnerBehavior {
		out, bound, err := ec.boundEndDeliveries(conn.Scope, end)
		if err != nil || bound {
			return out, err
		}
	}
	addrs, err := ctx.featureAddresses(conn.Scope, self, strings.Split(end, "."))
	if err != nil {
		return nil, err
	}
	var out []ownerDelivery
	for _, addr := range addrs {
		if addr.Delivery != deliverPort || addr.Object == 0 {
			continue
		}
		out = append(out, ownerDelivery{object: addr.Object, port: addr.Port})
	}
	if len(out) == 0 {
		if ctx.endNamesAStructuralPath(self, end) {
			return nil, nil
		}
		return []ownerDelivery{{object: objectID(self), port: end}}, nil
	}
	return out, nil
}

// endNamesAStructuralPath reports whether an end reaches its port through a
// non-port feature of the sender — a part it holds — so an end that resolved to
// no object holds none this run and nothing behind it can receive.
func (ctx *Context) endNamesAStructuralPath(self *Instance, end string) bool {
	segments := strings.Split(end, ".")
	if self == nil || len(segments) < 2 {
		return false
	}
	fv, held := self.FeatureValues[segments[0]]
	return held && !isPortFeature(fv.Feature) && !isBehaviorFeature(fv.Feature)
}

// performerConnections returns the connections a `send … via p` of a behavior
// travels beside the behavior's own: those of the part performing it, whose ports
// the send names — the object's types' when an object performs it, and the
// enclosing part's when none does, which performs it by owning it (SysML v2 §7.16).
func (ctx *Context) performerConnections(self *Instance, scope *symbols.Scope) []lower.Connection {
	if self != nil {
		return ctx.connectionsOf(self)
	}
	return ctx.objectConnections(enclosingPart(scope))
}

// enclosingPart returns the symbol of the nearest part-like declaration a
// behavior is nested in — the part that performs it — or nil when the behavior
// is not declared in one. Anything else it is nested in — a state, a region, a
// transition, another behavior, a package — is passed through.
func enclosingPart(scope *symbols.Scope) *symbols.Symbol {
	for s := scope; s != nil; s = s.Parent() {
		owner := s.Owner()
		if owner == nil {
			continue
		}
		switch decl := owner.Decl.(type) {
		case *ast.Usage:
			if structuralUsage(decl.Kind) {
				return owner
			}
		case *ast.Definition:
			if structuralDefinition(decl.Kind) {
				return owner
			}
		}
	}
	return nil
}

// structuralUsage reports whether a usage kind declares something that has ports
// and performs behaviors, rather than a behavior or a namespace.
func structuralUsage(k ast.UsageKind) bool {
	switch k {
	case ast.UsagePart, ast.UsageItem, ast.UsageOccurrence, ast.UsageIndividual,
		ast.UsagePort, ast.UsageInterface, ast.UsageConnection, ast.UsageStruct, ast.UsageClass:
		return true
	}
	return false
}

// structuralDefinition reports the same of a definition kind.
func structuralDefinition(k ast.DefinitionKind) bool {
	switch k {
	case ast.DefPart, ast.DefItem, ast.DefOccurrence, ast.DefIndividual,
		ast.DefPort, ast.DefInterface, ast.DefConnection, ast.DefStruct, ast.DefClass:
		return true
	}
	return false
}

// objectConnections returns the lowered connections an object of typeSym owns:
// the ones its type declares and the ones it inherits, most specific first. They
// are lowered once per type.
func (ctx *Context) objectConnections(typeSym *symbols.Symbol) []lower.Connection {
	if typeSym == nil {
		return nil
	}
	if conns, ok := ctx.model.objectConns[typeSym]; ok {
		return conns
	}
	conns := []lower.Connection{}
	for _, decl := range append([]*symbols.Symbol{typeSym}, ctx.model.semantics.AllSupertypes(typeSym)...) {
		conns = append(conns, lower.ToObjectConnections(decl.Decl, DeclScope(decl))...)
	}
	ctx.model.objectConns[typeSym] = conns
	return conns
}

// realizedConnections drops a variant's connection its owner did not select (SysML v2 §7.20) and, of those
// joining the send, one holding no connector where it is declared, read through ec in a behavior (KerML §7.4.12).
func (ctx *Context) realizedConnections(
	ec *EvalContext, conns []lower.Connection, self *Instance, joins func(lower.Connection) bool,
) []lower.Connection {
	out := make([]lower.Connection, 0, len(conns))
	for _, conn := range conns {
		if conn.Variation != "" && ctx.selectedVariant(conn, self) != conn.Variant {
			continue
		}
		if joins(conn) && ctx.holdsNoConnector(ec, conn, self) {
			continue
		}
		out = append(out, conn)
	}
	return out
}

// joiningSend answers whether a connection joins the port a send leaves through.
func (ctx *Context) joiningSend(send lower.Send) func(lower.Connection) bool {
	return func(conn lower.Connection) bool {
		return send.Target != "" && ctx.joinsTarget(conn, send.Target, send.TargetSym)
	}
}

// holdsNoConnector reports whether the connection usage conn was lowered from holds no connector where
// it is declared. Only one whose multiplicity admits none is read, so routing materializes none for a required one.
func (ctx *Context) holdsNoConnector(ec *EvalContext, conn lower.Connection, self *Instance) bool {
	switch {
	case conn.Name == "":
		return false
	case conn.Variation != "":
		// A selected variant is the connector its selection realizes, whatever multiplicity it declares.
		return false
	case conn.Owner == lower.OwnerBehavior:
		return ec.performanceHoldsNoConnector(conn)
	case self == nil:
		return false
	}
	declared, ok := self.FeatureValues[conn.Name]
	if !ok || declared.Feature == nil || !admitsNone(declared.Feature.Multiplicity) {
		return false
	}
	fv, err := self.GetFeatureValue(ctx, conn.Name)
	if err != nil || fv == nil {
		return false
	}
	return ElementCount(fv.HeldValue()) == 0
}

// admitsNone reports whether a multiplicity has a known lower bound of zero.
func admitsNone(mult semantics.Range) bool {
	return mult.Lower.Known && !mult.Lower.Infinite && mult.Lower.Value == 0
}

// performanceHoldsNoConnector reports whether the connection usage the behavior being
// performed declares holds no connector in this performance.
func (ec *EvalContext) performanceHoldsNoConnector(conn lower.Connection) bool {
	if ec == nil {
		return false
	}
	sym, ok := ec.ctx.lookupName(conn.Scope, conn.Name)
	if !ok || sym == nil || !admitsNone(ec.ctx.featureMultiplicity(sym, ec.ctx.findOwnerType(sym))) {
		return false
	}
	val, held, err := ec.performedConnector(sym)
	return err == nil && held && ElementCount(val) == 0
}

// selectedVariant answers what the owner of conn bound its variation to. A
// connection an object declares is governed by that object's own selection, so
// two objects of a type each route the variant they selected; a connection the
// behavior declares is governed by the selection made without an object.
func (ctx *Context) selectedVariant(conn lower.Connection, self *Instance) string {
	if conn.Owner == lower.OwnerObject && self != nil {
		return ctx.heldVariant(self, conn.Variation)
	}
	if variant, ok := ctx.selectedVariants[variantSelection{variation: conn.VariationDecl}]; ok && conn.VariationDecl != nil {
		return variant
	}
	return ""
}

// heldVariant reads the variant an object's variation feature value holds, which is that
// object's own selection whether or not it was read before the message was sent.
func (ctx *Context) heldVariant(inst *Instance, variation string) string {
	fv, err := inst.GetFeatureValue(ctx, variation)
	if err != nil || fv == nil {
		return ""
	}
	if fv.Value.Kind != ValVariant || fv.Value.Variant() == nil {
		return ""
	}
	return fv.Value.Variant().Name
}

// receivingEnds sorts the ends joined to sendingPort into the ones a message can
// arrive at and the ones it cannot: a connector joins its ends without a
// direction of its own, so what a message may traverse is decided by the flow
// features of the port each end names, conjugated where the port's type is
// (SysML v2 §7.15). Each list is in declaration order and without duplicates.
func (ctx *Context) receivingEnds(conns []lower.Connection, sendingPort string, target *symbols.Symbol) (receiving, outbound []string) {
	if sendingPort == "" {
		return nil, nil
	}
	seen := map[string]bool{sendingPort: true}
	for _, conn := range conns {
		if !ctx.joinsTarget(conn, sendingPort, target) {
			continue
		}
		for _, connEnd := range conn.Ends {
			end := connEnd.Path
			if seen[end] {
				continue
			}
			seen[end] = true
			if ctx.endReceives(conn.Scope, end) {
				receiving = append(receiving, end)
				continue
			}
			outbound = append(outbound, end)
		}
	}
	return receiving, outbound
}

// receivingEndsForMessage finds connected receiving ends and distinguishes
// typed message mismatches from ends that are outbound or otherwise unroutable.
func (ctx *Context) receivingEndsForMessage(
	conns []lower.Connection, sendingPort string, target *symbols.Symbol, msg Message,
) (receiving, outbound []string, typeMismatch bool) {
	if sendingPort == "" {
		return nil, nil, false
	}
	seen := map[string]bool{sendingPort: true}
	for _, conn := range conns {
		if !ctx.joinsTarget(conn, sendingPort, target) {
			continue
		}
		for _, connEnd := range conn.Ends {
			end := connEnd.Path
			if seen[end] {
				continue
			}
			seen[end] = true
			accepts, mismatch := ctx.endReceivesMessage(conn.Scope, end, msg)
			if accepts {
				receiving = append(receiving, end)
			} else if mismatch {
				typeMismatch = true
			} else {
				outbound = append(outbound, end)
			}
		}
	}
	return receiving, outbound, typeMismatch
}

// endReceives reports whether a message can arrive at the port an end names: one
// of its flow features carries inward, after conjugation. A port declaring no
// flow features constrains nothing, so it receives whatever reaches it — as does
// an end naming something this run cannot resolve, which routing is not the
// place to report.
func (ctx *Context) endReceives(scope *symbols.Scope, end string) bool {
	sym, ok := ctx.portSymbol(scope, end)
	if !ok {
		return true
	}
	features := ctx.model.semantics.PortFeatures(sym)
	if len(features) == 0 {
		return true
	}
	for _, feature := range features {
		if feature.Direction != ast.DirOut {
			return true
		}
	}
	return false
}

// endReceivesMessage classifies a port for this message, reporting a mismatch
// only when typed inward features reject it; conformance is accepted either way.
func (ctx *Context) endReceivesMessage(scope *symbols.Scope, end string, msg Message) (bool, bool) {
	sym, ok := ctx.portSymbol(scope, end)
	if !ok {
		return true, false
	}
	features := ctx.model.semantics.PortFeatures(sym)
	if len(features) == 0 {
		return true, false
	}
	inward := false
	for _, feature := range features {
		if feature.Direction != ast.DirOut {
			inward = true
		}
	}
	if !inward {
		return false, false
	}
	messageSym := msg.Signal
	if messageSym == nil {
		messageSym = ctx.resolveType(scope, msg.SignalType)
	}
	if messageSym == nil {
		return true, false
	}
	typed := false
	for _, feature := range features {
		if feature.Direction == ast.DirOut {
			continue
		}
		typeSym := ctx.extractType(feature.Symbol)
		if typeSym == nil {
			continue
		}
		typed = true
		for _, signal := range append([]*symbols.Symbol{messageSym}, msg.Signals...) {
			if ctx.conforms(typeSym, signal) || ctx.conforms(signal, typeSym) {
				return true, false
			}
		}
	}
	if typed {
		return false, true
	}
	return true, false
}

// resolveType resolves a routed message type through the sender's scope,
// returning nil when the type is unavailable for conservative routing.
func (ctx *Context) resolveType(scope *symbols.Scope, name string) *symbols.Symbol {
	if ctx.model.resolver == nil || name == "" {
		return nil
	}
	parts := strings.Split(name, "::")
	qn := &ast.QualifiedName{Parts: make([]ast.NameSegment, len(parts))}
	for i, part := range parts {
		qn.Parts[i] = ast.NameSegment{Text: part}
	}
	return ctx.resolveTypeRef(scope, qn)
}

// resolveTypeRef resolves a type reference as written — the global qualifier
// and segment boundaries intact — returning nil when the type is unavailable.
func (ctx *Context) resolveTypeRef(scope *symbols.Scope, qn *ast.QualifiedName) *symbols.Symbol {
	if ctx.model.resolver == nil || qn == nil || len(qn.Parts) == 0 {
		return nil
	}
	sym, ok := ctx.resolveQualified(scope, qn)
	if !ok || sym == nil {
		return nil
	}
	if canonical, ok := ctx.resolveAliasTarget(sym); ok {
		return canonical
	}
	return sym
}

// portSymbol resolves the path an end names — `p` or a nested `p.q` — to the
// port it declares, each segment after the first being a member of the one
// before it.
func (ctx *Context) portSymbol(scope *symbols.Scope, path string) (*symbols.Symbol, bool) {
	return ctx.pathSymbol(scope, strings.Split(path, "."))
}

// pathSymbol resolves the first segment in scope and every later one as a member
// of the one before it, whichever separator the segments were written with.
func (ctx *Context) pathSymbol(scope *symbols.Scope, segments []string) (*symbols.Symbol, bool) {
	if scope == nil || ctx.model.resolver == nil || len(segments) == 0 || segments[0] == "" {
		return nil, false
	}
	// A namespace may qualify the first (`P::alpha.inPort`): that is a path, not one name.
	var sym *symbols.Symbol
	var ok bool
	if names, parsed := source.QualifiedNameSegments(segments[0]); parsed && len(names) > 1 {
		sym, ok = ctx.resolveQualified(scope, ast.QualifiedNameOf(names...))
	} else {
		sym, ok = ctx.lookupName(scope, segments[0])
	}
	for _, segment := range segments[1:] {
		if !ok || sym == nil {
			return nil, false
		}
		sym, ok = ctx.model.semantics.LookupMember(sym, segment)
	}
	if !ok || sym == nil {
		return nil, false
	}
	return sym, true
}

// joinsTarget reports whether a connection has an end naming the sending
// feature: an end written as want that also resolves to the feature the send
// target denotes, so a local port shadowing a connected port's name diverts
// the route away from the connector. An end or a target this run does not
// resolve is matched by its written path alone.
func (ctx *Context) joinsTarget(conn lower.Connection, want string, target *symbols.Symbol) bool {
	if !hasConnectionEnd(conn, want) {
		return false
	}
	if target == nil {
		return true
	}
	sym, ok := ctx.pathSymbol(conn.Scope, strings.Split(want, "."))
	if !ok || sym == nil {
		return true
	}
	return sym == target || ctx.modelConforms(sym, target) || ctx.modelConforms(target, sym)
}

// hasConnectionEnd matches a send target against ends' Path: an indexed end's
// selector names one element of the port, not a different delivery port.
func hasConnectionEnd(conn lower.Connection, want string) bool {
	for _, end := range conn.Ends {
		if end.Path == want {
			return true
		}
	}
	return false
}
