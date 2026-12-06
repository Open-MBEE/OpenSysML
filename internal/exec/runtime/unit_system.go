package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// UnitSystem returns the unit system this context reports computed quantities in.
func (ctx *Context) UnitSystem() semantics.UnitSystem { return ctx.unitSystem }

// SetUnitSystem selects the unit system computed quantities are reported in, none
// leaving each result in the unit its operation gives it. It rejects an unknown name.
func (ctx *Context) SetUnitSystem(system semantics.UnitSystem) error {
	if _, err := semantics.ParseUnitSystem(string(system)); err != nil {
		return err
	}
	ctx.unitSystem = system
	return nil
}

// Reported is a value as the context's unit system reports it: a computed quantity, free
// vector or unreferenced tensor re-expressed in the system's unit. Evaluation never reads
// it, so no value or verdict depends on the system; a quantity the system's unit cannot
// hold, a point on a scale and a value a frame or reference states the units of stay as evaluated.
func (ctx *Context) Reported(val Value) Value {
	if ctx == nil || ctx.model == nil || ctx.unitSystem == semantics.UnitSystemNone {
		return val
	}
	switch val.Kind {
	case ValQuantity:
		if q := val.Quantity(); q != nil && q.Computed {
			spelt := *q
			if val.QuantityKind() == nil && val.reportedKind() != nil {
				// A feature that holds the quantity as its type spelt it on the write.
				spelt = ctx.model.semantics.CoherentSpelling(*q, val.reportedKind())
				spelt.Object, spelt.Computed = q.Object, true
			}
			if reported, ok := ctx.reportedQuantity(spelt, val.reportedKind()); ok {
				return NewQuantityValue(&reported).ofQuantityKind(val.QuantityKind())
			}
		}
	case ValVectorQuantity:
		if vq := val.VectorQuantity(); vq != nil && vq.Computed && vq.Frame == nil {
			if num, units, ok := ctx.reportedComponents(vq.Num, vq.Units, val.QuantityKind()); ok {
				return Value{Kind: ValVectorQuantity, ref: &VectorQuantity{Num: num, Units: units, Computed: true}}
			}
		}
	case ValTensorQuantity:
		if tq := val.TensorQuantity(); tq != nil && tq.Computed && tq.MRef == 0 {
			if num, units, ok := ctx.reportedComponents(tq.Num, tq.Units, val.QuantityKind()); ok {
				reported := *tq
				reported.Num, reported.Units = num, units
				return Value{Kind: ValTensorQuantity, ref: &reported}
			}
		}
	}
	return val
}

// reportedQuantity is a computed magnitude in the unit system's unit for its declared kind;
// not ok for a point on a scale or a magnitude the unit cannot hold.
func (ctx *Context) reportedQuantity(q Quantity, kind *symbols.Symbol) (Quantity, bool) {
	if _, point, err := ctx.pointOf(&q); err != nil || point {
		return q, false
	}
	reported, err := ctx.model.semantics.QuantityInSystem(q, ctx.unitSystem, kind)
	return reported, err == nil
}

// reportedComponents are the components of a computed vector or tensor in the unit system's units.
func (ctx *Context) reportedComponents(num []semantics.Value, units []Unit, kind *symbols.Symbol) ([]semantics.Value, []Unit, bool) {
	outNum, outUnits := make([]semantics.Value, len(num)), make([]Unit, len(units))
	for i := range num {
		reported, ok := ctx.reportedQuantity(Quantity{Num: num[i], Unit: units[i], Computed: true}, kind)
		if !ok {
			return nil, nil, false
		}
		outNum[i], outUnits[i] = reported.Num, reported.Unit
	}
	return outNum, outUnits, true
}

// reportAsDeclared marks each quantity value as reported under the quantity value type its
// feature declares, where the feature's write did not hold it as that type.
func (ctx *Context) reportAsDeclared(value Value, declared *symbols.Symbol) Value {
	if declared == nil || ctx.model.semantics == nil || !ctx.model.semantics.IsQuantityValueType(declared) {
		return value
	}
	switch value.Kind {
	case ValQuantity:
		return value.reportedAs(declared)
	case ValSequence, ValSet:
		elements := append([]Value(nil), elementsOf(value)...)
		for i := range elements {
			elements[i] = ctx.reportAsDeclared(elements[i], declared)
		}
		if value.Kind == ValSequence {
			return sequenceOf(elements)
		}
		return ctx.setOf(elements)
	}
	return value
}
