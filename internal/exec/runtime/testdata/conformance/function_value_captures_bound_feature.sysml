// A calc read as a function takes the body's bound features as they stood when it was read, though
// their source changes before the call, and reading it evaluates no feature the calc does not name.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	part def Part { attribute m : Integer; }
	part def Pair { attribute m : Integer; part inner : Part; }
	calc def Apply { in calc f { in x : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }
	calc def Build { in count : Integer; return : Integer = size((1..count)->collect { in i : Integer; new Part(i) }); }

	action capturing {
		out attribute captured : Integer := 0;
		out attribute again : Integer := 0;
		out attribute named : Integer := 0;
		out attribute before : Integer := 0;
		out attribute parts : Integer := 0;
		out attribute pairs : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute unread : Integer = (new Part(n)).m;
		attribute unreadPair : Integer = (new Pair(n)).m;
		attribute unreadBuild : Integer = Build(n);
		attribute held := 0;
		attribute later := 0;
		calc both { in x : Integer; return : Integer = x + v * 10 + n; }
		calc byName { in n : Integer; return : Integer = v * 10 + n; }

		first start;
		then assign before := size(all Part);
		then assign n := 3;
		then assign held := both;
		then assign n := 4;
		then assign later := both;
		then assign named := Apply(byName, 1);
		then assign n := 5;
		then assign captured := Apply(held, 0);
		then assign again := Apply(later, 0);
		then assign parts := size(all Part);
		then assign pairs := size(all Pair);
		then done;
	}
}
