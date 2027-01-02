package runtime

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// sizeWithin is the undetermined size of val: one integer, among the counts its bounds allow
// where val is open for nothing but parameters no run has given a value to.
func sizeWithin(val Value) Value {
	size := undeterminedOne(val)
	causes := val.Undetermined().causes
	if len(causes) == 0 || slices.ContainsFunc(causes, func(sym *symbols.Symbol) bool { return !semantics.IsBehaviorParameter(sym) }) {
		return size
	}
	if count := countOf(val); count.Lower.Known && count.Upper.Known && !count.Lower.Infinite {
		size.Undetermined().within = &count
	}
	return size
}

// decidedWithin is what op answers between an undetermined integer of known bounds and an integer,
// ok where every integer the bounds allow answers alike (KerML 1.0 §7.4.12).
func decidedWithin(op program.Operator, left, right Value) (answer, ok bool) {
	bounds, n, found := boundedAgainst(left, right)
	if !found {
		if bounds, n, found = boundedAgainst(right, left); !found {
			return false, false
		}
		op = mirroredComparison(op)
	}
	fewest, most, capped := bounds.Lower.Value, bounds.Upper.Value, !bounds.Upper.Infinite
	below, above := capped && most < n, fewest > n
	switch op {
	case program.OpEq:
		return false, below || above
	case program.OpNeq:
		return true, below || above
	case program.OpLt:
		return below, below || fewest >= n
	case program.OpLe:
		return !above, above || capped && most <= n
	case program.OpGt:
		return above, above || capped && most <= n
	case program.OpGe:
		return !below, below || fewest >= n
	}
	return false, false
}

// boundedAgainst is the bounds open carries and the integer fixed is, ok where they are those.
func boundedAgainst(open, fixed Value) (semantics.Range, int64, bool) {
	u := open.Undetermined()
	if u == nil || u.within == nil || fixed.Kind != ValConst || fixed.Const.Kind != semantics.ValInt {
		return semantics.Range{}, 0, false
	}
	return *u.within, fixed.Const.Int, true
}

// mirroredComparison is the operator answering `b op a` as op answers `a op b`.
func mirroredComparison(op program.Operator) program.Operator {
	switch op {
	case program.OpLt:
		return program.OpGt
	case program.OpGt:
		return program.OpLt
	case program.OpLe:
		return program.OpGe
	case program.OpGe:
		return program.OpLe
	}
	return op
}
