// An input a specializing calc declares without a name redefines the inherited input at
// its position, so the value or default it states replaces the inherited one.
package test {
	private import ScalarValues::*;

	calc def L { in x : Integer default = 1; return result : Integer = x; }
	calc def M :> L { in : Integer default = 5; }
	calc def N :> L { in :>> x default = 5; }
	calc def Deeper :> M { in : Integer; }
	calc def Pair { in a : Integer default = 1; in b : Integer default = 2; return result : Integer = a * 10 + b; }
	calc def Second :> Pair { in : Integer; in : Integer default = 7; }
	calc def Mixed :> Pair { in :>> a default = 3; in : Integer default = 7; }
	calc def Required { in x : Integer; return result : Integer = x; }
	calc def Supplied :> Required { in : Integer default = 9; }
	calc def Other { in y : Integer[1]; return result : Integer = y + 1; }
	calc def Both :> Other, Required { in : Integer default = 9; }
	calc def BothInOrder :> Required, Other { in : Integer default = 9; }
	calc def BothByName :> Other, Required { in z :>> x, y default = 8; }
	calc def BothByClause :> Other, Required { in :>> x, y default = 7; }

	part def Direct {
		calc c : M;
		attribute cx : Integer = c.x;
		attribute cr : Integer = c.result;
		calc d : L { in : Integer = 6; }
		attribute dx : Integer = d.x;
		attribute dr : Integer = d.result;
		attribute call : Integer = M();
		calc n : N;
		attribute nx : Integer = n.x;
		attribute ncall : Integer = N();
		attribute second : Integer = Second();
		attribute secondArguments : Integer = Second(3, 4);
		attribute supplied : Integer = Supplied();
		attribute deeper : Integer = Deeper();
		attribute mixed : Integer = Mixed();
		attribute positional : Integer = M(3);
		attribute both : Integer = Both();
		attribute bothArgument : Integer = Both(3);
		attribute bothInOrder : Integer = BothInOrder();
		attribute bothByName : Integer = BothByName();
		attribute bothByClause : Integer = BothByClause();
		attribute bothByClauseArgument : Integer = BothByClause(2);
		calc e : Second { in : Integer = 4; }
		attribute er : Integer = e.result;
	}
	part direct : Direct;
}
