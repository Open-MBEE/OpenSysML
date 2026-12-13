// An input a calc declares without a name past the inputs it inherits redefines none of
// them: it is a further parameter at its position, which an invocation binds by position.
package test {
	private import ScalarValues::*;

	calc def L { in x : Integer default = 1; return result : Integer = x; }
	calc def M :> L { in : Integer default = 5; in : Integer default = 7; }
	calc def J :> L { in : Integer; in : Integer; }
	calc def Base { in x : Integer default = 1; }
	calc def Named :> Base { in : Integer; in : Integer; in y : Integer default = 4; return result : Integer = x * 10 + y; }
	calc def More :> M { in : Integer; in : Integer default = 9; in : Integer; }
	// Its default reading `this` makes the performance, which holds no feature for an unnamed input.
	calc def Held { in : Integer default = 2; in s = this; in : Integer default = 2; in z : Integer default = 6; return result : Integer = z; }
	calc def Own { in : Integer; in z : Integer; return result : Integer = z; }

	part def Direct {
		attribute neither : Integer = M();
		attribute one : Integer = M(2);
		attribute both : Integer = M(2, 3);
		attribute required : Integer = J(2, 3);
		attribute later : Integer = Named(2, 3);
		attribute laterAll : Integer = Named(2, 3, 6);
		attribute more : Integer = More();
		attribute moreAll : Integer = More(2, 3, 4);
		attribute own : Integer = Own(8, 9);
		attribute held : Integer = Held(8);
		calc h : Held { in : Integer = 3; in :>> z = 4; }
		attribute hr : Integer = h.result;
		calc d : L { in : Integer = 6; in : Integer = 8; }
		attribute dr : Integer = d.result;
	}
	part direct : Direct;
}
