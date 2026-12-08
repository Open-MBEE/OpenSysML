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
	// The redefined input, named through the general that declared it, reads the redefining one.
	calc def BothQualified :> Renamed, Other { G::a * 100 + a }
	// An owned input redefining one general's input by clause redefines the input at its
	// position in a general the clause names nothing of.
	calc def OtherClaimed :> Stated, Other { in :>> z; z * 100 + (if s == "a" ? 10 else 0) }
	calc def StatedClaimed :> Stated, Other { in :>> a; a * 100 + (if s == "a" ? 10 else 0) }
	// An input redefining one general's input by clause is still the input at its position
	// in the other general; two owned inputs redefining one inherited input stay two.
	calc def Single { in n : Integer; }
	calc def Pair { in flag : Integer; in tag : Integer; }
	calc def ClauseOne :> Single, Pair { in x : Integer :>> n; x * 10 + tag }
	calc def ClauseTwo :> Single, Pair { in x : Integer :>> n; in t : Integer :>> tag; x * 10 + t }
	calc def ClauseLater :> Pair, Single { in t : Integer :>> tag; t * 10 + flag }
	calc def ClauseEach :> Single, Pair { in t : Integer :>> tag; in x : Integer :>> n; t * 100 + x * 10 + flag }
	// Two owned inputs redefining one inherited input stay two when it has a default, which each inherits.
	calc def Defaulted { in n : Integer default = 4; }
	calc def TwoOfOne :> Defaulted { in x :>> n; in y :>> n; x * 10 + y }
	// A clause naming an input by its short name redefines that input and not the one at its position.
	calc def Short { in <p1> one : Integer; in <p2> other : String; }
	calc def ByShort :> Short { in x : String :>> p2; if x == "a" ? one else -1 }
	// A second input redefining one of the inputs the first redefines inherits that input's default.
	calc def DefaultedToo { in m : Integer default = 9; }
	calc def SiblingOfTwo :> DefaultedToo, Defaulted { in x :>> m, n; in y :>> n; x * 10 + y }
	calc def SiblingStating :> Defaulted { in x :>> n default = 5; in y :>> n; x * 10 + y }
	// Two inputs redefining the same two inputs take the first general's default, however the clause is ordered.
	calc def SiblingOfBoth :> DefaultedToo, Defaulted { in x :>> m, n; in y :>> n, m; x * 10 + y }
	// A clause qualified by a general names that general's input, not another's of the same name or short name.
	calc def ShortFirst { in a : Integer; in <p> one : String; }
	calc def ShortSecond { in <p> two : Integer; in t : Integer; }
	calc def ByQualifiedShort :> ShortFirst, ShortSecond { in x : Integer :>> ShortSecond::p; if one == "s" ? x * 10 + t else -1 }
	calc def NamedFirst { in a : Integer; in q : String; }
	calc def NamedSecond { in q : Integer; in t : Integer; }
	calc def ByQualifiedName :> NamedFirst, NamedSecond { in x : Integer :>> NamedSecond::q; if q == "s" ? x * 10 + t else -1 }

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
		attribute bothQualified : Integer = BothQualified(1, "a", 3);
		attribute otherClaimed : Integer = OtherClaimed(1, "a");
		attribute statedClaimed : Integer = StatedClaimed(1, "a");
		attribute clauseOne : Integer = ClauseOne(5, 7);
		attribute clauseTwo : Integer = ClauseTwo(5, 7);
		attribute clauseLater : Integer = ClauseLater(7, 3);
		attribute clauseEach : Integer = ClauseEach(7, 5, 3);
		attribute twoOfOne : Integer = TwoOfOne(1, 2);
		attribute twoOfOneDefault : Integer = TwoOfOne(1);
		attribute byShort : Integer = ByShort("a", 7);
		attribute siblingOfTwo : Integer = SiblingOfTwo(1);
		attribute siblingStating : Integer = SiblingStating();
		attribute siblingOfBoth : Integer = SiblingOfBoth();
		attribute byQualifiedShort : Integer = ByQualifiedShort(1, "s", 3);
		attribute byQualifiedName : Integer = ByQualifiedName(1, "s", 3);
	}
	part calls : Calls;
}
