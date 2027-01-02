package test {
	private import ScalarValues::*;

	// A bound feature follows a write to a feature the calculation it invokes reads
	// from around it, while what the calculation declares and writes stays its own.
	action act {
		attribute n : Integer := 0;
		calc plus { in x : Integer; return : Integer = x + n; }
		calc next { return : Integer = n + 1; }
		calc boundLocal { attribute t : Integer = n + 1; return : Integer = t * 2; }
		calc writtenLocal {
			attribute t : Integer := 0;
			assign t := t + n;
			assign t := t + 1;
			return : Integer = t;
		}
		calc looped {
			attribute t : Integer := 0;
			for i in (1..3) { assign t := t + n; }
			return : Integer = t;
		}
		calc branched {
			attribute t : Integer := 0;
			if n > 1 { assign t := n; } else { assign t := 100; }
			return : Integer = t;
		}
		calc outer { in x : Integer; return : Integer = next() + x; }
		attribute argument : Integer = plus(1);
		attribute noArgument : Integer = next();
		attribute viaBoundLocal : Integer = boundLocal();
		attribute viaWrittenLocal : Integer = writtenLocal();
		attribute viaLoop : Integer = looped();
		attribute viaBranch : Integer = branched();
		attribute viaNested : Integer = outer(10);
		attribute chained : Integer = noArgument * 10;
		out attribute before : Integer := 0;
		out attribute after : Integer := 0;

		first start;
		then assign before := argument + noArgument + viaBoundLocal + viaWrittenLocal
			+ viaLoop + viaBranch + viaNested + chained;
		then assign n := 3;
		then assign after := argument * 1000000 + noArgument * 100000 + viaBoundLocal * 10000
			+ viaWrittenLocal * 1000 + viaLoop * 100 + viaBranch * 10 + chained + viaNested;
	}
}
