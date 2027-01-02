// A predicate kept in a feature or passed to a calc reads what the body held where it was written,
// though the source of a bound feature changes before it is applied or its parameter shares the name.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	private import Base::*;

	calc def Count { in p; return : Integer = size((1..9)->select p); }

	action stored {
		out attribute kept : Integer := 0;
		out attribute keptByName : Integer := 0;
		out attribute chained : Integer := 0;
		out attribute passed : Integer := 0;
		out attribute looped : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute w : Integer = v;
		attribute one : Anything[0..*] := null;
		attribute two : Anything[0..*] := null;
		attribute three : Anything[0..*] := null;

		first start;
		then assign n := 3;
		then assign one := { in x : Integer; x <= v };
		then assign two := { in n : Integer; n <= v };
		then assign three := { in v : Integer; v <= w };
		then assign passed := Count({ in n : Integer; n <= v });
		then assign n := 4;
		then assign kept := size((1..9)->select one);
		then assign keptByName := size((1..9)->select two);
		then assign chained := size((1..9)->select three);
		then assign n := 0;
		then loop action body {
			attribute u : Integer = n;
			first start;
			then assign n := n + 1;
			then if n == 3 { assign one := { in n : Integer; n <= u }; }
		} until n >= 5;
		then assign looped := size((1..9)->select one);
	}
}
