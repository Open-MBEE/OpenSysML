// A bound feature read inside a predicate derives from its own source, not from a parameter of the
// predicate that shares the source's name. One the predicate itself declares does read the parameter.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action deriving {
		out attribute exists : Integer;
		out attribute forAll : Integer;
		out attribute select : Integer;
		out attribute selectOne : Integer;
		out attribute reject : Integer;
		out attribute collect : Integer;
		out attribute reduceFirst : Integer;
		out attribute reduceSecond : Integer;
		out attribute minimize : Integer;
		out attribute maximize : Integer;
		out attribute nested : Integer;
		out attribute throughBodyName : Integer;
		out attribute while : Integer;
		out attribute whileCondition : Integer;
		out attribute for : Integer;
		out attribute chainOfSource : Integer;
		out attribute chainOfFeature : Integer;
		out attribute noLoop : Integer;
		out attribute selectNotation : Integer;
		out attribute collectNotation : Integer;
		out attribute declaredInPredicate : Integer;

		first start;
		then action runExists : Exists;
		then assign exists := runExists.k;
		then action runForAll : ForAll;
		then assign forAll := runForAll.k;
		then action runSelect : Select;
		then assign select := runSelect.k;
		then action runSelectOne : SelectOne;
		then assign selectOne := runSelectOne.k;
		then action runReject : Reject;
		then assign reject := runReject.k;
		then action runCollect : Collect;
		then assign collect := runCollect.k;
		then action runReduceFirst : ReduceFirst;
		then assign reduceFirst := runReduceFirst.k;
		then action runReduceSecond : ReduceSecond;
		then assign reduceSecond := runReduceSecond.k;
		then action runMinimize : Minimize;
		then assign minimize := runMinimize.k;
		then action runMaximize : Maximize;
		then assign maximize := runMaximize.k;
		then action runNested : Nested;
		then assign nested := runNested.k;
		then action runThroughBodyName : ThroughBodyName;
		then assign throughBodyName := runThroughBodyName.k;
		then action runWhile : While;
		then assign while := runWhile.k;
		then action runWhileCondition : WhileCondition;
		then assign whileCondition := runWhileCondition.k;
		then action runFor : For;
		then assign for := runFor.k;
		then action runChainOfSource : ChainOfSource;
		then assign chainOfSource := runChainOfSource.k;
		then action runChainOfFeature : ChainOfFeature;
		then assign chainOfFeature := runChainOfFeature.k;
		then action runNoLoop : NoLoop;
		then assign noLoop := runNoLoop.k;
		then action runSelectNotation : SelectNotation;
		then assign selectNotation := runSelectNotation.k;
		then action runCollectNotation : CollectNotation;
		then assign collectNotation := runCollectNotation.k;
		then action runDeclaredInPredicate : DeclaredInPredicate;
		then assign declaredInPredicate := runDeclaredInPredicate.k;
		then done;
	}

	action def Exists {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then if (1..5)->exists { in n; n == 1 and v >= 3 } { assign k := k * 10 + n; }
		} until n >= 5;
	}

	action def ForAll {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then if (1..5)->forAll { in n; v >= 3 } { assign k := k * 10 + n; }
		} until n >= 5;
	}

	action def Select {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + size((1..5)->select { in n; n <= v });
		} until n >= 4;
	}

	action def SelectOne {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + size((1..5)->selectOne { in n; n == 1 and v >= 2 });
		} until n >= 4;
	}

	action def Reject {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + size((1..5)->reject { in n; n <= v });
		} until n >= 4;
	}

	action def Collect {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + ((1..2)->collect { in n; v })#(1);
		} until n >= 4;
	}

	action def ReduceFirst {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 100 + ((1..2)->reduce { in n; in y; v * 10 + y });
		} until n >= 3;
	}

	action def ReduceSecond {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 100 + ((1..2)->reduce { in y; in n; v * 10 + y });
		} until n >= 3;
	}

	action def Minimize {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 100 + ((1..3)->minimize { in n; n * 10 + v });
		} until n >= 3;
	}

	action def Maximize {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 100 + ((1..3)->maximize { in n; n * 10 + v });
		} until n >= 3;
	}

	action def Nested {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then if (1..2)->exists { in x; (1..5)->exists { in n; n == 1 and v >= 3 } } { assign k := k * 10 + n; }
		} until n >= 5;
	}

	action def ThroughBodyName {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + size((1..5)->select { in n; n <= body.v });
		} until n >= 4;
	}

	action def While {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		while n < 5 action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then if (1..5)->exists { in n; n == 1 and v >= 3 } { assign k := k * 10 + n; }
		}
	}

	action def WhileCondition {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		attribute v : Integer = n;
		while (1..5)->forAll { in n; v < 3 } {
			assign n := n + 1;
			then assign k := n;
		}
	}

	action def For {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		for i in 1..3 {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + size((1..5)->select { in n; n <= v });
		}
	}

	action def ChainOfSource {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			attribute u : Integer = v + 1;
			assign n := n + 1;
			then assign k := k * 10 + size((1..9)->select { in n; n <= u });
		} until n >= 3;
	}

	action def ChainOfFeature {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			attribute u : Integer = v + 1;
			assign n := n + 1;
			then assign k := k * 10 + size((1..9)->select { in v; v <= u });
		} until n >= 3;
	}

	action def NoLoop {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		attribute v : Integer = n;
		first start;
		then assign n := 3;
		then assign k := size((1..5)->select { in n; n <= v });
	}

	action def SelectNotation {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		attribute v : Integer = n;
		first start;
		then assign n := 3;
		then assign k := size((1..5).?{ in n; n <= v });
	}

	action def CollectNotation {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		attribute v : Integer = n;
		first start;
		then assign n := 3;
		then assign k := ((1..5).{ in n; v })#(1);
	}

	action def DeclaredInPredicate {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		attribute v : Integer = n;
		first start;
		then assign n := 3;
		then assign k := size((1..5)->select { in n; attribute v : Integer = n; v <= 4 });
	}
}
