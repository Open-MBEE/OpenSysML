// A loop's `until` reads its body's bound feature inside each collection function at the value its
// source has now, as a plain `until body.v >= 3` does.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action deriving {
		out attribute exists : Integer;
		out attribute existsOfSourceName : Integer;
		out attribute existsOfFeatureName : Integer;
		out attribute nested : Integer;
		out attribute forAll : Integer;
		out attribute select : Integer;
		out attribute selectOne : Integer;
		out attribute reject : Integer;
		out attribute collect : Integer;
		out attribute reduce : Integer;
		out attribute minimize : Integer;
		out attribute maximize : Integer;
		out attribute sourceInTheBody : Integer;

		first start;
		then action runExists : Exists;
		then assign exists := runExists.n;
		then action runExistsOfSourceName : ExistsOfSourceName;
		then assign existsOfSourceName := runExistsOfSourceName.n;
		then action runExistsOfFeatureName : ExistsOfFeatureName;
		then assign existsOfFeatureName := runExistsOfFeatureName.n;
		then action runNested : Nested;
		then assign nested := runNested.n;
		then action runForAll : ForAll;
		then assign forAll := runForAll.n;
		then action runSelect : Select;
		then assign select := runSelect.n;
		then action runSelectOne : SelectOne;
		then assign selectOne := runSelectOne.n;
		then action runReject : Reject;
		then assign reject := runReject.n;
		then action runCollect : Collect;
		then assign collect := runCollect.n;
		then action runReduce : Reduce;
		then assign reduce := runReduce.n;
		then action runMinimize : Minimize;
		then assign minimize := runMinimize.n;
		then action runMaximize : Maximize;
		then assign maximize := runMaximize.n;
		then action runSourceInTheBody : SourceInTheBody;
		then assign sourceInTheBody := runSourceInTheBody.n;
		then done;
	}

	action def Exists {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..5)->exists { in x; x == body.v and x >= 3 } or n >= 9;
	}

	action def ExistsOfSourceName {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..5)->exists { in n; n == 1 and body.v >= 3 } or n >= 9;
	}

	action def ExistsOfFeatureName {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..5)->exists { in v; v == body.v and v >= 3 } or n >= 9;
	}

	action def Nested {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..2)->exists { in x; (1..5)->exists { in y; y == body.v and y >= 3 } } or n >= 9;
	}

	action def ForAll {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..2)->forAll { in x; body.v >= 3 } or n >= 9;
	}

	action def Select {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until size((1..5)->select { in x; x == body.v and x >= 3 }) > 0 or n >= 9;
	}

	action def SelectOne {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until notEmpty((1..5)->selectOne { in x; x == body.v and x >= 3 }) or n >= 9;
	}

	action def Reject {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until size((1..5)->reject { in x; x > body.v }) >= 3 or n >= 9;
	}

	action def Collect {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until ((1..2)->collect { in x; x + body.v })#(1) >= 4 or n >= 9;
	}

	action def Reduce {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until ((1..2)->reduce { in x; in y; x + y + body.v }) >= 6 or n >= 9;
	}

	action def Minimize {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until ((1..3)->minimize { in x; x + body.v }) >= 4 or n >= 9;
	}

	action def Maximize {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until ((1..3)->maximize { in x; x + body.v }) >= 6 or n >= 9;
	}

	action def SourceInTheBody {
		attribute n : Integer := 0;
		loop action body {
			attribute w : Integer := 0;
			attribute v : Integer = w;
			assign n := n + 1;
			then assign w := n;
		} until (1..5)->exists { in x; x == body.v and x >= 3 } or n >= 9;
	}
}
