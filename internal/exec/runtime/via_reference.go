package runtime

import (
	"errors"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// viaSender re-roots a send whose via path starts at a feature the behavior binds to an
// object, such as a reference parameter: the message leaves that object's port.
func (ec *EvalContext) viaSender(send lower.Send, self *Instance) (lower.Send, *Instance, error) {
	if ec == nil || !send.IsVia || !send.TargetPath {
		return send, self, nil
	}
	holder, port, err := ec.viaHolder(send.Target, send.ViaSelf, self)
	if err != nil {
		return send, self, err
	}
	if holder == self && port == send.Target {
		holder, port, err := ec.occurrencePortHolder(send, self)
		if err != nil {
			return send, self, err
		}
		if holder != nil {
			send.Target, send.TargetPath = port, false
			if fv, ok := holder.FeatureValues[port]; ok && fv.Feature != nil && fv.Feature.Symbol != nil {
				send.TargetSym = fv.Feature.Symbol
			}
			return send, holder, nil
		}
		return send, self, nil
	}
	send.Target, send.TargetPath = port, false
	if fv, ok := holder.FeatureValues[port]; ok && fv.Feature != nil && fv.Feature.Symbol != nil {
		send.TargetSym = fv.Feature.Symbol
	}
	return send, holder, nil
}

// occurrencePortHolder answers the holder of a via port, not written from `this`, that is the
// behavior's own: the performance occurrence, or the object whose port the occurrence's is bound to.
func (ec *EvalContext) occurrencePortHolder(send lower.Send, self *Instance) (*Instance, string, error) {
	occurrence := ec.occurrence
	if send.ViaSelf || occurrence == nil || occurrence == self || send.TargetSym == nil || strings.Contains(send.Target, ".") {
		return nil, "", nil
	}
	fv, ok := occurrence.FeatureValues[send.Target]
	if !ok || fv.Feature == nil || send.TargetSym.Kind != symbols.SymbolPortUsage ||
		(fv.Feature.Symbol != send.TargetSym && !ec.ctx.modelConforms(fv.Feature.Symbol, send.TargetSym)) {
		return nil, "", nil // the occurrence's feature is that port or redefines it
	}
	if self != nil {
		if own, ok := self.FeatureValues[send.Target]; ok && own.Feature != nil && own.Feature.Symbol == send.TargetSym {
			return nil, "", nil
		}
	}
	read, err := occurrence.GetFeatureValue(ec.ctx, send.Target)
	if err != nil {
		return nil, "", err
	}
	if read != nil {
		fv = read
	}
	if held := fv.HeldValue(); held.Kind == ValInstance {
		if port, found := ec.ctx.Instance(held.Instance); found {
			if owner, name, ok := portOwner(port); ok && owner != occurrence {
				return owner, name, nil
			}
		}
	}
	return occurrence, send.Target, nil
}

// viaHolder returns the object whose port a via path names and the port's name: self and
// the path as written, unless the behavior binds the root, which shadows a same-named
// feature of self as it does in any expression. A path written from `this` is self's.
func (ec *EvalContext) viaHolder(path string, viaSelf bool, self *Instance) (*Instance, string, error) {
	segments := strings.Split(path, ".")
	root := segments[0]
	if viaSelf {
		return self, path, nil
	}
	ec.ctx.notePollReadsData()
	held, bound, err := ec.boundHolders(root, path)
	if err != nil || !bound {
		return self, path, err
	}
	if len(held) != 1 {
		value, _, _ := ec.boundValue(root, path)
		return self, path, &sendTargetValueError{Target: path, Name: root, Value: FormatValue(value)}
	}
	holder := held[0]
	if len(segments) == 1 {
		owner, port, ok := portOwner(holder)
		if !ok {
			return self, path, &viaNotPortError{Via: path, Value: FormatValue(Value{Kind: ValInstance, Instance: holder.ID})}
		}
		return owner, port, nil
	}
	for _, segment := range segments[1 : len(segments)-1] {
		next, ok, err := ec.ctx.fvObject(holder, segment)
		if err != nil {
			return self, path, err
		}
		if !ok {
			return self, path, &unknownSendPortError{Port: path}
		}
		holder = next
	}
	return holder, segments[len(segments)-1], nil
}

// acceptHolder is viaHolder for an accept, false where the path leads through a reference of
// the behavior performed that holds no object: such a port exists nowhere, so nothing arrives.
func (ec *EvalContext) acceptHolder(path string, viaSelf bool, self *Instance) (*Instance, string, bool, error) {
	if !viaSelf && ec.holdsNoPerformanceReference(strings.Split(path, ".")[0], path) {
		return nil, "", false, nil
	}
	holder, port, err := ec.viaHolder(path, viaSelf, self)
	return holder, port, err == nil, err
}

// holdsNoPerformanceReference reports whether name is a reference of the behavior performed,
// shadowed by no local, that nothing gave a value or that holds no object.
func (ec *EvalContext) holdsNoPerformanceReference(name, path string) bool {
	if _, local, err := ec.Lookup(name); err != nil || local {
		return false
	}
	ec.ctx.notePollReadsData()
	value, bound, err := ec.performanceReference(name, path)
	var unbound *unboundViaReferenceError
	return errors.As(err, &unbound) || err == nil && bound && len(heldElements(value)) == 0
}

// portOwner answers the object a port object belongs to and the port's name in it,
// false for an object that is no port.
func portOwner(inst *Instance) (*Instance, string, bool) {
	owner, feature := inst.Owner()
	if owner == nil {
		return nil, "", false
	}
	fv, ok := owner.FeatureValues[feature]
	if !ok || !isPortFeature(fv.Feature) {
		return nil, "", false
	}
	return owner, feature, true
}

// boundEndDeliveries resolves a connection end whose root the behavior binds, as a via
// path is: to the port of each object the binding holds. false where it binds none.
func (ec *EvalContext) boundEndDeliveries(scope *symbols.Scope, end string) ([]ownerDelivery, bool, error) {
	segments := strings.Split(end, ".")
	if ec == nil || segments[0] == thisName || ec.performanceNamesAnother(scope, segments[0]) {
		return nil, false, nil
	}
	held, bound, err := ec.boundHolders(segments[0], end)
	if err != nil || !bound {
		return nil, bound, err
	}
	if len(segments) == 1 {
		var out []ownerDelivery
		for _, inst := range held {
			owner, port, ok := portOwner(inst)
			if !ok {
				return nil, true, &viaNotPortError{Via: end, Value: FormatValue(Value{Kind: ValInstance, Instance: inst.ID})}
			}
			out = append(out, ownerDelivery{object: owner.ID, port: port})
		}
		return out, true, nil
	}
	addrs, err := ec.ctx.addressesFrom(held, segments[1:])
	if err != nil {
		return nil, true, err
	}
	var out []ownerDelivery
	for _, addr := range addrs {
		if addr.Delivery == deliverPort && addr.Object != 0 {
			out = append(out, ownerDelivery{object: addr.Object, port: addr.Port})
		}
	}
	return out, true, nil
}

// performanceNamesAnother reports whether the performance holds, under name and with no local
// over it, a feature other than the one name denotes in scope, where a connector was declared.
func (ec *EvalContext) performanceNamesAnother(scope *symbols.Scope, name string) bool {
	if ec.occurrence == nil || ec.occurrence == ec.self {
		return false
	}
	fv, held := ec.occurrence.FeatureValues[name]
	if !held || fv.Feature == nil || fv.Feature.Symbol == nil {
		return false
	}
	if _, local, err := ec.Lookup(name); err != nil || local {
		return false
	}
	sym, ok := ec.ctx.pathSymbol(scope, []string{name})
	return ok && sym != fv.Feature.Symbol && !ec.ctx.redefinesTransitively(fv.Feature.Symbol, sym)
}

// boundHolders returns the objects a binding of ec holds and whether ec binds the name;
// a binding holding anything but objects is that error, naming the path it leads.
func (ec *EvalContext) boundHolders(name, path string) ([]*Instance, bool, error) {
	value, bound, err := ec.boundValue(name, path)
	if err != nil || !bound {
		return nil, false, err
	}
	var out []*Instance
	for _, held := range heldElements(value) {
		inst, ok := ec.ctx.instances[held.Instance]
		if held.Kind != ValInstance || !ok {
			return nil, true, &sendTargetValueError{Target: path, Name: name, Value: FormatValue(value)}
		}
		out = append(out, inst)
	}
	return out, true, nil
}

// boundValue is what ec binds name to, as a local or as a reference of the behavior
// performed, and whether it binds it at all.
func (ec *EvalContext) boundValue(name, path string) (Value, bool, error) {
	value, bound, err := ec.Lookup(name)
	if err != nil || bound {
		return value, bound, err
	}
	return ec.performanceReference(name, path)
}

// performanceReference reads a non-port feature of the behavior performed (`ref part owner`)
// from the performance; one nothing gave a value is that error, naming the path it leads.
func (ec *EvalContext) performanceReference(name, path string) (Value, bool, error) {
	if ec.occurrence == nil || ec.occurrence == ec.self {
		return Value{}, false, nil
	}
	if fv, ok := ec.occurrence.FeatureValues[name]; !ok || isPortFeature(fv.Feature) {
		return Value{}, false, nil
	}
	value, bound, err := ec.performanceFeatureValue(name, nil)
	if errors.Is(err, errUninitializedFeatureValue) {
		err = &unboundViaReferenceError{Path: path, Name: name, cause: err}
	}
	return value, bound, err
}
