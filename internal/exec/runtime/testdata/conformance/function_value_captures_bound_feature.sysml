// A calc read as a function, and a predicate kept in a feature, read the body's bound features as
// they stood when each was read, though their source changes before the call, and evaluate no other.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	part def Part { attribute m : Integer; }
	calc def Apply { in calc f { in x : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }

	action capturing {
		out attribute captured : Integer := 0;
		out attribute selected : Integer := 0;
		out attribute partsBefore : Integer := 0;
		out attribute partsAfter : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute unread : Integer = (new Part(n)).m;
		attribute held := 0;
		attribute upTo := 0;
		calc both { in x : Integer; return : Integer = x + v * 10 + n; }

		first start;
		then assign partsBefore := size(all Part);
		then assign n := 3;
		then assign upTo := { in x : Integer; x <= v };
		then assign held := both;
		then assign n := 4;
		then assign captured := Apply(held, 0);
		then assign selected := size((1..5)->select(upTo));
		then assign partsAfter := size(all Part);
		then done;
	}
}
