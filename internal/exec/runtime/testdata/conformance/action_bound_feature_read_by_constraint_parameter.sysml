// A constraint invoked as a predicate reads a bound feature of the action declaring it from that
// feature's own source, changed since it was stated, where the constraint's parameter, a default
// of one, a requirement's subject or an enclosing calc's parameter has the source's name.
package test {
	private import ScalarValues::*;

	action deriving {
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute u : Integer = v + 1;
		out attribute positional : Integer := 0;
		out attribute renamed : Integer := 0;
		out attribute named : Integer := 0;
		out attribute twice : Integer := 0;
		out attribute falsePass : Integer := 0;
		out attribute chained : Integer := 0;
		out attribute ownParameter : Integer := 0;
		out attribute ownFeature : Integer := 0;
		out attribute defaulted : Integer := 0;
		out attribute defaultBound : Integer := 0;
		out attribute subject : Integer := 0;
		out attribute withinCalc : Integer := 0;

		constraint Holds { in n : Integer; v == 3 }
		constraint HoldsRenamed { in m : Integer; v == 3 }
		constraint Passes { in n : Integer; v == 1 }
		constraint Chained { in n : Integer; u == 4 }
		constraint Both { in n : Integer; n == 1 and v == 3 }
		constraint Own { in n : Integer; attribute v : Integer = n; v == 1 }
		constraint Defaulted { in n : Integer; in w : Integer default v; w == 3 }
		constraint DefaultBound { in n : Integer; in w : Integer = v; w == 3 }
		requirement Required { subject n : Integer; require constraint { v == 3 } }
		calc within { in n : Integer; constraint Inner { in n : Integer; v == 3 } return : Integer = if Inner(1) ? 1 else 2; }

		first start;
		then assign n := 3;
		then assign positional := if Holds(1) ? 1 else 2;
		then assign renamed := if HoldsRenamed(1) ? 1 else 2;
		then assign named := if Holds(n = 1) ? 1 else 2;
		then assign twice := if Holds(1) and Holds(2) ? 1 else 2;
		then assign falsePass := if Passes(1) ? 1 else 2;
		then assign chained := if Chained(1) ? 1 else 2;
		then assign ownParameter := if Both(1) ? 1 else 2;
		then assign ownFeature := if Own(1) ? 1 else 2;
		then assign defaulted := if Defaulted(1) ? 1 else 2;
		then assign defaultBound := if DefaultBound(1) ? 1 else 2;
		then assign subject := if Required(1) ? 1 else 2;
		then assign withinCalc := within(9);
	}
}
