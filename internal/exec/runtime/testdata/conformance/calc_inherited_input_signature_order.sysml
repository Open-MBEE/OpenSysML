package test {
	private import ScalarValues::*;

	// The inputs of a calc are bound in the order of its signature (KerML 7.4.7.2):
	// the owned ones as declared, then what each general lends and no owned one
	// redefines, in the order the generals are stated. An invocation is validated
	// against that order, so the run binds by it too.
	calc def F { in a : Integer; in s : String; return r : Integer = a; }
	calc def N { in p : Integer; in b : Boolean; }
	// F again, its result left for a specialization to compute from what it was passed.
	calc def G { in a : Integer; in s : String; return r : Integer; }

	// Nothing owned: F's inputs, then N's.
	calc def K :> F, N { }
	calc def KReads :> G, N { if b and s == "a" ? a * 100 + p else -1 }
	calc def KDeeper :> KReads { }

	// One owned input standing for the first of each general, then the rest of
	// F, then the rest of N.
	calc def M :> F, N { in x :>> a, p; }
	calc def MReads :> G, N { in x :>> a, p; if b and s == "a" ? x * 100 + 1 else -1 }

	// Every inherited input redefined.
	calc def V :> F, N { in x :>> a, p; in y :>> s, b; }

	// An owned input comes first whichever input it redefines.
	calc def Later :> F { in t :>> s; }

	// An owned input stating no redefinition redefines the one at its position.
	calc def AtFirst :> F { in z : Integer; }
	calc def AtFirstReads :> G { in z : Integer; if s == "a" ? z * 2 else -1 }
	// One past the general's inputs is an input more.
	calc def PastGeneral :> G { in z : Integer; in u : String; in more : Integer; if u == "a" ? z + more else -1 }

	// A default is evaluated after the defaults it reads, wherever the signature puts the two.
	calc def Doubled { in x : Integer default = 5; in y : Integer default = x * 2; x + y }
	calc def DoubledFirst :> Doubled { in :>> y; in :>> x; }
	calc def DoubledOf :> Doubled { in :>> y default = Doubled::x * 2; in :>> x default = 7; }

	// An input redefined under another name leaves a like-named input of an unrelated
	// general an input of its own, after the inputs of the generals stated before it.
	calc def Renamed :> G { in z : Integer; }
	calc def Other { in a : Integer; }
	calc def Both :> Renamed, Other { z * 100 + (if s == "a" ? 10 else 0) + a }
	calc def Stated :> G { in z :>> a; }
	calc def BothStated :> Stated, Other { z * 100 + (if s == "a" ? 10 else 0) + a }
	// An owned input redefining one general's input by clause redefines the input at its
	// position in a general the clause names nothing of.
	calc def OtherClaimed :> Stated, Other { in :>> z; z * 100 + (if s == "a" ? 10 else 0) }
	calc def StatedClaimed :> Stated, Other { in :>> a; z * 100 + (if s == "a" ? 10 else 0) + a }
	// An input redefining one general's input by clause is still the input at its position
	// in the other general; two owned inputs redefining one inherited input stay two.
	calc def Single { in n : Integer; }
	calc def Pair { in flag : Boolean; in tag : String; }
	calc def ClauseOne :> Single, Pair { in x : Integer :>> n; if tag == "s" ? x else -1 }
	calc def ClauseTwo :> Single, Pair { in x : Integer :>> n; in t : String :>> tag; if t == "s" ? x else -1 }
	calc def ClauseLater :> Pair, Single { in t : String :>> tag; if flag and t == "s" ? 1 else -1 }
	calc def ClauseEach :> Single, Pair { in t : String :>> tag; in x : Integer :>> n; if flag and t == "s" ? x else -1 }

	part def Calls {
		attribute k : Integer = K(1, "a", 2, true);
		attribute kReads : Integer = KReads(1, "a", 2, true);
		attribute kNamed : Integer = KReads(b = true, p = 2, s = "a", a = 1);
		attribute kDeeper : Integer = KDeeper(3, "a", 4, true);
		attribute m : Integer = M(4, "a", true);
		attribute mReads : Integer = MReads(4, "a", true);
		attribute v : Integer = V(4, "a");
		attribute later : Integer = Later("a", 5);
		attribute atFirst : Integer = AtFirst(6, "a");
		attribute atFirstReads : Integer = AtFirstReads(6, "a");
		attribute pastGeneral : Integer = PastGeneral(7, "a", 8);
		attribute doubledFirst : Integer = DoubledFirst();
		attribute doubledOf : Integer = DoubledOf();
		attribute both : Integer = Both(1, "a", 3);
		attribute bothNamed : Integer = Both(a = 3, s = "a", z = 1);
		attribute bothStated : Integer = BothStated(1, "a", 3);
		attribute otherClaimed : Integer = OtherClaimed(1, "a");
		attribute statedClaimed : Integer = StatedClaimed(1, "a");
		attribute clauseOne : Integer = ClauseOne(5, "s");
		attribute clauseTwo : Integer = ClauseTwo(5, "s");
		attribute clauseLater : Integer = ClauseLater("s", true);
		attribute clauseEach : Integer = ClauseEach("s", 5, true);
	}
	part calls : Calls;
}
