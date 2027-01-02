// A calc read as a function holds the body's bound features as they stood when it was read, though
// their source changes before the call, and reads them past a parameter named as that source.
package test {
	private import ScalarValues::*;

	calc def Apply { in calc f { in x : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }

	action capturing {
		out attribute captured : Integer := 0;
		out attribute shadowed : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute held := 0;
		calc both { in x : Integer; return : Integer = x + v * 10 + n; }
		calc past { in n : Integer; return : Integer = n + v * 10; }

		first start;
		then assign n := 3;
		then assign held := both;
		then assign n := 4;
		then assign captured := Apply(held, 0);
		then assign shadowed := Apply(past, 1);
		then done;
	}
}
