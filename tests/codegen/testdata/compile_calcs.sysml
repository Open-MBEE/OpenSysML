// Calculations in the scalar subset the native compiler accepts, each exercising
// a rule the generated code must keep: unbounded Integer arithmetic, Integer
// division answering a Real, mixed-type widening, short-circuit Booleans,
// branches, loops, early returns and recursion.
package Compiled {
	private import ScalarValues::*;

	calc def Fib {
		in n : Integer;
		return : Integer = if n < 2 ? n else Fib(n - 1) + Fib(n - 2);
	}

	calc def UnusedPinInitial {
		in x : Integer;
		in initialX : Integer;
		attribute result : Integer := 0;
		action capture {
			inout x : Integer := 7;
			assign result := initialX;
		}
		return : Integer = result;
	}

	calc def UnusedPinDefault {
		in x : Integer;
		in initialX : Integer;
		attribute result : Integer := 0;
		action capture {
			inout x : Integer default = (initialX * 2);
			assign result := initialX;
		}
		return : Integer = result;
	}

	calc def DependentPinInitial {
		in x : Integer;
		attribute result : Integer := 0;
		action capture {
			inout x : Integer := 7;
			in y : Integer := if x == 0 ? 1 % x else x;
			assign result := 19;
		}
		return : Integer = result;
	}

	calc def RationalSiblingInitial {
		in x : Integer;
		attribute result : Integer := 0;
		action capture {
			inout x : Integer := 7;
			in y : Rational := 10 / x;
			assign result := 19;
		}
		return : Integer = result;
	}

	calc def SumTo {
		in n : Integer;
		attribute total : Integer = 0;
		attribute i : Integer = 1;
		while i <= n {
			assign total := total + i;
			assign i := i + 1;
		}
		return : Integer = total;
	}

	calc def Arith {
		in a : Integer;
		in b : Integer;
		return : Integer = (a + b) * (a - b) + a % b - -a;
	}

	calc def Quot {
		in a : Integer;
		in b : Integer;
		return : Real = a / b;
	}

	calc def Mixed {
		in a : Real;
		in b : Integer;
		return : Real = (a + b) / 2 - b * 0.5 + a ** 2;
	}

	calc def Pow {
		in a : Integer;
		return : Integer = a ** 3;
	}

	calc def RealPow {
		in a : Real;
		in b : Real;
		return : Real = a ** b;
	}

	calc def Neg {
		in a : Integer;
		return : Integer = -a;
	}

	calc def Logic {
		in p : Boolean;
		in q : Boolean;
		in n : Integer;
		// The right operands of `and`/`or`/`implies` divide by n only when reached.
		return : Boolean = (p and 10 / n > 1) or (q implies 10 % n == 0) or not p;
	}

	// Exact Rationals compile where binary64 gives the interpreter's exact answer.
	calc def ExactRational {
		in a : Integer;
		in x : Real;
		return : Boolean = 0.1 + 0.2 == 0.3 and 1 / 3 * 3 == 1 and a / 3 >= 2 and a * 1.0 + a == 2 * a and x < 0.1;
	}
	// A Real binding carries its source through negation and division.
	calc def BoundNegative {
		in x : Real;
		return : Boolean = -x == -0.1 and -(-x) == x;
	}
	calc def BoundQuotient {
		in a : Integer;
		in b : Integer;
		attribute x : Real = a / b;
		attribute y : Real = 1/3;
		return : Boolean = x == y and -x == -1/3 and x == 1/3;
	}
	// Distinct decimal inputs can occupy the same binary64 bucket.
	calc def BoundNumbers {
		in x : Real;
		in y : Real;
		return : Boolean = x < y and x != y and y < 1 / 3;
	}
	// A decimal argument retains its exact value against a Rational literal.
	calc def RealAgainstNearest {
		in x : Real;
		attribute r : Integer = 0;
		if x < 0.1 { assign r := r + 1; }
		if x <= 0.1 { assign r := r + 2; }
		if x > 0.1 { assign r := r + 4; }
		if x >= 0.1 { assign r := r + 8; }
		if x == 0.1 { assign r := r + 16; }
		if x != 0.1 { assign r := r + 32; }
		if -0.1 < x { assign r := r + 64; }
		if -0.1 >= x { assign r := r + 128; }
		return : Integer = r;
	}
	calc def ExactWide { in a : Integer; return : Real = a * 2.0 + 0.5; }
	calc def NegativePower { in a : Integer; return : Real = a ** -2; }
	calc def NegativePowerTiny { in a : Integer; return : Real = a ** -400; }
	// A Real parameter given an Integer meets an exact Rational at run time.
	calc def ExactHeldInteger { in x : Real; return : Real = x * 0.1; }
	calc def ExactHeldCompare { in x : Real; return : Boolean = x / 3 < 0.1 or x != 2.5; }

	calc def Compare {
		in a : Real;
		in b : Integer;
		return : Boolean = a < b or a == b or a >= b and a != b;
	}

	calc def Sign {
		in x : Integer;
		attribute r : Integer = 0;
		if x > 0 {
			assign r := 1;
		} else if x < 0 {
			assign r := -1;
		}
		return : Integer = r;
	}

	calc def FirstAbove {
		in limit : Integer;
		attribute i : Integer = 0;
		while true {
			assign i := i + 1;
			if i * i > limit {
				return : Integer = i;
			}
		}
	}

	calc def Collatz {
		in n : Integer;
		attribute x : Real = n;
		attribute steps : Integer = 0;
		while x != 1.0 {
			if x % 2.0 == 0.0 {
				assign x := x / 2;
			} else {
				assign x := 3 * x + 1;
			}
			assign steps := steps + 1;
		}
		return : Integer = steps;
	}

	calc def Hypot {
		in a : Real;
		in b : Real;
		attribute s : Real = a * a + b * b;
		return : Real = s ** 0.5;
	}

	calc def Trailing {
		in a : Real;
		in b : Integer;
		(a + b) / 2
	}

	calc def Named {
		in lhs : Integer;
		in rhs : Integer;
		return : Real = Arith(b = rhs, a = lhs) + Quot(lhs, rhs) * 0;
	}

	calc def Ratio {
		in a : Integer;
		in b : Integer;
		return : Real = Quot(a, b) + Quot(b, a);
	}

	calc def Even {
		in n : Integer;
		return : Boolean = if n == 0 ? true else Odd(n - 1);
	}

	calc def Odd {
		in n : Integer;
		return : Boolean = if n == 0 ? false else Even(n - 1);
	}

	calc def Big {
		in a : Integer;
		attribute big : Real = 1.0e300;
		return : Real = a * big * 1.0e10;
	}

	// Both operands can fail; the left one must be reported, as the interpreter does.
	calc def Order {
		in a : Integer;
		in b : Integer;
		return : Integer = (a % a) + (b + b);
	}

	// The post-condition is tested after each iteration: the body runs at
	// least once, even when the condition already holds.
	calc def UntilLoop {
		in n : Integer;
		attribute i : Integer = 0;
		loop {
			assign i := i + 1;
		} until i >= n;
		return : Integer = i;
	}

	// The post-condition is the loop's own, beside its body: it reads the outer
	// `limit`, not the one the body declares.
	calc def UntilOuter {
		in n : Integer;
		attribute i : Integer = 0;
		attribute limit : Integer = n;
		loop {
			assign i := i + 1;
			attribute limit : Integer = 0;
		} until i >= limit;
		return : Integer = i;
	}

	calc def WhileUntil {
		in n : Integer;
		attribute i : Integer = 0;
		while i < n {
			assign i := i + 3;
		} until i > 7;
		return : Integer = i;
	}

	calc fib : Fib;

	calc def Specialized :> Fib;

	calc def ViaUsage {
		in n : Integer;
		return : Integer = fib(n) + Specialized(n = n);
	}

	calc def NamedOrder {
		in a : Integer;
		in b : Integer;
		return : Integer = Arith(b = b + b, a = a % a);
	}

	calc def OrderArgs {
		in a : Integer;
		in b : Integer;
		return : Integer = Arith(a % a, b + b);
	}

	calc def Nat {
		in n : Natural;
		return : Natural = n - 1;
	}

	calc def Pos {
		in n : Positive;
		attribute k : Positive = n;
		assign k := k - 1;
		return : Integer = k;
	}

	calc def PosLoc {
		in n : Integer;
		attribute k : Positive = n - 1;
		return : Integer = k;
	}

	calc def One {
		in n : Integer[1];
		attribute m : Integer[1..1] = n;
		return : Integer[1] = m * 2;
	}

	// Names whose naive encodings collide: X::Y against the unrestricted name 'X::Y',
	// a Unicode name against the text of its own escape.
	package X {
		calc def Y { in n : Integer; return : Integer = n + 1; }
	}
	calc def 'X::Y' { in n : Integer; return : Integer = n + 2; }
	calc def 'Größe' { in n : Integer; return : Integer = n + 3; }
	calc def 'Gr_f6__df_e' { in n : Integer; return : Integer = n + 4; }
	calc def Collide {
		in n : Integer;
		return : Integer = X::Y(n) * 1000 + 'X::Y'(n) * 100 + 'Größe'(n) * 10 + 'Gr_f6__df_e'(n);
	}

	// Library functions: qualified and imported names, kind-preserving
	// max/min/abs, Natural parameters, and the extension library's domain errors.
	package Lib {
		private import RealFunctions::floor;
		private import RealFunctions::round;
		private import TrigFunctions::*;
		private import OpenSysMLMathFunctions::*;

		calc def Sqrt { in a : Real; return : Real = RealFunctions::sqrt(a); }
		calc def Floor { in a : Real; return : Integer = floor(a) + round(a); }
		calc def RealExt { in a : Real; in b : Real; return : Real = RealFunctions::max(a, b) - RealFunctions::min(a, b) + RealFunctions::abs(a); }
		calc def IntExt { in a : Integer; in b : Integer; return : Integer = NumericalFunctions::max(a, b) - NumericalFunctions::min(a, b) + NumericalFunctions::abs(a); }
		calc def MixedExt { in a : Integer; in b : Real; return : Real = NumericalFunctions::max(a, b) + RationalFunctions::min(a, b); }
		calc def RationalAbs { in x : Real; return : Boolean = RationalFunctions::abs(x) == 0.5; }
		calc def RationalLocalAbs { attribute x : Real = 0.1; return : Boolean = RationalFunctions::abs(x) == 0.1; }
		calc def RationalMin { in x : Real; in y : Real; return : Boolean = RationalFunctions::min(x, y) == 0.5; }
		calc def RationalMax { in x : Real; in y : Real; return : Boolean = RationalFunctions::max(x, y) == 0.5; }
		calc def IntAbs { in a : Integer; return : Integer = IntegerFunctions::abs(a); }
		calc def NatMax { in a : Integer; in b : Integer; return : Integer = NaturalFunctions::max(a, b) + NaturalFunctions::min(b, a); }
		calc def Zero { in a : Real; return : Boolean = NumericalFunctions::isZero(a) or NumericalFunctions::isUnit(a); }
		calc def Trig { in t : Real; return : Real = sin(t) + cos(t) + tan(t) + cot(t); }
		calc def Arc { in x : Real; return : Real = arcsin(x) + arccos(x) + arctan(x); }
		calc def Deg { in t : Real; return : Real = deg(t) + rad(t) + pi; }
		calc def Exp { in x : Real; return : Real = exp(x) + ln(x); }
		calc def Log { in x : Real; in base : Real; return : Real = log(x, base); }
		calc def Atan2 { in y : Real; in x : Real; return : Real = atan2(y, x); }
		calc def NamedLib { in y : Real; in x : Real; return : Real = atan2(x = x, y = y); }
	}

	// Collections: homogeneous sequences with the interpreter's shape rules
	// (null, one value, many), one-based indexing, ranges, the sequence and
	// control library, `for`, and the scalarization of one-valued operands.
	package Seq {
		private import ScalarValues::*;
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		private import NumericalFunctions::*;
		private import CollectionFunctions::contains;

		calc def Sequence { in n : Integer; return : Integer = SequenceFunctions::size(1..n); }
		calc def Library { in a : Real; return : Real = RealFunctions::sum(a); }
		calc def Unbound { in n : Integer; attribute x : Integer; return : Integer = x + n; }
		calc def AddS { in x : Integer[0..*]; return : Integer = x + 1; }
		calc def AddS2 { in x : Integer[0..*]; return : Integer = 1 + x; }
		calc def SubS2 { in x : Integer[0..*]; return : Integer = 3 - x; }
		calc def SubR2 { in x : Real[0..*]; return : Real = 1 - x; }
		calc def AddNull { in x : Integer; return : Integer = x + null; }
		calc def AddNulls { in x : Integer; return : Integer = x + (null, null); }
		calc def SubNull { in x : Real; return : Real = x - null; }
		calc def MulS2 { in x : Integer[0..*]; return : Integer = 2 * x; }
		calc def AddR { in x : Real[0..*]; return : Real = x + 1.0; }
		calc def LtS { in x : Integer[0..*]; return : Boolean = x < 1; }
		calc def AndS { in x : Boolean[0..*]; return : Boolean = x and true; }
		calc def AndS2 { in x : Boolean[0..*]; return : Boolean = true and x; }
		calc def NotS { in x : Boolean[0..*] nonunique; return : Boolean = not x; }
		calc def IfS { in x : Boolean[0..*]; return : Integer = if x ? 1 else 2; }
		calc def NegS { in x : Integer[0..*]; return : Integer = -x; }
		calc def EqS { in x : Integer[0..*]; return : Boolean = x == 1; }
		calc def EqS2 { in x : Integer[0..*]; return : Boolean = x == (1); }
		calc def IdS { in x : Integer[0..*]; return : Boolean = x === 1; }
		calc def IdN { in x : Integer[0..*]; return : Boolean = x === null; }
		calc def IdE { in x : Integer[0..*]; in y : Integer[0..*]; return : Boolean = x === y; }
		calc def IxS { in x : Integer[0..*]; in i : Integer; return : Integer = x#(i); }
		calc def PowS { in x : Integer[0..*]; return : Integer = x ** 2; }
		calc def WhS { in x : Boolean[0..*]; attribute n : Integer = 0; while x { assign n := n + 1; } return : Integer = n; }
		calc def RetS { in x : Integer[0..*]; return : Integer[1] = x; }
		calc def LocS { in x : Integer[0..*]; attribute y : Integer = x; return : Integer[1] = y; }
		calc def LocU { in x : Integer[0..*]; attribute y : Integer; return : Integer[0..*] = y; }
		calc def LocU2 { in x : Integer; attribute y : Integer[0..*]; assign y := x; return : Integer[0..*] = y; }
		calc def MinE { in x : Integer[0..*]; return : Integer = x->minimize {in v; v}; }
		calc def MinR { in x : Integer[0..*]; return : Real = x->minimize {in v; v / 2}; }
		calc def RedN { in x : Integer[0..*]; return : Integer = x->reduce {in a; in b; a + b} + 1; }
		calc def FA { in x : Integer[0..*]; return : Boolean = x->forAll {in v; v > 0 or v / 0 > 1}; }
		calc def Col2 { in x : Integer[0..*]; return : Integer[0..*] nonunique = x->collect {in v; (v, v)}; }
		calc def Sz { in x : Integer[0..*]; return : Integer = size(x) + x->size(); }
		calc def Hd { in x : Integer[0..*]; return : Integer[1] = head(x); }
		calc def Hd2 { in x : Integer[0..*]; return : Integer[0..1] = head(x); }
		calc def CmpS { in x : Integer[0..*]; in y : Integer[0..*] nonunique; return : Boolean = x == y; }
		calc def Nst { in x : Integer[0..*]; return : Integer[0..*] nonunique = x->collect {in v; x->select {in w; w > v}}; }
		calc def Rng2 { in n : Integer; return : Integer = sum(1..n); }
		calc def M2 { in x : Integer[2..3]; return : Integer = size(x); }
		calc def Ret2 { in x : Integer[0..*]; return : Integer[2..3] = x; }
		calc def Ass { in x : Integer[0..*]; attribute y : Integer[1..2] = x; return : Integer = size(y); }
		calc def LocM1 { in x : Integer[0..*]; attribute y : Integer[1] = x; return : Integer = size(y); }
		calc def LocN { in x : Integer[0..*]; attribute y : Natural[0..*] = x; return : Integer = size(y); }
		calc def LocAny2 { in x : Integer[0..*]; attribute y[2] = x; return : Integer = size(y); }
		calc def Ret1 { in x : Integer[0..*]; return : Integer[1] = x; }
		calc def RetN { in x : Integer[0..*]; return : Natural[0..*] = x; }
		calc def Coal { in x : Integer[0..*]; return : Integer[1] = x ?? 5; }
		calc def Tern { in b : Boolean; in x : Integer[0..*]; return : Integer[0..*] = if b ? x else 7; }
		calc def Big { in n : Integer; return : Integer = size((1..n)->collect {in v; (v, v)}); }
		calc def Big2 { in n : Integer; attribute s : Integer[0..*] = 1..n; attribute t : Integer[0..*] = 1..n; return : Integer = size(s) + size(t); }
		calc def BigIn { in x : Integer[0..*]; return : Integer = size(x); }
		calc def BigW { in n : Integer; return : Real = RealFunctions::sum(1..n); }
		calc def LazyAnd { in x : Integer[0..*]; in n : Integer; return : Boolean = size(x) > 5 and x#(n) > 0; }
		calc def LazyOr { in x : Integer[0..*]; in n : Integer; return : Boolean = isEmpty(x) or x#(n) > 0; }
		calc def LazyImp { in x : Integer[0..*]; in n : Integer; return : Boolean = notEmpty(x) implies x#(n) > 0; }
		calc def LazyBig { in x : Integer[0..*]; in n : Integer; return : Boolean = isEmpty(x) or size((1..n)->collect {in v; (v, v)}) > 0; }
		calc def BodyLoc { in x : Integer[0..*]; return : Integer[0..*] = x->collect {in v : Integer; attribute d : Integer = v * 2; d + 1}; }
		calc def BodySel { in x : Integer[0..*]; return : Integer[0..*] = x->select {in v : Integer; attribute big : Boolean = v > 1; big}; }
		calc def BodyUnread { in x : Integer[0..*]; return : Integer[0..*] = x->collect {in v : Integer; attribute d : Integer = x#(9); v + 1}; }
		calc def BodyCond { in x : Integer[0..*]; return : Integer[0..*] = x->collect {in v : Integer; attribute d : Integer = x#(9); if v > 2 ? d else v}; }
		calc def BodyDoc { in x : Integer[0..*]; return : Integer[0..*] = x->collect {doc /* doubled, plus one */ in v : Integer; attribute d : Integer = v * 2; d + 1}; }
		calc def Cnt { in x : Integer[0..*]; return : Boolean = contains(x, 2); }
		calc def IncAt { in x : Integer[0..*]; in i : Integer; return : Integer[0..*] = includingAt(x, 9, i); }
		calc def Sub3 { in x : Integer[0..*]; in i : Integer; in j : Integer; return : Integer[0..*] = subsequence(x, i, j); }
		calc def ExAt { in x : Integer[0..*]; in i : Integer; in j : Integer; return : Integer[0..*] = excludingAt(x, i, j); }
		calc def Sub2 { in x : Integer[0..*]; in i : Integer; return : Integer[0..*] = subsequence(x, i); }
		calc def ExAt1 { in x : Integer[0..*]; in i : Integer; return : Integer[0..*] = (x->excludingAt(i), excludingAt((i, 9, 5), 1)); }
		calc def NullElems { in a : Integer; return : Integer[0..*] nonunique = (a, null, 7, (), (null, null), (a, null), size((null, a, ())), size((null, ()))); }
		calc def NullElemsReal { in a : Integer; return : Real[0..*] nonunique = (null, a, 2.5, ()); }
		calc def NullElemsText { in a : String; return : String[0..*] nonunique = ((), a, null); }
		calc def NullElemsSame { in a : Integer; attribute xs = (null, a); return : Boolean[0..*] nonunique = (xs == a, (a, null) == (null, a), (null, true)); }
		calc def ForR { in x : Integer[0..*]; attribute s : Real = 0.0; for v in x { assign s := s + v; } return : Real = s; }
		calc def Churn { in n : Integer; attribute i : Integer = 0; attribute total : Integer = 0; attribute keep : Integer[0..*] = (); while i < n { attribute s : Integer[0..*] = 1..100; assign total := total + size(s); assign keep := including(keep, i); assign i := i + 1; } return : Integer = total + size(keep); }
		calc def ChurnFor { in n : Integer; attribute keep : Real[0..*] nonunique = (); for i in 1..n { attribute s : Real[0..*] = (1..100)->collect {in v : Integer; v / 2}; if i % 2 == 0 { assign keep := including(keep, s#(i % 100 + 1)); } } return : Real[0..*] nonunique = keep; }
		calc def UntilSeq { in n : Integer; attribute i : Integer = 0; attribute keep : Integer[0..*] nonunique = (); attribute s : Integer[0..*] = (); loop { assign i := i + 1; assign s := including((), i * 10); assign keep := union(keep, (size(s) + 100, size(s) + 101, size(s) + 102)); } until s#(size(s)) >= n or size(including(s, i)) > 1 and i > 200; return : Integer[0..*] nonunique = keep; }
		calc def ChurnNest { in n : Integer; attribute keep : Integer[0..*] nonunique = (); attribute inner : Integer[0..*] = (); attribute i : Integer = 0; while i < n { assign inner := (); for v in 1..50 { assign inner := including(inner, v); } assign keep := including(keep, size(inner)); for w in keep { assign i := i + 0; } assign i := i + 1; } return : Integer = size(keep) + size(inner); }
		calc def ForB { in n : Integer; attribute s : Integer = 0; for v in 1..n { for w in 1..v { assign s := s + w; } } return : Integer = s; }
		calc def ForEmpty { in n : Integer; attribute s : Integer = 0; for '' in 1..n { assign s := s + ''; } return : Integer = s; }
		calc def RS { in x : Integer[0..*]; return : Real = RealFunctions::sum(x); }
		calc def MaxS { in x : Real[0..*]; return : Real = x->maximize {in v; v}; }
		// Unique by default: a repeated argument, result or assigned value is refused.
		calc def UniqI { in x : Integer[0..*]; return : Integer[0..*] = including(x, 1); }
		calc def UniqR { in x : Real[0..*]; return : Real[0..*] = x; }
		calc def UniqB { in x : Boolean[0..*]; return : Boolean[0..*] = x; }
		calc def UniqAs { in n : Integer; attribute keep : Integer[0..*] = (); for i in 1..n { assign keep := including(keep, i % 3); } return : Integer = size(keep); }
		calc def UniqLoc { in x : Integer[0..*]; attribute y : Integer[0..*] = x; return : Integer = size(y); }
		calc def UniqLocInit { in x : Integer[0..*] nonunique; attribute y : Integer[0..*] = x; return : Integer = size(y); }
		calc def UniqLocFree { in x : Integer[0..*] nonunique; attribute y : Integer[0..*] nonunique = x; return : Integer = size(y); }
		calc def UniqLocAny { in x : Integer[0..*] nonunique; attribute y = x; return : Integer = size(y); }
	}

	// Overloads: the declaration a call compiles to is the one its arguments
	// select, not the first its name is visible as. The sets are inherited:
	// distinct same-named elements from two imports would hide the name instead.
	package Overloads {
		part def ByFlag { calc def pick { in x : Boolean; return : Integer = 1; } }
		part def ByInt { calc def pick { in x : Integer; return : Integer = x * 2; } }
		part def ByReal { calc def pick { in x : Real; return : Real = x / 2.0; } }
		part def Both :> ByFlag, ByInt;
		part def Picks :> ByFlag, ByInt, ByReal {
			calc def PickInt { in n : Integer; return : Integer = pick(n); }
			calc def PickReal { in r : Real; return : Real = pick(r); }
			calc def PickFlag { in b : Boolean; return : Integer = pick(b); }
			calc def PickQualified { in n : Integer; return : Integer = Both::pick(n) + Both::pick(n > 0); }
		}
	}

	// Function values computed at run time: chosen, stored, returned, compared,
	// collected, and closures over the run of the body declaring them.
	package Closure {
		private import ScalarValues::*;
		private import ControlFunctions::*;
		private import SequenceFunctions::*;
		private import Base::*;
		private import Compiled::Fn::Apply;

		calc def Sq { in v : Real; return : Real = v * v; }
		calc def Half { in v : Real; return : Real = v / 2.0; }
		calc def Inc { in n : Integer; return : Integer = n + 1; }
		calc sqU : Sq;
		calc halfU : Half;
		calc incU : Inc;
		calc def Id { in calc f { in v : Real; return : Real; } return r = f; }
		calc def Pick { in b : Boolean; return r = if b ? sqU else halfU; }
		calc def PickId { in b : Boolean; return r = Id(if b ? Sq else Half); }
		calc def PickApply { in b : Boolean; in a : Real; return : Real = Apply(Pick(b), a); }
		calc def Chosen { in b : Boolean; in a : Real; return : Real = Apply(if b ? Sq else Half, a); }
		calc def Stored { in b : Boolean; in a : Real; attribute g = if b ? sqU else halfU; return : Real = Apply(g, a) + Apply(g, 1.0); }
		calc def Reassigned { in b : Boolean; in a : Real; ref g = sqU; if b { assign g := halfU; } return : Real = Apply(g, a); }
		calc def Eq { in b : Boolean; in c : Boolean; return : Boolean = Pick(b) == Pick(c); }
		calc def Ident { in b : Boolean; in c : Boolean; return : Boolean = Pick(b) === Pick(c); }
		calc def Neq { in b : Boolean; return : Boolean = Pick(b) != sqU; }
		calc def EqNum { in b : Boolean; return : Boolean = Pick(b) == 3; }
		calc def Same { in calc f { in v : Real; return : Real; } in calc g { in v : Real; return : Real; } return : Boolean = f == g; }
		calc def SameSq { in b : Boolean; return : Boolean = Same(Sq, if b ? Sq else Half); }
		calc def Pair { return r : Anything[0..*] = (sqU, halfU); }
		calc def AnyOne { in k : Integer; return r : Anything[0..*] = k; }
		calc def PairUntyped { return r = (sqU, halfU); }
		calc def PairApply { in a : Real; attribute s = (sqU, halfU); return : Real[0..*] = s->collect {in f; Apply(f, a)}; }
		calc def MixedKind { in b : Boolean; in a : Real; return : Real = Apply(if b ? sqU else RealFunctions::sqrt, a); }
		calc def ToStr { in b : Boolean; return : String = BaseFunctions::ToString(Pick(b)); }
		calc def ReturnedApply { in a : Real; return : Real = Apply(Id(Sq), a); }
		calc def NullF { in b : Boolean; return r = if b ? sqU else null; }
		calc def Includes { in b : Boolean; return r = (sqU, halfU)->includes(Pick(b)); }
		calc def Unique { in b : Boolean; attribute s : Anything[0..*] nonunique = (sqU, Pick(b)); attribute u : Anything[0..*] = s; return r = u->size(); }
		calc def SeqFmt { in b : Boolean; return r : Anything[0..*] = (Pick(b), halfU); }
		calc def Indexed { in b : Boolean; attribute s = (Pick(b), halfU); return r = Apply(s#(1), 2.0); }
		calc def Selected { in b : Boolean; attribute s = (sqU, halfU, Pick(b)); return r = s->select {in f; f == sqU}->size(); }
		// Functions are not numbers, Booleans or ordered.
		calc def Lt { in b : Boolean; return : Boolean = Pick(b) < Pick(b); }
		calc def Plus { in b : Boolean; return r = Pick(b) + 1; }
		calc def Neg { in b : Boolean; return r = -Pick(b); }
		calc def Not { in b : Boolean; return r = not Pick(b); }
		calc def MulR { in b : Boolean; return r = 2 * Pick(b); }
		calc def CondF { in b : Boolean; return r = if Pick(b) ? 1 else 2; }
		calc def StmtIf { in b : Boolean; attribute x : Integer = 1; if Pick(b) { assign x := 2; } return r = x; }

		// Closures: a body-local calc reads the bindings of the run declaring it.
		calc def Local { in k : Real; in a : Real; calc scale { in v : Real; return : Real = v * k; } return : Real = Apply(scale, a) + scale(1.0); }
		calc def Mk { in k : Real; calc s { in v : Real; return : Real = v * k; } return r = s; }
		calc def MkApply { in k : Real; in a : Real; return : Real = Apply(Mk(k), a); }
		calc def MkSame { in k : Real; calc s { in v : Real; return : Real = v * k; } return : Boolean = s == s; }
		calc def MkTwice { in k : Real; return : Boolean = Mk(k) == Mk(k); }
		calc def MkPair { in k : Real; attribute f = Mk(k); attribute g = Mk(k + 1.0); return r = Apply(f, 1.0) + Apply(g, 1.0); }
		calc def Late { in k : Real; attribute m : Real = k + 1.0; calc s { in v : Real; return : Real = v * m; } return : Real = Apply(s, 2.0); }
		calc def Rec { in k : Real; calc s { in v : Real; return : Real = if v > 3.0 ? v else s(v + k); } return r = s(1.0); }
		calc def Sib { in k : Real; calc u { in v : Real; return : Real = v + k; } calc s { in v : Real; return r = u; } return r = Apply(s(1.0), 2.0); }
		calc def SibEq { in k : Real; calc u { in v : Real; return : Real = v + k; } calc s { in v : Real; return r = u; } return r = s(1.0) == u; }
		calc def Inner { in k : Real; calc s { in v : Real; calc t { in w : Real; return : Real = w + k + v; } return : Real = t(1.0); } return : Real = s(2.0); }
		calc def ChooseClosure { in b : Boolean; in k : Real; calc s { in v : Real; return : Real = v * k; } attribute g = if b ? s else sqU; return r = Apply(g, 3.0); }
		calc def IntClosure { in n : Integer; calc s { in m : Integer; return : Integer = m + n; } return r = s(n); }
		calc def ClosureSeq { in k : Real; calc s { in v : Real; return : Real = v + k; } attribute fs = (s, sqU, s); return r = fs->collect {in f; Apply(f, 2.0)}; }
		calc def ClosureUnique { in k : Real; attribute fs : Anything[0..*] nonunique = (Mk(k), Mk(k)); attribute u : Anything[0..*] = fs; return r = u->size(); }
		// What a closure captures: every kind of value a body binds.
		calc def ApplyS { in calc f { in n : Integer; return : String; } in n : Integer; return : String = f(n); }
		calc def MkStr { in s : String; calc f { in n : Integer; return : String = StringFunctions::Substring(s, 1, n); } return r = f; }
		calc def StrClosure { in s : String; in n : Integer; return : String = ApplyS(MkStr(s), n); }
		calc def SeqClosure { in k : Real; attribute xs : Real[0..*] = (k, k * 2.0); calc f { in v : Real; return : Real = v * xs#(2); } return : Real = Apply(f, 3.0); }
		calc def FnClosure { in b : Boolean; attribute g = Pick(b); calc f { in v : Real; return : Real = Apply(g, v) + 1.0; } return : Real = Apply(f, 3.0); }
		// What a closure captures outlives the loop passes after it is made.
		calc def KeptStr { in s : String; in n : Integer; attribute t : String = s; attribute g = MkStr(s); for i in 1..n { assign t := t + s; if i == 2 { assign g := MkStr(s + "xyz"); } } return : String = ApplyS(g, 2) + t; }
		calc def MkSeq { in xs : Real[0..*] nonunique; calc f { in v : Real; return : Real = v * xs#(size(xs)); } return r = f; }
		calc def KeptSeq { in k : Real; in n : Integer; attribute junk : Real[0..*] nonunique = (); attribute g = MkSeq((k, k * 2.0)); for i in 1..n { assign junk := (junk, k); if i == 2 { assign g := MkSeq((k, k * 3.0)); } } return : Real = Apply(g, 3.0) + size(junk); }
		calc def MkWords { in ws : String[0..*] nonunique; calc f { in n : Integer; return : String = ws#(n); } return r = f; }
		calc def KeptWords { in s : String; in n : Integer; attribute junk : String = s; attribute g = MkWords((s, s + "b")); for i in 1..n { assign junk := junk + s; if i == 2 { assign g := MkWords((s + "c", s + "d")); } } return : String = ApplyS(g, 2) + junk; }
		calc def BoolClosure { in b : Boolean; calc f { in v : Real; return : Real = if b ? v else -v; } return : Real = Apply(f, 2.0); }
		calc def EnumClosure { in c : Compiled::E::Color; calc f { in v : Real; return : Real = if c == Compiled::E::Color::red ? v else 0.0; } return : Real = Apply(f, 2.0); }
	}

	// Function values: a calc bound to an `in calc` parameter is compiled once
	// per calc it is applied to, so every call through the parameter is direct.
	package Fn {
		private import ScalarValues::*;
		private import SampledFunctions::*;

		calc def Sq { in v : Real; return : Real = v * v; }
		calc def Half { in v : Real; return : Real = v / 2.0; }
		calc def Recip { in v : Real; return : Real = 1.0 / v; }
		calc def Inc { in n : Integer; return : Integer = n + 1; }
		calc def Quarter { in n : Integer; return : Integer = n * 4611686018427387904; }
		calc def AddBoth { in x : Real; in y : Real; return : Real = x + y; }
		// A calc usage with an unsupplied input reads as a function value.
		calc sqUsage : Sq;

		calc def Apply { in calc f { in v : Real; return : Real; } in a : Real; return : Real = f(a); }
		calc def ApplySq { in a : Real; return : Real = Apply(Sq, a); }
		calc def ApplyUsage { in a : Real; return : Real = Apply(sqUsage, a); }
		calc def ApplyRecip { in a : Real; return : Real = Apply(Recip, a); }
		calc def ApplySqrt { in a : Real; return : Real = Apply(RealFunctions::sqrt, a); }
		calc def ToInt { in calc f { in v : Real; return : Integer; } in a : Real; return : Integer = f(a); }
		calc def ApplyFloor { in a : Real; return : Integer = ToInt(RealFunctions::floor, a); }
		calc def CondApply { in b : Boolean; in a : Real; return : Real = if b ? Apply(Sq, a) else Apply(Half, a); }
		// The parameter is passed on, and the same calc is applied to two functions.
		calc def Pass { in calc g { in v : Real; return : Real; } in a : Real; return : Real = Apply(g, a) + Apply(Half, a); }
		calc def PassSq { in a : Real; return : Real = Pass(Sq, a); }
		calc def Iterate { in calc f { in v : Real; return : Real; } in n : Integer; in a : Real; return : Real = if n == 0 ? a else Iterate(f, n - 1, f(a)); }
		calc def IterateSq { in n : Integer; in a : Real; return : Real = Iterate(Sq, n, a); }
		calc def Two { in calc f { in v : Real; return : Real; } in calc g { in v : Real; return : Real; } in a : Real; return : Real = f(a) - g(a); }
		calc def TwoSq { in a : Real; return : Real = Two(Sq, Half, a) * Two(Half, Sq, a); }
		// A named argument names the applied calc's own parameter.
		calc def ByName { in calc f { in v : Real; return : Real; } in a : Real; return : Real = f(v = a); }
		calc def ByNameSq { in a : Real; return : Real = ByName(a = a, f = Sq); }
		calc def IntApply { in calc f { in n : Integer; return : Integer; } in n : Integer; return : Integer = f(n); }
		calc def IntBoth { in n : Integer; return : Integer = IntApply(Inc, n) + IntApply(Quarter, n); }
		// A two-argument calc applied through a two-argument parameter.
		calc def Fold2 { in calc f { in x : Real; in y : Real; return : Real; } in a : Real; in b : Real; return : Real = f(a, b); }
		calc def Fold2Add { in a : Real; in b : Real; return : Real = Fold2(AddBoth, a, b); }
		// A parameter typed by a calc takes that calc, a usage typed by it, or a
		// specialization of it, and passes it on to another typed parameter.
		calc def SubSq :> Sq;
		calc def ApplyTyped { in calc f : Sq { in v : Real; return : Real; } in a : Real; return : Real = f(a); }
		calc def ApplyTypedOnly { in calc f : Sq; in a : Real; return : Real = ApplyTyped(f, a); }
		calc def TypedSq { in a : Real; return : Real = ApplyTyped(Sq, a) + ApplyTypedOnly(Sq, a); }
		calc def TypedUsage { in a : Real; return : Real = ApplyTyped(sqUsage, a) + ApplyTypedOnly(sqUsage, a); }
		calc def TypedSub { in a : Real; return : Real = ApplyTyped(SubSq, a) + ApplyTypedOnly(SubSq, a); }
		// A parameter is named by its qualified name too, through the calc declaring
		// it, and a member-less specialization runs the body it inherits.
		calc def ApplyQual { in calc f { in v : Real; return : Real; } in a : Real; return : Real = ApplyQual::f(a) + Compiled::Fn::ApplyQual::f(1.0); }
		calc def SubApplyQual :> ApplyQual;
		calc def QualSq { in a : Real; return : Real = ApplyQual(Sq, a) + SubApplyQual(Half, a); }
		calc def QualByName { in calc f { in v : Real; return : Real; } in a : Real; return : Real = QualByName::f(v = a) + Pass(QualByName::f, a); }
		calc def QualByNameSq { in a : Real; return : Real = QualByName(Sq, a); }
		calc def QualRange { in calc f { in v : Real; return : Real; } in xs : Real[0..*]; return : Real[0..*] = Range(Sample(QualRange::f, xs)); }
		calc def QualRecipRange { in xs : Real[0..*]; return : Real[0..*] = QualRange(Recip, xs); }

		// Sampling: the domain in order, the calc at each, failing at the first that fails.
		calc def RangeOf { in calc f { in v : Real; return : Real; } in xs : Real[0..*]; attribute s : SampledFunction = Sample(f, xs); return : Real[0..*] = Range(s); }
		calc def SqRange { in xs : Real[0..*]; return : Real[0..*] = RangeOf(Sq, xs); }
		calc def RecipRange { in xs : Real[0..*]; return : Real[0..*] = RangeOf(Recip, xs); }
		calc def HalfDomain { in xs : Real[0..*]; return : Real[0..*] = Domain(Sample(Half, xs)); }
		calc def IncBoth { in xs : Integer[0..*]; attribute s : SampledFunction = Sample(Inc, xs); return : Integer[0..*] = SequenceFunctions::union(Domain(s), Range(s)); }
		calc def QuarterRange { in xs : Integer[0..*]; return : Integer[0..*] = Range(Sample(Quarter, xs)); }
		calc def SqrtRange { in xs : Real[0..*]; return : Real[0..*] = Range(Sample(RealFunctions::sqrt, xs)); }
		calc def UsageRange { in xs : Real[0..*]; return : Real[0..*] = Range(Sample(sqUsage, xs)); }
		calc def SumRange { in xs : Real[0..*]; return : Real = RealFunctions::sum(Range(Sample(Sq, xs))); }
		// Parentheses around `Sample(…)` or a function value are the expression itself.
		calc def ParenSample { in xs : Real[0..*]; attribute s : SampledFunction = (Sample(Sq, xs)); return : Real[0..*] = Range(s); }
		calc def ParenDomain { in xs : Real[0..*]; return : Real[0..*] = SequenceFunctions::union(Domain((Sample(Recip, xs))), Range((Sample((Sq), xs)))); }
		calc def ParenApply { in a : Real; return : Real = Apply((Sq), a); }
		// A literal null domain samples to `[]`, typed by the sampled calc's parameter.
		calc def NullDomain { in a : Real; attribute s : SampledFunction = Sample(Sq, null); return : Real[0..*] = SequenceFunctions::union(Domain(s), Range(s)); }
		calc def NullRange { in n : Integer; return : Integer[0..*] = Range(Sample(Inc, null)); }
		calc def NullSqrtRange { in a : Real; return : Real[0..*] = Range(Sample(RealFunctions::sqrt, null)); }
		calc def NullSum { in a : Real; return : Real = RealFunctions::sum(Range(Sample(Sq, null))) + a; }
		// A library function's declared parameter types its null domain: Integer for IntegerFunctions::abs.
		calc def NullAbsRange { in n : Integer; return : Integer[0..*] = Range(Sample(IntegerFunctions::abs, null)); }
		calc def NullAbsDomain { in n : Integer; attribute s : SampledFunction = Sample(IntegerFunctions::abs, null); return : Integer[0..*] = SequenceFunctions::union(Domain(s), Range(s)); }
		// A SampledFunction a body declares is taken at each read of it, as any body-local is.
		calc def BodySample { in xs : Integer[0..*]; return : Integer[0..*] = xs->ControlFunctions::collect { in x : Integer; attribute s : SampledFunction = Sample(Inc, 1..x); SequenceFunctions::size(Domain(s)) + SequenceFunctions::size(Range(s)) }; }
		calc def BodySampleRecip { in xs : Real[0..*]; return : Real[0..*] = xs->ControlFunctions::collect { in x : Real; attribute s : SampledFunction = Sample(Recip, (x, x - 1.0)); RealFunctions::sum(Range(s)) }; }
		calc def BodySampleUnread { in xs : Real[0..*]; return : Real[0..*] = xs->ControlFunctions::collect { in x : Real; attribute s : SampledFunction = Sample(Recip, x); x }; }
		// Sample, Domain and Range are library calcs: each is one frame against the
		// recursion budget, and each Domain or Range read collects its own sequence.
		calc def Down { in n : Integer; return : Integer = if n == 0 ? 0 else Down(n - 1); }
		calc def DownDirect { in n : Integer; return : Integer = Down(n); }
		calc def DownRange { in n : Integer; return : Integer[0..*] = Range(Sample(Down, n)); }
		calc def DownDomain { in n : Integer; attribute s : SampledFunction = Sample(Down, n); return : Integer[0..*] = Domain(s); }
		// The domain is Sample's argument, so it is computed before Sample's frame is entered.
		calc def Deep { in n : Integer; return : Integer[0..*] = if n == 0 ? (1) else Deep(n - 1); }
		calc def DeepRange { in n : Integer; return : Integer[0..*] = Range(Sample(Inc, Deep(n))); }
		calc def DeepDomain { in n : Integer; attribute s : SampledFunction = Sample(Inc, Deep(n)); return : Integer[0..*] = Domain(s); }
		calc def SizeDomain { in n : Integer; in k : Integer; attribute s : SampledFunction = Sample(Inc, 1..n); return : Integer = SequenceFunctions::size(1..k) + SequenceFunctions::size(Domain(s)); }
		calc def SizeRange { in n : Integer; in k : Integer; attribute s : SampledFunction = Sample(Inc, 1..n); return : Integer = SequenceFunctions::size(1..k) + SequenceFunctions::size(Range(s)); }
		// Each SamplePair taken is three elements: its domainValue, its rangeValue and
		// its place among the samples, charged on top of the domain it is taken over.
		calc def SamplePairs { in k : Integer; attribute s : SampledFunction = Sample(Inc, (1..k)->ControlFunctions::select { in x : Integer; x < 3 }); return : Integer = SequenceFunctions::size(Range(s)); }
	}
	// Integers beyond int64: exact as the interpreter's, refused by the C target
	// wherever a result may leave int64.
	package Wide {
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		private import NumericalFunctions::*;
		calc def Lit { in x : Integer; return : Integer = 123456789012345678901234567890 * x - 9223372036854775808; }
		calc def Pow { in x : Integer; return : Integer = x ** 70; }
		calc def Halves { in x : Integer; return : Boolean = (x ** 70) / (x ** 69) == x; }
		calc def Mod { in x : Integer; return : Integer = (x ** 70) % 7; }
		calc def Huge { in x : Integer; return : Integer = x ** 2000000; }
		calc def Sum { in xs : Integer[0..*] nonunique; return : Integer = sum(xs); }
		calc def Product { in xs : Integer[0..*] nonunique; return : Integer = product(xs); }
		calc def Idx { in xs : Integer[0..*]; in i : Integer; return : Integer = xs#(i); }
		calc def Rng { in lo : Integer; return : Integer[0..*] = lo..(lo + 2); }
		calc def Uniq { in xs : Integer[0..*]; return : Integer = size(xs); }
		calc def Has { in xs : Integer[0..*]; in x : Integer; return : Boolean = includes(xs, x); }
		calc def Gt { in x : Integer; in r : Real; return : Boolean = x > r; }
		calc def Lt { in r : Real; in x : Integer; return : Boolean = r < x; }
		calc def Widen { in x : Integer; return : Real = x * 1.0; }
		calc def Nat { in x : Natural; return : Natural = x * x; }
		calc def Least { in xs : Integer[0..*]; return : Integer = xs->minimize {in v : Integer; v}; }
		calc def Compare { in a : Integer; in b : Integer; return : Boolean = a < b and b >= a and a != b; }
		// Integers beyond int64 held across the storage a loop, a record and a closure release.
		calc def Fact { in n : Integer; attribute f : Integer = 1; for i in 1..n { assign f := f * i; } return : Integer = f; }
		calc def Climb { in n : Integer; attribute f : Integer = n * n * n * n * n; attribute g : Integer = 1; attribute steps : Integer = 0; while g < f { assign g := g * n; assign steps := steps + 1; } return : Integer = g - f + steps; }
		calc def Powers { in n : Integer; attribute xs : Integer[0..*] nonunique = (); attribute p : Integer = 1; for i in 1..n { assign p := p * 4294967296 - i; assign xs := including(xs, p); } return : Integer[0..*] nonunique = xs; }
		calc def PowerSum { in n : Integer; attribute xs : Integer[0..*] nonunique = (); attribute p : Integer = 1; for i in 1..n { assign p := p * -4294967297; assign xs := including(xs, p); } return : Integer = sum(xs) + size(xs->select {in v : Integer; v > 18446744073709551616}); }
		attribute def Held { attribute n : Integer; attribute ns : Integer[0..*] nonunique; }
		calc def InRecord { in n : Integer; attribute h : Held = new Held(n * n * n, (n, n * n)); attribute junk : Integer[0..*] nonunique = (); for i in 1..20 { assign junk := including(junk, n * i); } return : Integer = h.n + h.ns#(2) + size(junk); }
		calc def ApplyI { in calc f { in m : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }
		calc def Captured { in n : Integer; attribute k : Integer = n * n; calc s { in m : Integer; return : Integer = m * k; } ref g = s; attribute junk : Integer[0..*] nonunique = (); for i in 1..20 { assign junk := including(junk, k * i); } return : Integer = ApplyI(g, n) + size(junk); }
		calc def Text { in n : Integer; return : String = "<" + IntegerFunctions::ToString(n * n) + ">"; }
		calc def Digits { in n : Integer; return : Integer = StringFunctions::Length(IntegerFunctions::ToString(n ** 40)); }
		calc def InReal { in n : Integer; attribute r : Real = n * n; return : Real = r - 1; }
		calc def Floored { in r : Real; return : Integer = RealFunctions::floor(r) + 1; }
		calc def Extremes { in xs : Integer[0..*] nonunique; return : Integer = max(xs#(1), xs#(2)) - min(xs#(1), xs#(2)) + abs(xs#(1)); }
		calc def Whole { in n : Integer; return : Integer = RealFunctions::floor(n) - RealFunctions::round(n) + RealFunctions::floor(n); }
		calc def RealAbs { in n : Integer; return : Real = RealFunctions::abs(n); }
		calc def RealMost { in n : Integer; in r : Real; return : Real = RealFunctions::max(n, r); }
		calc def RealLeast { in n : Integer; in r : Real; return : Real = RealFunctions::min(n, r); }
		calc def Span { in lo : Integer; in hi : Integer; return : Integer[0..*] = lo..hi; }
		calc def SpanSize { in lo : Integer; in hi : Integer; return : Integer = size(lo..hi); }
	}
	// Loops whose Integer arithmetic the C target compiles: a Real counter, and
	// Integers only sized, indexed and ranged.
	package Loop {
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		calc def Churn { in n : Real; attribute i : Real = 0.0; attribute total : Real = 0.0; attribute keep : Real[0..*] = (); while i < n { attribute s : Integer[0..*] = 1..100; assign total := total + size(s); assign keep := including(keep, i); assign i := i + 1.0; } return : Real = total + size(keep); }
		calc def ChurnFor { in n : Integer; attribute keep : Real[0..*] nonunique = (); for i in 1..n { attribute s : Real[0..*] = (1..100)->collect {in v : Integer; v / 2}; if i % 2 == 0 { assign keep := including(keep, s#(size(s))); } } return : Real[0..*] nonunique = keep; }
		calc def ChurnNest { in n : Real; attribute keep : Integer[0..*] nonunique = (); attribute inner : Integer[0..*] = (); attribute i : Real = 0.0; while i < n { assign inner := (); for v in 1..50 { assign inner := including(inner, v); } assign keep := including(keep, size(inner)); for w in keep { assign i := i + 0.0; } assign i := i + 1.0; } return : Real = size(keep) * 1.0 + size(inner); }
	}
	// Integers written to Real-typed features stay Integers, as the
	// interpreter keeps them: arithmetic, comparison, identity, printing and
	// collections over a value whose kind is known only at run time.
	package Num {
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		private import NumericalFunctions::*;
		calc def Keep { in a : Real; return : Real = a; }
		calc def Local { in a : Integer; attribute r : Real = a; return : Real = r; }
		calc def Twice { in a : Integer; attribute r : Real = a; return : Real = r * 2 + 1; }
		calc def Plus { in a : Integer; in b : Real; attribute r : Real = a; return : Real = r + b; }
		calc def Half { in a : Integer; attribute r : Real = a; return : Real = r / 2; }
		calc def Recip { in a : Integer; attribute r : Real = a; return : Real = r ** -1; }
		calc def Square { in a : Integer; attribute r : Real = a; return : Real = r ** 2; }
		calc def Same { in a : Integer; attribute r : Real = a; return : Boolean = r === 3; }
		calc def SameReal { in a : Integer; attribute r : Real = a; return : Boolean = r === 3.0; }
		calc def Equal { in a : Integer; attribute r : Real = a; return : Boolean = r == 3.0 and r != 4; }
		calc def Less { in a : Integer; in b : Real; attribute r : Real = a; return : Boolean = r < b; }
		calc def Pick { in c : Boolean; in a : Integer; return : Real = if c ? a else 2.5; }
		calc def Assigned { in n : Integer; attribute r : Real = 0.5; for i in 1..n { assign r := i; } return : Real = r; }
		calc def Identity { in x : Real; in y : Integer; return : Boolean = x === y; }
		calc def MixLit { in a : Integer; return : Real[0..*] = (a, 2.5, 3); }
		calc def Collect { in x : Real[0..*]; return : Real[0..*] = x->collect {in v; v * 2}; }
		calc def Sum { in a : Integer; return : Real = sum((a, 2.5)); }
		calc def SumInts { in a : Integer; return : Real = sum((a, 2)); }
		calc def Least { in a : Integer; return : Real = (a, 2.5)->minimize {in v; v}; }
		calc def Unique { in a : Integer; attribute x : Real[0..*] = (a, 1.0); return : Real[0..*] = x; }
		calc def Has { in a : Integer; return : Boolean = includes((a, 2.5), 3.0); }
		calc def Coalesce { in x : Integer[0..*]; return : Real = x ?? 5.5; }
		calc def Equality { in x : Integer[0..*]; in y : Real[0..*]; return : Boolean = x == y; }
		calc def SameSeq { in x : Integer[0..*]; in y : Real[0..*]; return : Boolean = same(x, y); }
		calc def SameLit { return : Boolean = same((1), (1.0)); }
		calc def SameMix { return : Boolean = same((1, 2.5), (1.0, 2.5)); }
		calc def SameParam { in a : Real; return : Boolean = same((a, 2.5), (1, 2.5)); }
		calc def SameHeld { in a : Integer; attribute r : Real = a; return : Boolean = same((r, 2.5), (1.0, 2.5)); }
		calc def SameHeldInt { in a : Integer; attribute r : Real = a; return : Boolean = same((r), (1)); }
		calc def IdSeq { in x : Integer[0..*]; in y : Real[0..*]; return : Boolean = x === y; }
		calc def IdMix { return : Boolean = (1, 2.5) === (1.0, 2.5); }
		calc def IdMixKept { return : Boolean = (1, 2.5) === (1, 2.5); }
		calc def NidMix { return : Boolean = (1, 2.5) !== (1.0, 2.5); }
		calc def IdParam { in a : Real; return : Boolean = (a, 2.5) === (1, 2.5); }
		calc def IdHeld { in a : Integer; attribute r : Real = a; return : Boolean = (r, 2.5) === (1.0, 2.5); }
		calc def IdNested { in a : Real; return : Boolean = ((a, 1), 2.5) === ((1, 1.0), 2.5); }
		calc def EqMix { return : Boolean = (1, 2.5) == (1.0, 2.5); }
		calc def Union { in x : Integer[0..*]; in y : Real[0..*]; return : Real[0..*] = union(x, y); }
		calc def Floor { in a : Integer; attribute r : Real = a; return : Integer = RealFunctions::floor(r); }
		calc def Max { in a : Integer; attribute r : Real = a; return : Real = max(r, 2.5); }
	}
	package E {
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		enum def Color { enum red; enum green; enum blue; }
		enum def Shade { enum red; enum dark; }
		calc def Id { in c : Color; return : Color = c; }
		calc def Red { return : Color = Color::red; }
		calc def IsRed { in c : Color; return : Boolean = c == Color::red; }
		calc def NotRed { in c : Color; return : Boolean = c != Color::red; }
		calc def Same { in a : Color; in b : Color; return : Boolean = a === b; }
		calc def Cross { in c : Color; return : Boolean = c == Shade::red; }
		calc def VsInt { in c : Color; return : Boolean = c == 3; }
		calc def VsText { in c : Color; return : Boolean = c != "Color::red"; }
		calc def Pick { in b : Boolean; return : Color = if b ? Color::red else Color::blue; }
		calc def Add { in c : Color; return : Color = c + 1; }
		calc def Mul { in c : Color; in r : Real; return : Real = r * c; }
		calc def Less { in a : Color; in b : Color; return : Boolean = a < b; }
		calc def AtLeast { in a : Color; return : Boolean = 1 >= a; }
		calc def Neg { in c : Color; return : Color = -c; }
		calc def Text { in c : Color; return : String = BaseFunctions::ToString(c); }
		calc def Seq { in c : Color; return : Color[0..*] = (c, Color::green); }
		calc def Unique { in c : Color; attribute x : Color[0..*] = (c, Color::red); return : Color[0..*] = x; }
		calc def Has { in c : Color; return : Boolean = includes((Color::red, Color::blue), c); }
		calc def Count { in x : Color[0..*]; return : Integer = size(x); }
		calc def SeqEq { in x : Color[0..*]; return : Boolean = x == (Color::red, Color::green); }
		calc def Reds { in x : Color[0..*]; return : Color[0..*] = x->select {in v : Color; v == Color::red}; }
	}
	package Str {
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		private import StringFunctions::*;
		calc def Concat { in a : String; in b : String; return : String = a + b; }
		calc def Lit { return : String = "héllo, \"w\"\\\n" + "!"; }
		calc def Len { in a : String; return : Integer = Length(a); }
		calc def Sub { in a : String; in l : Integer; in u : Integer; return : String = Substring(a, l, u); }
		calc def Less { in a : String; in b : String; return : Boolean = a < b; }
		calc def AtMost { in a : String; in b : String; return : Boolean = a <= b; }
		calc def More { in a : String; in b : String; return : Boolean = a > b; }
		calc def AtLeast { in a : String; in b : String; return : Boolean = a >= b; }
		calc def Eq { in a : String; in b : String; return : Boolean = a == b; }
		calc def Neq { in a : String; in b : String; return : Boolean = a != b; }
		calc def Same { in a : String; in b : String; return : Boolean = a === b; }
		calc def EqNum { in a : String; return : Boolean = a == 3; }
		calc def IntStr { in n : Integer; return : String = IntegerFunctions::ToString(n); }
		calc def NatStr { in n : Integer; return : String = NaturalFunctions::ToString(n); }
		calc def RealStr { in r : Real; return : String = RealFunctions::ToString(r); }
		calc def BoolStr { in b : Boolean; return : String = BooleanFunctions::ToString(b); }
		calc def StrStr { in a : String; return : String = StringFunctions::ToString(a); }
		calc def BaseStr { in n : Integer; return : String = BaseFunctions::ToString(n); }
		calc def Pick { in b : Boolean; return : String = if b ? "yes" else "no"; }
		calc def Local { in a : String; attribute s : String = a + a; return : Integer = Length(s); }
		calc def Seq { in a : String; return : String[0..*] = (a, "x", a); }
		calc def Unique { in a : String; attribute x : String[0..*] = (a, "x"); return : String[0..*] = x; }
		calc def Lengths { in x : String[0..*]; return : Integer[0..*] = x->collect {in s : String; Length(s)}; }
		calc def Has { in a : String; return : Boolean = includes(("p", "q"), a); }
		calc def Joined { in x : String[0..*]; return : String[1] = x->reduce {in a : String; in b : String; a + "," + b}; }
		calc def Build { in a : String; in n : Integer; attribute s : String = ""; while Length(s) < n { assign s := s + a; } return : String = s; }
		calc def Names { in n : Integer; attribute keep : String[0..*] = (); while size(keep) < n { assign keep := including(keep, "n" + IntegerFunctions::ToString(size(keep))); } return : String[0..*] = keep; }
		calc def ForS { in x : String[0..*]; attribute s : String = ""; for v in x { assign s := s + v + ";"; } return : String = s; }
		calc def Ctrl { in a : String; return : String = "\b\t\f\r" + a; }
	}
	package Rec {
		private import ScalarValues::*;
		private import SequenceFunctions::*;
		attribute def Point { attribute x : Real; attribute y : Real; }
		attribute def Scaled { attribute k : Real; calc scale { in v : Real; return : Real = v * k; } calc twice { in v : Real; return : Real = scale(scale(v)); } }
		attribute def Seg { attribute a : Point; attribute b : Point; }
		attribute def Def { attribute x : Real; attribute y : Real default 3.0; attribute z : Real default 0.1; }
		attribute def Many { attribute xs : Real[0..*] nonunique; }
		attribute def Counted { attribute n : Natural; }
		calc def Apply { in calc f { in v : Real; return : Real; } in a : Real; return : Real = f(a); }
		calc def Read { in a : Real; return : Real = new Point(a, 2.0).x; }
		calc def Local { in a : Real; attribute p : Point = new Point(a, 2.0); return : Real = p.x + p.y; }
		calc def Named { in a : Real; return : Real = new Point(y = 2.0, x = a).y; }
		calc def SameObject { in a : Real; attribute p : Point = new Point(a, a); return : Boolean = p == p; }
		calc def Alias { in a : Real; attribute p : Point = new Point(a, a); attribute q : Point = p; return : Boolean = p === q and not (p != q); }
		calc def EqualFeatures { in a : Real; return : Boolean = new Point(a, a) == new Point(a, a); }
		calc def EqualIdent { in a : Real; return : Boolean = new Point(a, a) === new Point(a, a); }
		calc def NotEqual { in a : Real; return : Boolean = new Point(a, a) != new Point(a, a); }
		calc def Nested { in a : Real; attribute s : Seg = new Seg(new Point(a, 1.0), new Point(2.0, a)); return : Real = s.b.y + s.a.x; }
		calc def Chained { in a : Real; return : Real = new Seg(new Point(a, 1.0), new Point(2.0, a)).b.y; }
		calc def Receiver { in a : Real; attribute s : Scaled = new Scaled(a); return : Real = s.scale(2.0); }
		calc def ReceiverInner { in a : Real; attribute s : Scaled = new Scaled(a); return : Real = s.twice(2.0); }
		calc def Passed { in a : Real; attribute s : Scaled = new Scaled(a); return : Real = Apply(s.scale, 3.0); }
		calc def Stored { in a : Real; attribute s : Scaled = new Scaled(a); ref f = s.scale; return : Real = Apply(f, 5.0) + Apply(f, 1.0); }
		calc def Chosen { in b : Boolean; attribute s : Scaled = new Scaled(2.0); attribute t : Scaled = new Scaled(3.0); attribute f = if b ? s.scale else t.scale; return : Real = Apply(f, 1.5); }
		calc def ClosureSame { in a : Real; attribute s : Scaled = new Scaled(a); attribute t : Scaled = s; return : Boolean = s.scale == t.scale; }
		calc def ClosureOther { in a : Real; attribute s : Scaled = new Scaled(a); return : Boolean = s.scale == new Scaled(a).scale; }
		calc def Defaulted { in a : Real; return : Real = new Def(a).y; }
		calc def Overridden { in a : Real; return : Real = new Def(a, 1.0).y; }
		calc def DefaultedTenth { in a : Real; return : Real = new Def(a).z; }
		calc def SeqFeature { in a : Real; return : Real[0..*] = new Many((a, a, 1.0)).xs; }
		calc def SeqEmpty { in a : Real; return : Integer = size(new Many().xs); }
		calc def InSeq { in a : Real; attribute p : Point = new Point(a, 1.0); attribute ps : Point[0..*] = (p, new Point(2.0, a), p); return : Boolean = ps#(1) == ps#(3) and ps#(1) != ps#(2); }
		calc def SeqIdent { in a : Real; attribute p : Point = new Point(a, 1.0); return : Boolean = (p, p) == (p, p) and (p, new Point(a, 1.0)) != (p, new Point(a, 1.0)); }
		calc def Make { in a : Real; return : Point = new Point(a, a + 1.0); }
		calc def Returned { in a : Real; return : Real = Make(a).y; }
		calc def IntKept { in a : Real; return : Real = new Point(a, 1).y; }
		calc def RecVsNum { in a : Real; return : Boolean = new Point(a, a) == a; }
		calc def NullCmp { in a : Real; return : Boolean = new Point(a, a) == null; }
		calc def TooMany { in a : Real; return : Real = new Point(a, (1.0, 2.0)).y; }
		calc def Range { in n : Integer; return : Integer = new Counted(n).n; }
		attribute def Box { attribute b : Boolean; }
		attribute def Label { attribute s : String; }
		calc def Id { in v : Real; return : Real = v; }
		calc def NatId { in n : Natural; return : Integer = n; }
		calc def UnsetRead { in a : Real; return : Real = new Point(a).y; }
		calc def UnsetNull { in a : Real; return : Boolean = new Point(a).y == null; }
		calc def UnsetTwo { in a : Real; return : Boolean = new Point(a).y == new Point(a).y; }
		calc def UnsetIdent { in a : Real; return : Boolean = new Point(a).y === new Point(a).y or new Point(a).y !== new Point(a).y == false; }
		calc def UnsetAlias { in a : Real; attribute p : Point = new Point(a); return : Boolean = p.y == p.y and p.y === p.y and not (p.y != p.y); }
		calc def UnsetVsValue { in a : Real; return : Boolean = new Point(a).y != a and not (new Point(a).y == a) and a != new Point(a).y; }
		calc def UnsetAdd { in a : Real; return : Real = new Point(a).y + 1.0; }
		calc def UnsetAddRight { in a : Real; return : Real = a + new Point(a).y; }
		calc def UnsetNeg { in a : Real; return : Real = -new Point(a).y; }
		calc def UnsetLt { in a : Real; return : Boolean = new Point(a).y < 1.0; }
		calc def UnsetMul { in a : Real; return : Real = new Point(a).y * 2.0; }
		calc def UnsetPow { in a : Real; return : Real = new Point(a).y ** 2.0; }
		calc def UnsetSize { in a : Real; return : Integer = size(new Point(a).y); }
		calc def UnsetEmpty { in a : Real; return : Boolean = isEmpty(new Point(a).y) or not notEmpty(new Point(a).y); }
		calc def UnsetCoalesce { in a : Real; return : Real = new Point(a).y ?? 5.0; }
		calc def UnsetLocal { in a : Real; attribute v : Real = new Point(a).y; return : Real = v + 1.0; }
		calc def UnsetLocalEq { in a : Real; attribute v : Real = new Point(a).y; return : Boolean = v == v; }
		calc def UnsetAssigned { in a : Real; attribute v : Real = a; if a > 0.0 { assign v := new Point(a).y; } return : Real = v; }
		calc def UnsetIf { in a : Real; return : Real = if a > 0.0 ? new Point(a).y else a; }
		calc def UnsetIfInt { in a : Real; return : Real = if a > 0.0 ? new Point(a).y else 1; }
		calc def UnsetCond { in a : Real; return : Real = if new Box().b ? 1.0 else 2.0; }
		calc def UnsetAnd { in a : Real; return : Boolean = new Box().b and a > 0.0; }
		calc def UnsetNot { in a : Real; return : Boolean = not new Box().b; }
		calc def UnsetBoolRead { in a : Real; return : Boolean = new Box().b; }
		calc def UnsetNested { in a : Real; return : Real = new Seg(new Point(a), new Point(a, a)).a.y; }
		calc def UnsetRecord { in a : Real; return : Boolean = new Seg(new Point(a, a)).b == null; }
		calc def UnsetInt { in a : Real; return : Integer = new Counted().n; }
		calc def UnsetIntAdd { in a : Real; return : Integer = new Counted().n + 1; }
		calc def UnsetPassed { in a : Real; return : Real = Id(new Point(a).y); }
		calc def UnsetNatural { in a : Real; return : Integer = NatId(new Counted().n); }
		calc def UnsetDefault { in a : Real; return : Real = new Def(a).y + new Def(a).x; }
		// What a record holds outlives the loop passes after it is made.
		attribute def Tagged { attribute name : String; attribute vals : Real[0..*] nonunique; attribute words : String[0..*] nonunique; }
		calc def KeptFeatures { in s : String; in n : Integer; attribute t : String = s; attribute r = new Tagged(s, (1.0, 2.0), (s, s)); for i in 1..n { assign t := t + s; if i == 2 { assign r := new Tagged(t, (r.vals, 3.0), (r.words, t)); } } return : String = r.name + r.words#(size(r.words)) + BaseFunctions::ToString(size(r.vals)) + t; }
		// A String variable that may be unset keeps its bytes past the statement and the loop pass assigning it.
		calc def UnsetThenSet { in s : String; in n : Integer; attribute t = new Label().s; assign t := s + "x"; attribute u : String = s + "yyyy"; for i in 1..n { if i == 2 { assign t := u + s; } assign u := u + "z"; } return : String = t + u; }
		calc def UnsetOrSet { in s : String; in b : Boolean; attribute t = if b ? new Label().s else s + "x"; attribute u : String = s + "yyyy"; return : String = t + u; }
		calc def UnsetString { in a : Real; return : String = new Label().s; }
		calc def UnsetConcat { in a : Real; return : String = new Label().s + "x"; }
		calc def UnsetStep { in a : Real; attribute i : Real = 0.0; attribute v : Real = a; while i < 3.0 { assign v := if i == 1.0 ? new Point(a).y else a; assign i := i + 1.0; } return : Real = v; }
		attribute def Ranged { attribute n : Natural; attribute p : Positive; attribute i : Integer; }
		attribute def PosBox { attribute p : Positive; }
		calc def PosId { in n : Positive; return : Integer = n; }
		calc def UnsetIntToNat { in a : Real; return : Integer = NatId(new Ranged().i); }
		calc def UnsetNatToPos { in a : Real; return : Integer = PosId(new Ranged().n); }
		calc def UnsetPosToNat { in a : Real; return : Integer = NatId(new Ranged().p); }
		calc def UnsetDeclPos { in a : Real; attribute q : Positive = new Ranged().i; return : Integer = q; }
		calc def UnsetAssignPos { in a : Real; attribute q : Positive = 1; assign q := new Ranged().n; return : Integer = q; }
		calc def UnsetFieldPos { in a : Real; return : Integer = new PosBox(new Ranged().n).p; }
		calc def UnsetResultPos { in a : Real; return : Positive = new Ranged().n; }
		calc def UnsetResultNat { in a : Real; return : Natural = new Ranged().p; }
		calc def Steps { in a : Real; attribute s : Scaled = new Scaled(a); attribute total : Real = 0.0; attribute i : Real = 0.0; while i < 50.0 { assign total := total + s.scale(1.0) + new Point(a, total).x; assign i := i + 1.0; } return : Real = total; }
	}

	// Collections: a definition specializing a library Collection holds its `elements` as that
	// kind does. A Set's are a set: each member once, enumerated in one canonical order.
	package Coll {
		private import Collections::*;
		private import SequenceFunctions::*;
		private import ControlFunctions::*;
		enum def Hue { enum red; enum green; enum blue; }
		attribute def IntSet :> Set { :>> elements : Integer[0..*]; }
		attribute def RealSet :> Set { :>> elements : Real[0..*]; }
		attribute def TextSet :> Set { :>> elements : String[0..*]; }
		attribute def FlagSet :> Set { :>> elements : Boolean[0..*]; }
		attribute def HueSet :> Set { :>> elements : Hue[0..*]; }
		attribute def Pair :> Set { :>> elements : Integer[0..2]; }
		attribute def Tagged :> IntSet { attribute tag : Integer; }
		attribute def Unique :> UniqueCollection { :>> elements : Integer[0..*]; }
		attribute def Ordered :> OrderedSet { :>> elements : Integer[0..*]; }
		attribute def IntBag :> Bag { :>> elements : Integer[0..*]; }
		attribute def IntList :> List { :>> elements : Integer[0..*]; }
		attribute def Holder { attribute kept : Integer[0..*] nonunique; }

		calc def Members { in a : Integer; in b : Integer; return : Integer[0..*] = new IntSet(elements = (a, b, 5, a, 1)).elements; }
		calc def Reals { in a : Real; in b : Integer; return : Real[0..*] = new RealSet(elements = (a, b, 2.5, 2, a)).elements; }
		calc def Texts { in a : String; return : String[0..*] = new TextSet(elements = ("b", a, "B", "", a)).elements; }
		calc def Flags { in a : Boolean; return : Boolean[0..*] = new FlagSet(elements = (true, a, true)).elements; }
		calc def Hues { in a : Hue; return : Hue[0..*] = new HueSet(elements = (Hue::red, a, Hue::green, a)).elements; }
		calc def Empty { in a : Integer; attribute s = new IntSet(); return : Boolean = CollectionFunctions::isEmpty(s) and s == new IntSet() and s.elements == null and CollectionFunctions::size(s) == a; }
		calc def Nulls { in a : Integer; return : Boolean[0..*] nonunique = (new IntSet() == new IntSet(elements = null), CollectionFunctions::isEmpty(new IntList(elements = null)), new Holder(kept = null).kept == null, a == size(new IntBag(elements = (null, null)).elements)); }
		calc def Single { in a : Integer; return : Integer = new IntSet(elements = (a, a)).elements + 1; }
		calc def Bounded { in a : Integer; in b : Integer; return : Integer[0..*] = new Pair(elements = (a, b, a)).elements; }
		calc def Equal { in a : Integer; in b : Integer; return : Boolean[0..*] nonunique = (
			new IntSet(elements = (a, b)) == new IntSet(elements = (b, a, a)),
			new IntSet(elements = (a, b)).elements == new IntSet(elements = (b, a)).elements,
			new IntSet(elements = (a, b)).elements == (a, b),
			new IntSet(elements = (a, b)).elements === new IntSet(elements = (b, a)).elements,
			new IntSet(elements = (a, b)) === new IntSet(elements = (a, b)),
			new IntSet(elements = (a, b)) != new IntSet(elements = (a, b, 7)),
			new IntSet(elements = (a, b)) == new Ordered(elements = (b, a)),
			new IntList(elements = (a, b)) == new IntList(elements = (b, a)),
			new RealSet(elements = (a, 2.5)) == new RealSet(elements = (2.5, a + 0.0)));
		}
		calc def Membership { in a : Integer; in b : Integer; attribute s = new IntSet(elements = (a, 5, 1)); return : Boolean[0..*] nonunique = (
			CollectionFunctions::contains(s, b), CollectionFunctions::containsAll(s, (b, 1)), s.elements->includes(b), CollectionFunctions::notEmpty(s));
		}
		calc def Sizes { in a : Integer; attribute s = new IntSet(elements = (a, a, 5, 1)); return : Integer[0..*] nonunique = (CollectionFunctions::size(s), size(s.elements), size(s)); }
		calc def Indexed { in a : Integer; in i : Integer; return : Integer = new IntSet(elements = (a, 9, 5, a, 1)).elements#(i); }
		calc def Operations { in a : Integer; attribute s = new IntSet(elements = (a, a, 5, 1)); return : Integer[0..*] nonunique = (
			s.elements->including(5), s.elements->excluding(5), s.elements->union((9, a)), s.elements->select { in x; x > 1 },
			s.elements->collect { in x; x - x }, s.elements->reduce { in x; in y; x * 10 + y }, (s.elements, s.elements));
		}
		calc def Rebuilt { in a : Integer; attribute s = new IntSet(elements = (a, 5, 1)); return : Integer[0..*] = new IntSet(elements = s.elements->including(0)->including(a)).elements; }
		calc def Iterated { in a : Integer; attribute s = new IntSet(elements = (a, 7, 5, a, 1)); attribute total : Integer = 0; for x in s.elements { assign total := total * 10 + x; } return : Integer = total; }
		calc def LocalKeeps { in a : Integer; attribute s = new IntSet(elements = (a, 5, 1)); attribute xs : Integer[0..*] = s.elements; return : Integer = xs + 1; }
		calc def Listed { in xs : Integer[0..*] nonunique; return : Boolean = xs == (1, 2, 5); }
		calc def ParameterHoldsSequence { in a : Integer; return : Boolean = Listed(new IntSet(elements = (a, 5, 1)).elements); }
		calc def FieldHoldsSequence { in a : Integer; return : Integer = new Holder(kept = new IntSet(elements = (a, 5, 1)).elements).kept + 1; }
		calc def Chosen { in a : Integer; return : Integer = (if a > 0 ? new IntSet(elements = (a, 5)).elements else (3, 1)) + 1; }
		calc def SizeOf { in s : IntSet; return : Integer = CollectionFunctions::size(s); }
		calc def Passed { in a : Integer; return : Integer = SizeOf(new IntSet(elements = (a, a, 2, 1))); }
		calc def Subtyped { in a : Integer; attribute s = new Tagged(elements = (a, 5, a, 1), tag = a); return : Integer[0..*] nonunique = (s.elements, s.tag); }
		calc def Kinds { in a : Integer; in b : Integer; return : Integer[0..*] nonunique = (
			new Ordered(elements = (a, 9, b, 1)).elements, new IntBag(elements = (a, a, b, 1)).elements, new IntList(elements = (a, a, b, 1)).elements);
		}
		calc def UniqueKind { in a : Integer; return : Integer[0..*] = new Unique(elements = (a, 7, 7, 1)).elements; }
		calc def OrderedRepeats { in a : Integer; in b : Integer; return : Integer[0..*] = new Ordered(elements = (a, b, 1)).elements; }
		attribute def Headed :> List { :>> elements : Integer[0..*]; calc head { in k : Integer; return : Integer = elements#(1) + k; } }
		attribute def Wider :> Headed { attribute low : Integer; attribute high : Integer; }
		calc def ApplyTo { in calc f { in v : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }
		calc def InheritedCalc { in a : Integer; attribute b : Headed = new Headed(elements = (5, 6)); attribute w : Wider = new Wider(elements = (7, 8), low = 1, high = 2);
			return : Integer[0..*] nonunique = (b.head(a), w.head(a), ApplyTo(b.head, a), ApplyTo(w.head, a), ApplyTo(if a > 2 ? b.head else w.head, a));
		}
		calc def InheritedCalcSubtypeFirst { in a : Integer; attribute b : Headed = new Headed(elements = (5, 6)); attribute w : Wider = new Wider(elements = (7, 8), low = 1, high = 2);
			return : Integer[0..*] nonunique = (ApplyTo(w.head, a), ApplyTo(b.head, a));
		}
		calc def InheritedCalcSame { in a : Integer; attribute b : Headed = new Headed(elements = (a, 6)); attribute w : Wider = new Wider(elements = (a, 6), low = 1, high = 2);
			return : Boolean[0..*] nonunique = (b.head == w.head, b.head == b.head, w.head === w.head);
		}
		calc def SetIdentity { in a : Integer; attribute s = new IntSet(elements = (3, a, 1)); attribute t = new IntSet(elements = (1, 3, a));
			attribute r = new RealSet(elements = (1.0, 3.0, a)); attribute one = new IntSet(elements = (a, a)); attribute xs : Integer[0..*] = (1, a, 3);
			return : Boolean[0..*] nonunique = (s.elements === t.elements, s.elements === xs, xs === s.elements, s.elements !== xs,
				s.elements === r.elements, one.elements === a, a === one.elements, one.elements === (a, a)->excluding(0), s.elements == xs);
		}
		calc def ListIndexed { in a : Integer; in i : Integer; attribute l : IntList = new IntList(elements = (a, a, 6));
			return : Integer[0..*] nonunique = (l#(i), new Ordered(elements = (9, a))#(i), new Holder2(list = l).list#(i) + 1);
		}
		attribute def Holder2 { attribute list : IntList; }
		calc def ListIndexedEmpty { in i : Integer; attribute l : IntList = new IntList(elements = null); return : Integer = l#(i); }
		calc def BagIndexed { in a : Integer; in i : Integer; attribute g : IntBag = new IntBag(elements = (a, 6)); attribute x = g#(i); return : Integer = x.elements#(2); }
		calc def UninitializedKeeps { in a : Integer; attribute s = new IntSet(elements = (3, a, 1)); attribute held : Integer[0..*]; assign held := s.elements;
			attribute also = s.elements; attribute xs : Integer[0..*] = (1, a, 3);
			return : Boolean[0..*] nonunique = (held === xs, held === also, held == xs);
		}
		calc def UninitializedBranches { in a : Integer; attribute s = new IntSet(elements = (3, 2, 1)); attribute held : Integer[0..*];
			if a > 1 { assign held := s.elements; } else { assign held := (1, 2, 3); }
			attribute xs : Integer[0..*] = (1, 2, 3); return : Boolean = held === xs;
		}
		calc def NullMembers { in a : Integer; attribute s = new IntSet(elements = (null, a, 9)); return : Integer[0..*] nonunique = (s.elements, s.elements->excludingAt(1), new Holder(kept = (a, null)).kept); }
		calc def Looped { in n : Integer; attribute total : Integer = 0; attribute i : Integer = 0; while i < n { assign total := total + CollectionFunctions::size(new IntSet(elements = (i, i % 3, 7, i))); assign i := i + 1; } return : Integer = total; }
	}

	// Quantities: a magnitude in the unit its expression fixes, and vectors and
	// tensors of them, computed and printed as the interpreter does.
	package Qty {
		private import ScalarValues::*;
		private import ISQ::*;
		private import SI::*;
		private import MeasurementReferences::*;
		private import Quantities::*;
		private import TensorCalculations::*;

		attribute <kPa> kilopascal : PressureUnit { :>> unitConversion : ConversionByPrefix { :>> prefix = SIPrefixes::kilo; :>> referenceUnit = Pa; } }
		attribute stressRef : TensorMeasurementReference { :>> dimensions = (2, 2); :>> mRefs = (Pa, Pa, Pa, Pa); }
		attribute boundRef : TensorMeasurementReference { :>> dimensions = (2, 2); :>> mRefs = (Pa, Pa, Pa, Pa); :>> isBound = true; }
		attribute mixedRef : TensorMeasurementReference { :>> dimensions = (2, 2); :>> mRefs = (Pa, kPa, Pa, kPa); }
		attribute vecRef : TensorMeasurementReference { :>> dimensions = (2); :>> mRefs = (Pa, kPa); }
		attribute lineRef : TensorMeasurementReference { :>> dimensions = (3); :>> mRefs = (m, m, m); }
		attribute cubeRef : TensorMeasurementReference { :>> dimensions = (2, 2, 2); :>> mRefs = (m, m, m, m, m, m, m, m); }

		// A quantity is its magnitude in the unit its expression fixes.
		calc def Literal { in x : Integer; return r : LengthValue = x [m]; }
		calc def RealMagnitude { in x : Real; return r = x [km] + 1 [m]; }
		calc def SumConverts { in x : Integer; return r = x [m] + 2 [km]; }
		calc def SumOfReals { in x : Real; return r = x [m] + 1 [km]; }
		calc def Difference { in x : Integer; return r = x [m] - 3 [m]; }
		calc def Negated { in x : Integer; return r = -(x [m]); }
		calc def Scaled { in x : Integer; return r = 3 * (x [m]); }
		calc def ScaledByReal { in x : Real; return r = x [m] * 2.5; }
		calc def Product { in x : Integer; return r = x [m] * 2 [m]; }
		calc def ProductComposes { in x : Integer; return r = x [N] * 2 [m]; }
		calc def Ratio { in x : Real; return r = x [m] / 2 [m]; }
		calc def RatioConverts { in x : Real; return r = x [km] / 2 [m]; }
		calc def Speed { in x : Real; return r : SpeedValue = x [km] / 2 [h]; }
		calc def Squared { in x : Integer; return r = (x [m]) ** 2; }
		calc def Root { in x : Integer; return r = (x [m]) ** 0.5; }
		calc def Kinds { in x : Integer; attribute a : LengthValue = x [km]; attribute b : MassValue = 2 [kg]; return r = a * b; }
		calc def Chosen { in x : Integer; attribute a = if x > 2 ? x [km] else 2 [km]; return r = a; }
		calc def Listed { in x : Integer; attribute a = (x [km], 2 [km]); return r = a; }
		calc def Square { in v : LengthValue; return r = v * v; }
		calc def Passed { in x : Integer; return r = Square(x [km]); }
		calc def SquareToo :> Square;
		calc def PassedDerived { in x : Integer; return r = SquareToo(x [km]); }
		calc def PointValue { in x : Real; return r = x ['°C'] + 1 [K]; }

		// Comparisons read the right operand in the left one's unit.
		calc def Equal { in x : Integer; return r = x [km] == 1000 * x [m]; }
		calc def EqualToReal { in x : Integer; return r = x [km] == 4000.0 [m]; }
		calc def Unequal { in x : Integer; return r = x [mm] != x [km]; }
		calc def Less { in x : Integer; return r = x [km] < 4001 [m]; }
		calc def AtLeast { in x : Integer; return r = x [m] >= 3 [km]; }
		calc def RealAtMost { in x : Real; return r = x [km] <= 4000 [m]; }
		calc def IsNull { in x : Integer; return r = x [m] == 0; }

		// Units that do not agree fail as the interpreter's evaluation does.
		calc def SumOfUnlike { in x : Integer; return r = x [m] + 1 [s]; }
		calc def SumWithNumber { in x : Integer; return r = x [m] + 1; }
		calc def OrderedWithNumber { in x : Integer; return r = x [m] > 3; }

		// A tensor is the row-major magnitudes of its components, each in its own unit.
		calc def Tensor { in x : Integer; return r = TensorCalculations::'['((x, 2.0, 3.0, 4.0), stressRef); }
		calc def TensorOfReals { in x : Real; return r : TensorQuantityValue = TensorCalculations::'['((x, x, x, x, x, x, x, x), cubeRef); }
		calc def TensorMixed { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = s; }
		calc def Vector { in x : Integer; return r = TensorCalculations::'['((x, 2.0), vecRef); }
		calc def VectorUniform { in x : Integer; return r = TensorCalculations::'['((x, 2, 3), lineRef); }
		calc def Component { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = s#(1, 2); }
		calc def CubeComponent { in x : Real; attribute s = TensorCalculations::'['((1, 2, 3, 4, 5, 6, x, 8), cubeRef); return r = s#(2, 2, 1); }
		calc def VectorComponent { in x : Real; attribute s = TensorCalculations::'['((x, 2), vecRef); return r = s#(1) + 1 [kPa]; }
		calc def Magnitudes { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = s.num; }
		calc def Shape { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s.order + s.flattenedSize; }
		calc def Dimensions { in x : Integer; attribute s = TensorCalculations::'['((1, 2, 3, 4, 5, 6, x, 8), cubeRef); return r : Integer[*] nonunique = s.dimensions; }
		calc def Bound { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), boundRef); return r = s.isBound; }
		calc def TensorSum { in x : Real; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = s + TensorCalculations::'['((x, 2, 3, 4), stressRef); }
		calc def TensorDifference { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s - TensorCalculations::'['((1, 1, 1, 1), stressRef); }
		calc def TensorScaled { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = x * s; }
		calc def TensorTimesReal { in x : Real; attribute s : TensorQuantityValue = TensorCalculations::'['((1, 2, 3, 4), stressRef); return r = s * x; }
		calc def TensorTimesQuantity { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), mixedRef); return r = x [m] * s; }
		calc def TensorEqual { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((1000 * x, 2000, 3, 4), stressRef); return r = s == TensorCalculations::'['((1000 * x, 2, 3, 4), mixedRef); }
		calc def TensorUnequal { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s != TensorCalculations::'['((4, 2, 3, 4), stressRef); }
		calc def TensorAgainstVector { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s == TensorCalculations::'['((x, 2), vecRef); }
		calc def VectorSum { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v + v; }
		calc def VectorDifference { in x : Real; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v - TensorCalculations::'['((1, 1), vecRef); }
		calc def VectorNegated { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = -v; }
		calc def VectorScaled { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v * (x [m]); }
		calc def VectorOverQuantity { in x : Real; attribute v = TensorCalculations::'['((x, 2.0), vecRef); return r = v / (2.0 [m]); }
		calc def VectorTimesQuantity { in x : Real; attribute v = TensorCalculations::'['((x, 3.0), vecRef); return r = v * (0.5 [m]); }
		calc def ExactOverQuantity { in x : Real; attribute v = TensorCalculations::'['((x, 0.1), vecRef); return r = v / (2.0 [m]); }
		calc def ExactOverZero { in x : Integer; attribute v = TensorCalculations::'['((0.1, x), vecRef); return r = v#(1) / (x [Pa]); }
		calc def ExactComponent { in x : Integer; attribute v = TensorCalculations::'['((0.1, x), vecRef); return r = v#(1) * 3; }
		calc def IntegerComponent { in x : Integer; attribute v = TensorCalculations::'['((0.1, x), vecRef); return r = v#(2) * 3; }
		calc def SumBeyond { in x : Integer; return r = x [m] + 2 [km]; }
		calc def VectorShape { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r : Integer[*] nonunique = (v.dimensions, v.order, v.flattenedSize); }
		calc def VectorMagnitudes { in x : Integer; attribute v = TensorCalculations::'['((x, 9), vecRef); return r = v.num; }
		calc def IsZero { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 0, 0, x), stressRef); return r = isZeroTensorQuantity(s); }
		calc def IsUnit { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 0, 0, x), stressRef); return r = isUnitTensorQuantity(s); }

		// A shape or an index that does not fit fails as the interpreter's evaluation does.
		calc def TooManyElements { in x : Integer; return r = TensorCalculations::'['((x, 2.0, 3), vecRef); }
		calc def IndexBeyond { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s#(3, 1); }
		calc def ShapesDiffer { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s - TensorCalculations::'['((x, 2), vecRef); }
		calc def VectorsOfUnlikeUnits { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v + TensorCalculations::'['((x, 2, 3), lineRef); }
		calc def VectorIndexes { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v#(1, 1); }
		calc def TensorPlusScalar { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s + 1 [m]; }
	}
}

// Calculations outside the subset, each refused for the reason its name states.
package Refused {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	private import ControlFunctions::*;
	private import Collections::*;
	private import Quantities::*;
	private import MeasurementReferences::*;
	private import SI::*;

	// A collection compiles as a definition that types its `elements`; the library's own, one over
	// records it would enumerate by object number, a Map and an Array are refused, as is a tensor.
	attribute def AnySet :> Set;
	attribute def IntSet :> Set { :>> elements : Integer[0..*]; }
	attribute def PointSet :> Set { :>> elements : Point[0..*]; }
	attribute def PointList :> OrderedSet { :>> elements : Point[0..*]; }
	attribute def IntMap :> Map;
	attribute def Grid :> Array { :>> elements : Integer[0..*]; }
	attribute def Mixed :> Set, Point { :>> elements : Integer[0..*]; }
	calc def SetUntyped { in n : Integer; return : Integer = CollectionFunctions::size(new AnySet()); }
	calc def SetOfRecords { in n : Integer; return : Integer = CollectionFunctions::size(new PointSet()); }
	calc def UniqueRecords { in n : Integer; return : Integer = CollectionFunctions::size(new PointList()); }
	calc def MapKind { in n : Integer; return : Integer = CollectionFunctions::size(new IntMap()); }
	calc def ArrayKind { in n : Integer; return : Integer = CollectionFunctions::size(new Grid()); }
	calc def SetAndRecord { in n : Integer; return : Integer = CollectionFunctions::size(new Mixed()); }
	calc def SetArgument { in s : IntSet; return : Integer = CollectionFunctions::size(s); }
	calc def SetResult { in n : Integer; return : IntSet = new IntSet(elements = (n, n)); }
	calc def CollectionIndex { in n : Integer; return : Integer = CollectionFunctions::'#'(new IntSet(elements = (n, 1)), 1); }
	calc def SetParam { in s : Set; return : Integer = CollectionFunctions::size(s); }
	calc def SetElements { in s : Set; return : Integer[0..*] = s.elements; }
	calc def SetLocal { in n : Integer; attribute s : Set { :>> elements = (n, n); } return : Integer = CollectionFunctions::size(s); }
	attribute pool : Integer[2];
	calc def SubsetLocal { in xs : Integer[0..*]; attribute ys :> pool = xs; return : Integer = size(ys); }

	// Quantities the compiler holds no layout for: one whose unit only an argument
	// could state, an exact Rational magnitude, and what the library leaves open.
	package Qty {
		private import ScalarValues::*;
		private import ISQ::*;
		private import SI::*;
		private import MeasurementReferences::*;
		private import Quantities::*;
		private import TensorCalculations::*;
		attribute stressRef : TensorMeasurementReference { :>> dimensions = (2, 2); :>> mRefs = (Pa, Pa, Pa, Pa); }
		attribute vecRef : TensorMeasurementReference { :>> dimensions = (2); :>> mRefs = (Pa, Pa); }
		calc def QuantityParam { in v : LengthValue; return r = v * v; }
		calc def ExactQuotient { in x : Integer; return r = x [km] / 2 [h]; }
		calc def ExactSum { in x : Integer; return r = x [km] + 500 [m]; }
		calc def ExactHeld { in x : Integer; attribute q = 0.1 [m]; return r = q * x; }
		calc def ExactRatio { in x : Integer; return r = x [m] / 3 [m]; }
		calc def QuantityPower { in x : Integer; return r = (2 [m]) ** x; }
		calc def QuantityOrder { in x : Integer; return r = x [m] < x; }
		calc def QuantityList { in x : Integer; attribute q : LengthValue[*] = (x [m], 2 [m]); return r = q; }
		calc def TensorProduct { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s * s; }
		calc def TensorQuotient { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s / 2; }
		calc def TensorNegated { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = -s; }
		calc def TensorIndex { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = s#(x, 1); }
		calc def TensorComputedBound { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = (s + s).isBound; }
		calc def TensorElements { in xs : Real[4]; return r = TensorCalculations::'['(xs, stressRef); }
		calc def TensorParam { in t : TensorQuantityValue; return : Real = t.num#(1, 1); }
		calc def TensorSequence { in x : Integer; attribute s : TensorQuantityValue = TensorCalculations::'['((x, 2, 3, 4), stressRef); return r = SequenceFunctions::size((s, s)); }
		calc def TensorExactNumbers { in x : Integer; attribute v = TensorCalculations::'['((0.1, x), vecRef); return r = v.num#(1) * 3; }
		calc def VectorInner { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v * v; }
		calc def VectorOverNumber { in x : Integer; attribute v = TensorCalculations::'['((x, 2), vecRef); return r = v / x; }
	}

	// A metaobject reflects a model element, which a native program has no representation of.
	attribute reflected : Integer = 1;
	calc def MetaCast { in x : Integer; return : Integer = SequenceFunctions::size(reflected meta KerML::Feature) + x; }

	attribute def Point { attribute x : Real; attribute y : Real; }
	enum def Color { red; green; }
	calc def Extent { return : Natural = size(all Color); }
	calc def RecordParam { in p : Point; return : Real = p.x + p.y; }
	// Compiled code holds Rationals as binary64, so exact Rationals it cannot round once are refused.
	calc def RationalParam { in x : Rational; return : Real = x; }
	calc def ExactProduct { in a : Integer; return : Real = a * 0.1; }
	calc def ExactPower { in a : Integer; return : Real = (a * 0.5) ** 2; }
	calc def ExactCompare { in a : Integer; return : Boolean = a / 3 < 0.1; }
	calc def NegativePowerExact { in a : Integer; return : Real = a ** -1 * 3; }
	calc def BeyondCompare { in x : Real; return : Boolean = x < 1e400; }
	calc def SelectNonBoolean { in x : Integer[0..*]; return : Integer[0..*] = x->select {in v; v}; }
	calc def CollectNull { in x : Integer[0..*]; return : Integer[0..*] = x->collect {in v; null}; }

	// Function values: a program takes no function on its command line, and a
	// function value is compiled only where it is applied or passed on.
	calc def Sq { in v : Real; return : Real = v * v; }
	calc def Sq2 { in x : Real; return : Real = x * x; }
	calc def Add2 { in x : Real; in y : Real; return : Real = x + y; }
	calc def CalcParam { in calc f { in v : Real; return : Real; } in a : Real; return : Real = f(a); }
	calc def Identity { in calc f { in v : Real; return : Real; } return r = f; }
	calc def Same { in calc f { in v : Real; return : Real; } in calc g { in v : Real; return : Real; } return : Boolean = f == g; }
	calc def FunctionAsValue { in a : Real; return : Real = Compiled::Fn::Apply(Sq, Sq); }
	calc def ValueAsFunction { in a : Real; return : Real = Compiled::Fn::Apply(a, a); }
	calc def IncR { in n : Integer; return : Integer = n + 1; }
	calc sqR : Sq;
	calc incR : IncR;
	calc def MixedArity { in a : Real; attribute g = if a > 0.0 ? sqR else incR; return r = Compiled::Fn::Apply(g, a); }
	calc def WrongArity { in a : Real; return : Real = Compiled::Fn::Apply(Add2, a); }
	calc def WrongName { in a : Real; return : Real = Compiled::Fn::ByName(Sq2, a); }
	// A parameter typed by a calc refuses a function value of a calc that does not specialize it.
	calc def UnrelatedTyped { in a : Real; return : Real = Compiled::Fn::ApplyTyped(Sq2, a); }
	calc def LibraryTyped { in a : Real; return : Real = Compiled::Fn::ApplyTypedOnly(RealFunctions::sqrt, a); }
	calc def ApplySub { in calc f : Compiled::Fn::SubSq; in a : Real; return : Real = f(a); }
	calc def GeneralForSub { in a : Real; return : Real = ApplySub(Compiled::Fn::Sq, a); }
	calc def ForwardedTyped { in calc g { in v : Real; return : Real; } in a : Real; return : Real = Compiled::Fn::ApplyTypedOnly(g, a); }
	calc def ForwardedUnrelated { in a : Real; return : Real = ForwardedTyped(Sq2, a); }
	// A null domain over a kind-preserving library function is Real, its widest kind.
	calc def IntegerNullRange { in n : Integer; return : Integer[0..*] = SampledFunctions::Range(SampledFunctions::Sample(NumericalFunctions::abs, null)); }
	calc def BodyClosure { in k : Real; in a : Real; calc scale { in v : Real; return : Real = v * k; } return : Real = Compiled::Fn::Apply(scale, a); }
	part def Scaler { attribute k : Real; calc scale { in v : Real; return : Real = v * k; } }
	part twice : Scaler { attribute :>> k = 2.0; }
	calc def OuterClosure { in a : Real; return : Real = Compiled::Fn::Apply(BodyClosure::scale, a); }
	calc def ObjectClosure { in a : Real; return : Real = Compiled::Fn::Apply(twice.scale, a); }
	calc def ObjectCalc { in a : Real; return : Real = Compiled::Fn::Apply(Scaler::scale, a); }
	calc def QualifiedReceiver { in calc f { in v : Real; return : Real; } in a : Real; return : Real = a->QualifiedReceiver::f(); }
	calc def ReceiverQualified { in a : Real; return : Real = QualifiedReceiver(Sq, a); }
	calc def ForeignQualified { in a : Real; return : Real = Compiled::Fn::ApplyQual::f(a); }
	calc def SampleArity { in xs : Real[0..*]; return : Real[0..*] = SampledFunctions::Range(SampledFunctions::Sample(Add2, xs)); }
	calc def SampledValue { in xs : Real[0..*]; attribute s : SampledFunctions::SampledFunction = SampledFunctions::Sample(Sq, xs); return : Integer = CollectionFunctions::size(s); }
	calc def SampledEscapes { in xs : Real[0..*]; return : SampledFunctions::SampledFunction = SampledFunctions::Sample(Sq, xs); }
	calc def UnevaluatedFunction { in xs : Integer[0..*]; return : Integer[0..*] = SampledFunctions::Range(SampledFunctions::Sample(ControlFunctions::collect, xs)); }

	calc def Defaulted {
		in n : Integer = 3;
		return : Integer = n;
	}

	calc def OutOnly {
		in n : Integer;
		out r : Integer = n;
	}

	calc def RealToNatural {
		in a : Real;
		return : Integer = NaturalFunctions::max(a, 1);
	}

	// Members of its own would redefine what it inherits; that is not compiled.
	calc def Refined :> Compiled::Fib {
		in n : Integer;
	}

	// The interpreter judges the Real parameter's value when it is written to the
	// Integer attribute; the compiler would have to pick a representation, so it declines.
	calc def Narrowed {
		in r : Real;
		attribute x : Integer = r;
		return : Integer = x;
	}

	calc def DynamicIntPow {
		in a : Integer;
		in b : Integer;
		return : Integer = a ** b;
	}
}
