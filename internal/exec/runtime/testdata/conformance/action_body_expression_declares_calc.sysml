// A calc or constraint declared inside a body expression reads that expression's parameter and
// the members it declares, whose values read the expression's own parameter where the calc's
// parameter has the same name, and not a same-named feature of the action around it.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action applying {
		attribute n : Integer = 7;
		out attribute parameter : Integer := 0;
		out attribute member : Integer := 0;
		out attribute sameName : Integer := 0;
		out attribute nested : Integer := 0;
		out attribute withinExists : Integer := 0;
		out attribute constraintParameter : Integer := 0;
		out attribute constraintSameName : Integer := 0;
		out attribute declaredOutside : Integer := 0;

		calc outside { in m : Integer; return : Integer = n * 10 + m; }

		first start;
		then assign parameter := (2..2)->collect { in n; calc g { in m : Integer; return : Integer = n * 10 + m; } g(5) };
		then assign member := (2..2)->collect { in n; attribute d : Integer = n * 2; calc g { in m : Integer; return : Integer = d * 10 + m; } g(5) };
		then assign sameName := (2..2)->collect { in n; attribute d : Integer = n * 2; calc g { in n : Integer; return : Integer = d * 10 + n; } g(5) };
		then assign nested := (2..2)->collect { in n; (3..3)->collect { in p; attribute d : Integer = n * p; calc g { in n : Integer; in p : Integer; return : Integer = d * 100 + n * 10 + p; } g(5, 4) } };
		then assign withinExists := if (2..2)->exists { in n; attribute d : Integer = n * 2; calc g { in n : Integer; return : Integer = d * 10 + n; } g(5) == 45 } ? 1 else 2;
		then assign constraintParameter := if (2..2)->exists { in n; constraint c { in m : Integer; n * 10 + m == 25 } c(5) } ? 1 else 2;
		then assign constraintSameName := if (2..2)->exists { in n; attribute d : Integer = n * 2; constraint c { in n : Integer; d * 10 + n == 45 } c(5) } ? 1 else 2;
		then assign declaredOutside := (2..2)->collect { in n; outside(n) };
	}
}
