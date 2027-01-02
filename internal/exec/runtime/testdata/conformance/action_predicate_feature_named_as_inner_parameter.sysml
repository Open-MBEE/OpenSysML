// A feature declared in a predicate takes its source from that predicate's parameter, wherever
// inside it a predicate with a parameter of the same name reads the feature.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	private import NumericalFunctions::*;

	action nesting {
		out attribute matched : Integer := 0;
		out attribute deeper : Integer := 0;
		out attribute chained : Integer := 0;
		out attribute between : Integer := 0;
		out attribute outer : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;

		first start;
		then assign n := 3;
		then assign matched := size((1..3)->select { in n; attribute d : Integer = n * 2; (1..5)->exists { in n; n == d } });
		then assign deeper := size((1..3)->select { in n; attribute d : Integer = n * 2;
			(1..5)->exists { in n; (1..2)->exists { in n; n * 2 == d } } });
		then assign chained := ((1..3)->collect { in n; attribute d : Integer = n * 2; attribute e : Integer = d + n;
			(1..2)->collect { in n; e * 10 + d }->sum() })->sum();
		then assign between := ((1..2)->collect { in n; attribute d : Integer = n * 2;
			(7..8)->collect { in n; attribute e : Integer = d * 10 + n; (5..5)->collect { in n; e * 10 + n }->sum() }->sum() })->sum();
		then assign outer := ((1..2)->collect { in n; attribute d : Integer = v * 10 + n; (8..8)->collect { in n; d }->sum() })->sum();
	}
}
