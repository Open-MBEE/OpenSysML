// A body ordering its statements with `then` declares its attributes once per execution, before
// its steps: a calculation reads what an action stating the same body does, never an outer `v`.
package test {
	private import ScalarValues::*;

	action def Use {
		out attribute loopCalc : Integer := 0;
		out attribute loopAction : Integer := 0;
		out attribute whileCalc : Integer := 0;
		out attribute whileAction : Integer := 0;
		out attribute untilCalc : Integer := 0;
		out attribute untilAction : Integer := 0;
		out attribute forCalc : Integer := 0;
		out attribute forAction : Integer := 0;
		out attribute thenCalc : Integer := 0;
		out attribute thenAction : Integer := 0;
		out attribute elseCalc : Integer := 0;
		out attribute elseAction : Integer := 0;
		out attribute derivedCalc : Integer := 0;
		out attribute derivedAction : Integer := 0;
		out attribute nestedCalc : Integer := 0;
		out attribute assignedCalc : Integer := 0;
		first start;
		then action runLoop : LoopAction;
		then assign loopAction := runLoop.k;
		then assign loopCalc := LoopCalc();
		then action runWhile : WhileAction;
		then assign whileAction := runWhile.k;
		then assign whileCalc := WhileCalc();
		then action runUntil : UntilAction;
		then assign untilAction := runUntil.k;
		then assign untilCalc := UntilCalc();
		then action runFor : ForAction;
		then assign forAction := runFor.k;
		then assign forCalc := ForCalc();
		then action runThen : ThenAction;
		then assign thenAction := runThen.k;
		then assign thenCalc := ThenCalc();
		then action runElse : ElseAction;
		then assign elseAction := runElse.k;
		then assign elseCalc := ElseCalc();
		then action runDerived : DerivedAction;
		then assign derivedAction := runDerived.k;
		then assign derivedCalc := DerivedCalc();
		then assign nestedCalc := NestedCalc();
		then assign assignedCalc := AssignedCalc();
	}

	calc def LoopCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		} until n >= 3;
		return : Integer = k;
	}
	action def LoopAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		loop action body {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		} until n >= 3;
	}

	calc def WhileCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		while n < 3 {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k;
	}
	action def WhileAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		while n < 3 {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
	}

	calc def UntilCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		loop {
			attribute v : Integer default n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		} until n >= 3;
		return : Integer = k;
	}
	action def UntilAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		loop {
			attribute v : Integer default n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		} until n >= 3;
	}

	calc def ForCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		for i in (1, 2, 3) {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k;
	}
	action def ForAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		for i in (1, 2, 3) {
			attribute v : Integer := n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
	}

	calc def ThenCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		if n < 3 {
			attribute v : Integer := n + 4;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k;
	}
	action def ThenAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		if n < 3 {
			attribute v : Integer := n + 4;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
	}

	calc def ElseCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		if n > 3 { assign k := 9; } else {
			attribute v : Integer := n + 4;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k;
	}
	action def ElseAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		if n > 3 { assign k := 9; } else {
			attribute v : Integer := n + 4;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
	}

	calc def DerivedCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		while n < 3 {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k;
	}
	action def DerivedAction {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		out attribute k : Integer := 0;
		while n < 3 {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign k := k * 10 + v;
		}
	}

	calc def NestedCalc {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		while n < 3 {
			attribute w : Integer := v * 2;
			attribute v : Integer := n;
			assign n := n + 1;
			then if true {
				attribute u : Integer := w;
				assign w := 9;
				then assign k := k * 10 + u;
			}
			then assign k := k + w;
		}
		return : Integer = k;
	}
	calc def AssignedCalc {
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		while n < 3 {
			attribute v : Integer;
			assign v := n;
			then assign n := n + 1;
			then assign k := k * 10 + v;
		}
		return : Integer = k * 100 + v;
	}
}
