// A usage that redefines an inherited feature under another name does not inherit
// it (KerML 7.3.4.5, 8.3.3.1.10), so a feature it declares under the freed name is
// the one that name denotes in it: read through a calc, analysis or verification
// usage, the name answers the new feature's value and the redefining feature keeps
// its own, as on a part. A redefinition that keeps the name answers its own value.
// The body the usage inherits runs with the redefining feature's value too, whether
// a usage or a specializing definition redefines the attribute, under either name.
// The redefining value is held to its own feature, whatever the freed name now declares,
// and reads what the calc stating it reads: the inputs of the calc a usage is nested in,
// or of the constraint it is nested in, and only the names that denote those inputs
// where the redefinition is written: never those of a calc a definition declared
// elsewhere is only used in, nor one the stating usage declares an attribute under.
// A constraint nested in a constraint keeps reading its own definition's scope.
package test {
	private import ScalarValues::*;
	private import VerificationCases::*;

	part def Operator { attribute id : Integer default = 7; }

	verification def Check {
		subject n : Integer;
		attribute tol : Integer default = 1;
		part gear : Operator;
		return verdict : VerdictKind = PassIf(n > 0);
	}
	calc def Compute {
		attribute tol : Integer default = 1;
		return r : Integer = 10;
	}
	analysis def Study {
		subject n : Integer;
		attribute tol : Integer default = 1;
		return r : Integer = n;
	}
	calc def Scaled {
		attribute tol : Integer default = 1;
		attribute twice : Integer = tol * 2;
		return r : Integer = tol * 10;
	}
	calc def Tighter :> Scaled { attribute :>> tol default = 2; }
	calc def Renamed :> Scaled { attribute tight :>> tol = 2; }
	verification def Within {
		subject n : Integer;
		attribute tol : Integer default = 1;
		return verdict : VerdictKind = PassIf(n > tol);
	}
	analysis def Margin {
		subject n : Integer;
		attribute tol : Integer default = 1;
		return r : Integer = n * tol;
	}
	calc def Nesting {
		in x : Integer;
		attribute tol : Integer = 100;
		calc inner : Scaled { attribute lim :>> tol = x + 3; }
		return o : Integer = inner.r + inner.lim;
	}
	calc def Invoking {
		in x : Integer;
		calc inner : Scaled { attribute :>> tol = x; }
		return o : Integer = inner();
	}
	constraint def Bounding {
		in x : Integer;
		calc inner : Scaled { attribute :>> tol = x; }
		inner.r > 25
	}
	calc def Sibling {
		in x : Integer;
		calc sib : Scaled { attribute :>> tol = x; }
		calc mid {
			calc inner :> sib;
			return m : Integer = inner.r;
		}
		return o : Integer = mid.m;
	}
	calc def Owning {
		in k : Integer;
		calc inner : Scaled { attribute k : Integer = 5; attribute :>> tol = k; }
		return o : Integer = inner.r;
	}
	constraint def OwningBound {
		in k : Integer;
		calc inner : Scaled { attribute k : Integer = 5; attribute :>> tol = k; }
		inner.r > 25
	}
	attribute limit : Integer = 100;
	constraint def Below { in v : Integer; v < limit }
	constraint def Hosting {
		in limit : Integer;
		constraint inner : Below { in v = 50; }
		inner()
	}
	calc def HostingCalc {
		in limit : Integer;
		constraint inner : Below;
		return b : Boolean = inner(50);
	}
	calc def HostingOther {
		in other : Integer;
		constraint inner : Below;
		return b : Boolean = inner(50);
	}
	calc def HostingArgument {
		in limit : Integer;
		constraint inner : Below { in v = limit; }
		return b : Boolean = inner();
	}
	calc def Renaming :> Nesting { in y : Integer :>> x; }
	calc def Next { in n : Integer; return r : Integer = n + 1; }
	calc def NextOf { in x : Integer; in n : Integer; return r : Integer = n + 1; }
	constraint def Chained {
		in x : Integer;
		calc c : Scaled { attribute :>> tol = x; }
		calc inner : Next { in n = c.r; }
		inner.r < 35
	}
	constraint def ChainedInvoked {
		in x : Integer;
		calc c : Scaled { attribute :>> tol = x; }
		calc inner : NextOf { in x = 7; in n = c.r; }
		inner() < 35
	}
	constraint def ChainedBelow {
		in x : Integer;
		calc c : Scaled { attribute :>> tol = x; }
		constraint inner : Below { in v = c.r; }
		inner()
	}
	constraint def Passing {
		in x : Integer;
		calc inner : Next { in n = x; }
		inner.r > 25
	}
	calc def Clashing {
		in x : Integer;
		calc c : Scaled { attribute :>> tol = x; }
		calc inner : NextOf { in x = 7; in n = c.r; }
		return o : Integer = inner();
	}
	calc def Carrying { in a : Integer; in n : Integer; return r : Integer = n; }
	constraint def InvokedTwice {
		in x : Integer;
		calc inner : Carrying { in :>> a; in :>> n = twice.r; calc twice : Next { in n = a; } }
		inner(1) + inner(5) == 8
	}
	calc def SharedOuter {
		in lim : Integer;
		constraint a { 50 < lim }
		calc mid { constraint b :> a; return r : Boolean = b(); }
		return o : Boolean = mid.r;
	}
	constraint def Pair { in a : Integer; in b : Integer; a < b }
	constraint def DefaultedPair {
		in x : Integer;
		constraint inner : Pair { in :>> a; in :>> b = a + 1; }
		inner(x)
	}
	calc def SteppingHost {
		in lim : Integer;
		constraint inner : Below { attribute y : Integer = 0; assign y := lim; }
		return b : Boolean = inner(50);
	}
	calc def SteppingShadow {
		in limit : Integer;
		constraint inner : Below { attribute y : Integer = 0; assign y := limit; }
		return b : Boolean = inner(50);
	}
	calc def NestedStep {
		in cap : Integer;
		constraint inner {
			in v : Integer;
			constraint s { v < cap }
			s()
		}
		return ok : Boolean = inner(50);
	}
	constraint def NestedLocal {
		in v : Integer;
		attribute lim : Integer = 60;
		constraint s { v < lim }
		s()
	}
	calc def NestedDeep {
		in cap : Integer;
		constraint a {
			in v : Integer;
			constraint b { constraint c { v < cap } c() }
			b()
		}
		return ok : Boolean = a(50);
	}
	constraint def Limited {
		attribute lim : Integer = 60;
		constraint child { in v : Integer; v < lim }
		child(50)
	}
	constraint def Borrowing {
		attribute lim : Integer = 10;
		Limited::child(50)
	}
	constraint def Under60 { in v : Integer; v < 60 }
	constraint def Reassigned {
		in v : Integer;
		constraint s { v < 60 }
		assign v := 10;
		s()
	}
	constraint def Rebound {
		in v : Integer;
		constraint s : Under60 { in v = v; }
		assign v := 10;
		s()
	}
	constraint def SiblingRead {
		in v : Integer;
		constraint sib { v < 60 }
		constraint caller { in v : Integer; assign v := 10; sib() }
		caller(5)
	}
	constraint def NestedCalc {
		in v : Integer;
		calc s { return r : Integer = v + 1; }
		s() < 100
	}
	constraint def NestedCalcAttr {
		in v : Integer;
		attribute lim : Integer default = 60;
		calc s { return r : Integer = lim - v; }
		s() > 0
	}
	constraint def NestedCalcStricter :> NestedCalcAttr { attribute :>> lim = 10; }
	attribute outerScale : Integer = 2;
	calc def ScaledOutside { return r : Integer = outerScale * 10; }
	calc def DefaultedOutside { in n : Integer = outerScale + 1; return r : Integer = n; }
	constraint def BelowOutside { in n : Integer = outerScale + 1; n == 3 }
	constraint def InheritedBody {
		attribute outerScale : Integer = 7;
		calc inner : ScaledOutside;
		inner() == 20
	}
	constraint def InheritedDefault {
		in outerScale : Integer;
		calc inner : DefaultedOutside;
		inner() == 3
	}
	calc def InheritedDefaultInCalc {
		in outerScale : Integer;
		calc inner : DefaultedOutside;
		return r : Integer = inner();
	}
	constraint def InheritedConstraintDefault {
		in outerScale : Integer;
		constraint inner : BelowOutside;
		inner()
	}
	calc def InheritedConstraintDefaultInCalc {
		in outerScale : Integer;
		constraint inner : BelowOutside;
		return ok : Boolean = inner();
	}
	constraint def RenamedBase { in x : Integer; }
	constraint def RenamedHost :> RenamedBase {
		in y : Integer :>> x;
		constraint inner { in x : Integer; x < 60 }
		inner(50)
	}
	constraint def RenamedHostOver :> RenamedBase {
		in y : Integer :>> x;
		constraint inner { in x : Integer; x < 60 }
		inner(80)
	}
	constraint def SiblingDefaultBase {
		in v : Integer;
		constraint sib { v < 60 }
		constraint inner { in ok : Boolean = sib(); ok }
	}
	constraint def SiblingDefault :> SiblingDefaultBase {
		constraint inner2 :> inner;
		inner2()
	}
	constraint def BodyBase {
		in v : Integer;
		attribute lim : Integer default = 60;
		calc s { return r : Integer = lim - v; }
	}
	constraint def BodyStricter :> BodyBase {
		attribute :>> lim = 10;
		calc t :> s;
		t() > 0
	}
	constraint def BodyStricterResult :> BodyBase {
		attribute :>> lim = 10;
		calc t :> s;
		t.r > 0
	}
	calc def BodyCalcBase { in v : Integer; calc s { return r : Integer = v + 1; } }
	calc def BodyCalc :> BodyCalcBase { calc t :> s; return res : Integer = t(); }
	// A subsetting calc read as a function closes over the host run its inherited body reads.
	calc def ApplyTo { in calc f { in x : Integer; return : Integer; } in a : Integer; return : Integer = f(a); }
	calc def PassedBase { in v : Integer; calc s { in x : Integer; return r : Integer = x + v; } }
	calc def PassedCalc :> PassedBase { calc t :> s; return res : Integer = ApplyTo(t, 2); }
	constraint def PassedCheckBase { in v : Integer; calc s { in x : Integer; return r : Integer = x + v; } }
	constraint def PassedCheck :> PassedCheckBase { calc t :> s; ApplyTo(t, 2) == 7 }
	constraint def WrittenBase { in v : Integer; calc s { return r : Integer = v + outerScale; } }
	constraint def WrittenBody :> WrittenBase { in :>> v; in outerScale : Integer; calc t :> s; t() == 7 }
	calc def WrittenCalcBase { in v : Integer; calc s { return r : Integer = v + outerScale; } }
	calc def WrittenCalcBody :> WrittenCalcBase { in :>> v; in outerScale : Integer; calc t :> s; return res : Integer = t(); }
	constraint def WrittenDefaultBase { in v : Integer; constraint inner { in n : Integer = v + outerScale; n == 7 } }
	constraint def WrittenDefault :> WrittenDefaultBase { in :>> v; in outerScale : Integer; constraint inner2 :> inner; inner2() }
	calc def NestedCalcDeep {
		in cap : Integer;
		constraint inner {
			in v : Integer;
			calc s { return r : Integer = v + cap; }
			s() < 100
		}
		return ok : Boolean = inner(50);
	}
	calc def Echo { in x : Integer; return r : Integer = x + 1; }
	constraint def SameName {
		in x : Integer;
		calc inner : Echo { in x = x; }
		inner.r > 3
	}
	attribute k : Integer = 2;
	calc def Outside :> Scaled { attribute :>> tol = k; }
	calc def Shadowing {
		in k : Integer;
		calc inner : Outside;
		return o : Integer = inner.r + inner();
	}

	part def Base {
		verification check : Check { subject n = 3; }
		calc compute : Compute;
		analysis study : Study { subject n = 3; }
		calc kept : Compute;
	}
	part def Changed :> Base {
		verification :>> check : Check {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
			part cog redefines Check::gear { attribute :>> id = 9; }
			part gear : Operator { attribute :>> id = 11; }
		}
		calc :>> compute : Compute {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
		}
		analysis :>> study : Study {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
		}
		calc :>> kept : Compute { attribute :>> tol = 2; }

		attribute k : Integer default = 6;
		calc plain : Scaled;
		calc same : Scaled { attribute :>> tol = k; }
		calc other : Scaled { attribute tight :>> tol = k + 1; attribute tol : Integer = 5; }
		calc tighter : Tighter;
		calc tightest : Tighter { attribute :>> tol = 4; }
		calc renamed : Renamed;
		verification within : Within { subject n = 2; attribute :>> tol = 2; }
		verification inside : Within { subject n = 2; }
		analysis margin : Margin { subject n = 3; attribute lim :>> tol = 4; }
		calc retyped : Scaled { attribute tight :>> tol = 2; attribute tol : Boolean = true; }

		attribute checkTol : Integer = check.tol;
		attribute checkTight : Integer = check.tight;
		attribute checkGear : Integer = check.gear.id;
		attribute checkCog : Integer = check.cog.id;
		attribute computeTol : Integer = compute.tol;
		attribute computeTight : Integer = compute.tight;
		attribute studyTol : Integer = study.tol;
		attribute studyTight : Integer = study.tight;
		attribute keptTol : Integer = kept.tol;

		attribute plainResult : Integer = plain.r;
		attribute sameResult : Integer = same.r;
		attribute sameLocal : Integer = same.twice;
		attribute sameTol : Integer = same.tol;
		attribute otherResult : Integer = other.r;
		attribute otherTol : Integer = other.tol;
		attribute otherTight : Integer = other.tight;
		attribute tighterResult : Integer = tighter.r;
		attribute tightestResult : Integer = tightest.r;
		attribute renamedResult : Integer = renamed.r;
		attribute invokedResult : Integer = Tighter();
		attribute withinVerdict = within.verdict;
		attribute insideVerdict = inside.verdict;
		attribute marginResult : Integer = margin.r;
		attribute retypedResult : Integer = retyped.r;
		attribute retypedTol : Boolean = retyped.tol;
		attribute retypedTight : Integer = retyped.tight;
		attribute nestedResult : Integer = Nesting(4);
		attribute nestedInvoked : Integer = Invoking(4);
		attribute nestedOutside : Integer = Shadowing(7);
		attribute boundLow : Boolean = Bounding(2);
		attribute boundHigh : Boolean = Bounding(3);
		attribute nestedSibling : Integer = Sibling(3);
		attribute ownAttribute : Integer = Owning(1);
		attribute ownAttributeBound : Boolean = OwningBound(1);
		attribute hostedWithin : Boolean = Hosting(10);
		attribute hostedInCalc : Boolean = HostingCalc(10);
		attribute hostedOther : Boolean = HostingOther(10);
		attribute belowDirect : Boolean = Below(50);
		attribute hostedArgument : Boolean = HostingArgument(10);
		attribute hostedArgumentOver : Boolean = HostingArgument(200);
		attribute renamedInput : Integer = Renaming(4);
		attribute chainedLow : Boolean = Chained(3);
		attribute chainedHigh : Boolean = Chained(4);
		attribute chainedInvokedLow : Boolean = ChainedInvoked(3);
		attribute chainedInvokedHigh : Boolean = ChainedInvoked(4);
		attribute chainedBelowLow : Boolean = ChainedBelow(3);
		attribute chainedBelowHigh : Boolean = ChainedBelow(10);
		attribute passedLow : Boolean = Passing(3);
		attribute passedHigh : Boolean = Passing(30);
		attribute clashingInput : Integer = Clashing(3);
		attribute invokedTwice : Boolean = InvokedTwice(0);
		attribute sharedOuterHigh : Boolean = SharedOuter(60);
		attribute sharedOuterLow : Boolean = SharedOuter(10);
		attribute defaultedPair : Boolean = DefaultedPair(3);
		attribute steppingHost : Boolean = SteppingHost(60);
		attribute steppingShadow : Boolean = SteppingShadow(10);
		attribute nestedStepHigh : Boolean = NestedStep(60);
		attribute nestedStepLow : Boolean = NestedStep(10);
		attribute nestedLocalLow : Boolean = NestedLocal(50);
		attribute nestedLocalHigh : Boolean = NestedLocal(70);
		attribute nestedDeepHigh : Boolean = NestedDeep(60);
		attribute nestedDeepLow : Boolean = NestedDeep(10);
		attribute qualifiedChild : Boolean = Borrowing();
		attribute reassigned : Boolean = Reassigned(100);
		attribute rebound : Boolean = Rebound(100);
		attribute siblingReadHigh : Boolean = SiblingRead(100);
		attribute siblingReadLow : Boolean = SiblingRead(50);
		attribute nestedCalcLow : Boolean = NestedCalc(50);
		attribute nestedCalcHigh : Boolean = NestedCalc(100);
		attribute nestedCalcAttr : Boolean = NestedCalcAttr(50);
		attribute nestedCalcStricterLow : Boolean = NestedCalcStricter(5);
		attribute nestedCalcStricterHigh : Boolean = NestedCalcStricter(50);
		attribute inheritedBody : Boolean = InheritedBody();
		attribute inheritedDefault : Boolean = InheritedDefault(50);
		attribute inheritedDefaultInCalc : Integer = InheritedDefaultInCalc(50);
		attribute inheritedConstraintDefault : Boolean = InheritedConstraintDefault(50);
		attribute inheritedConstraintDefaultInCalc : Boolean = InheritedConstraintDefaultInCalc(50);
		attribute renamedHostArgument : Boolean = RenamedHost(70);
		attribute renamedHostArgumentOver : Boolean = RenamedHostOver(10);
		attribute siblingDefaultLow : Boolean = SiblingDefault(50);
		attribute siblingDefaultHigh : Boolean = SiblingDefault(100);
		attribute bodyStricterLow : Boolean = BodyStricter(5);
		attribute bodyStricterHigh : Boolean = BodyStricter(50);
		attribute bodyStricterResult : Boolean = BodyStricterResult(5);
		attribute bodyInCalc : Integer = BodyCalc(5);
		attribute bodyPassedInCalc : Integer = PassedCalc(5);
		attribute bodyPassedInCheck : Boolean = PassedCheck(5);
		attribute bodyPassedInCheckOver : Boolean = PassedCheck(6);
		attribute writtenBody : Boolean = WrittenBody(5, 100);
		attribute writtenCalcBody : Integer = WrittenCalcBody(5, 100);
		attribute writtenDefault : Boolean = WrittenDefault(5, 100);
		attribute nestedCalcDeepLow : Boolean = NestedCalcDeep(10);
		attribute nestedCalcDeepHigh : Boolean = NestedCalcDeep(60);
		attribute sameNameHigh : Boolean = SameName(5);
		attribute sameNameLow : Boolean = SameName(1);
	}
	part def Plain :> Base {
		attribute checkTol : Integer = check.tol;
		attribute computeTol : Integer = compute.tol;
	}

	part changed : Changed;
	part plain : Plain;
}
