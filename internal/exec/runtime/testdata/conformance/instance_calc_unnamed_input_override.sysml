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

	calc def First { in x : Integer[1]; }
	calc def Next { in y : Integer[1]; }
	calc def Joined :> First, Next { in z :>> x, y default = 1; }
	calc def Reused :> Joined { in :>> z; in y : Integer[1]; return r : Integer = z * 10 + y; }
	calc def Rejoined :> Joined { in x : Integer[1]; return r : Integer = x; }
	calc def Renamed :> Required { in w :>> x; }
	calc def Restored :> Renamed { in x : Integer; }
	calc def Preset { in x : Integer[1] default = 3; }
	calc def Fixed { in y : Integer[1] = 5; }
	calc def FixedFirst :> Fixed, Preset { in z :>> x, y; return r : Integer = z; }
	calc def FixedLast :> Preset, Fixed { in z :>> x, y; return r : Integer = z; }
	calc def Head { in p : Integer[1]; in s : Integer[1]; }
	calc def Tail { in k : Integer[1]; in q : Integer[1] default = k + 1; }
	calc def Crossed :> Tail, Head { in m :>> p, q; in n :>> s, k; return r : Integer = m; }
	calc def CrossedInOrder :> Head, Tail { in m :>> p, q; in n :>> s, k; return r : Integer = m; }
	calc def Low { in a : Integer default = 1; return r : Integer = a; }
	calc def High { in p : Integer default = 3; }
	calc def LowHigh :> Low, High { in : Integer; }
	calc def HighLow :> High, Low { in : Integer; }
	calc def LowHighNamed :> Low, High { in c :>> a, p; }
	calc def LowHighClause :> Low, High { in :>> a, p; }
	calc def HighLowClause :> Low, High { in :>> p, a; }
	calc def LowChild :> Low { }
	calc def ChildHigh :> LowChild, High { in : Integer; }
	calc def HighChild :> High, LowChild { in : Integer; }
	calc def ChildHighClause :> LowChild, High { in :>> p, a; }
	calc def Texted { in a : Integer; in s : String; return r : Integer = a; }
	calc def Flagged { in p : Integer; in b : Boolean; }
	calc def TextedFlagged :> Texted, Flagged { in x :>> a, p; }
	calc def BothRedefined :> Texted, Flagged { in x :>> a, p; in y :>> s, b; }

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
		attribute reused : Integer = Reused(2, 3);
		attribute reusedByName : Integer = Reused(y = 3);
		attribute rejoined : Integer = Rejoined(7);
		attribute restored : Integer = Restored(7);
		attribute fixedFirst : Integer = FixedFirst();
		attribute fixedLast : Integer = FixedLast();
		attribute lowHigh : Integer = LowHigh();
		attribute highLow : Integer = HighLow();
		attribute lowHighNamed : Integer = LowHighNamed();
		attribute lowHighClause : Integer = LowHighClause();
		attribute highLowClause : Integer = HighLowClause();
		attribute childHigh : Integer = ChildHigh();
		attribute highChild : Integer = HighChild();
		attribute childHighClause : Integer = ChildHighClause();
		calc referenced : High;
		calc lowReferencing : Low ::> referenced { in :>> p, a; }
		attribute lowReferencingCall : Integer = lowReferencing();
		attribute textedFlagged : Integer = TextedFlagged(4, true, "a");
		attribute bothRedefined : Integer = BothRedefined(4, "a");
		attribute crossed : Integer = Crossed(n = 2);
		attribute crossedInOrder : Integer = CrossedInOrder(n = 2);
		calc e : Second { in : Integer = 4; }
		attribute er : Integer = e.result;
	}
	part direct : Direct;
}
