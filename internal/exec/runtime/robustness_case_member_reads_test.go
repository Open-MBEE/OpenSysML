package runtime

import (
	"errors"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"strings"
	"testing"
)

// TestRuntimeRobustnessCaseMemberReads covers reading a case usage's features other
// than its outputs: a subject, actor or input nothing binds is undetermined rather than
// a refusal, a null or a verdict; an actor bound to several values keeps the range it
// redefines; a name the case declares nothing under stays an unknown output.
func TestRuntimeRobustnessCaseMemberReads(t *testing.T) {
	src := `package test {
		private import ScalarValues::*;
		private import VerificationCases::*;
		part def Operator { attribute id : Integer default = 7; }
		part op : Operator;
		part op2 : Operator { attribute :>> id = 9; }
		verification def CheckPositive {
			subject n : Integer;
			actor who : Operator;
			actor many : Operator[0..*];
			in limit : Integer = 10;
			in open : Integer;
			in vals : Integer[0..*];
			return verdict : VerdictKind = PassIf(n > 0 and n <= limit);
		}
		verification checkThree : CheckPositive { subject n = 3; actor who = op; }
		verification checkNothing : CheckPositive;
		verification checkMany : CheckPositive { subject n = 3; actor many = (op, op2); }
		analysis def Scale {
			subject n : Integer;
			actor who : Operator;
			return r : Integer = n * 2;
		}
		analysis scaledFour : Scale { subject n = 4; }
		verification def Crewed {
			subject n : Integer;
			actor pilot : Operator;
			attribute pilotId : Integer = pilot.id;
			return verdict : VerdictKind = PassIf(n > 0 and pilot.id > 0);
		}
		verification crewed : Crewed { subject n = 3; actor crew = op2; }
		verification def Geared {
			subject n : Integer;
			part gear : Operator { attribute w : Integer = n * 2; }
			return verdict : VerdictKind = PassIf(n > 0);
		}
		part def Holder {
			attribute value : Integer default = 3;
			verification check : Geared { subject n = value; }
		}
		part holder : Holder;
		part other : Holder { :>> value = 5; }
		verification def Toleranced {
			subject n : Integer;
			attribute tol : Integer default = 1;
			return verdict : VerdictKind = PassIf(n > 0);
		}
		verification reused : Toleranced { subject n = 3; attribute tight :>> tol; attribute tol : Integer; }
		calc def Scaled {
			attribute tol : Integer default = 1;
			return r : Integer = tol * 10;
		}
		calc unvalued : Scaled { attribute tight :>> tol; attribute tol : Integer = 5; }
		verification valued : Toleranced { subject n = 3; attribute tight :>> tol = 2; attribute tol : Integer = 5; }
	}`
	ctx, idx := libraryShapeContext(t, src)
	root := idx.DocumentRoot("<test>")

	t.Run("an unbound subject reads undetermined, never pass and never unknown output", func(t *testing.T) {
		read := mustEvalIn(t, ctx, root, "test::checkNothing.n")
		if read.Kind != ValUndetermined {
			t.Fatalf("checkNothing.n = %s, want <undetermined>", FormatValue(read))
		}
		_, err := evalIn(t, ctx, root, "test::checkNothing.verdict")
		if !errors.Is(err, errUnboundSubject) {
			t.Fatalf("checkNothing.verdict: error = %v, want the unbound subject", err)
		}
	})

	t.Run("an unbound actor is undetermined and the case still runs", func(t *testing.T) {
		if read := mustEvalIn(t, ctx, root, "test::scaledFour.who"); read.Kind != ValUndetermined {
			t.Fatalf("scaledFour.who = %s, want <undetermined>", FormatValue(read))
		}
		if read := mustEvalIn(t, ctx, root, "test::scaledFour.r"); FormatValue(read) != "[8]" {
			t.Fatalf("scaledFour.r = %s, want [8]", FormatValue(read))
		}
	})

	t.Run("a bound actor reads beside the subject and the verdict", func(t *testing.T) {
		for expr, want := range map[string]string{
			"test::checkThree.n":       "3",
			"test::checkThree.who.id":  "7",
			"test::checkThree.limit":   "10",
			"test::checkThree.verdict": "[VerdictKind::pass]",
		} {
			if got := FormatValue(mustEvalIn(t, ctx, root, expr)); got != want {
				t.Errorf("%s = %s, want %s", expr, got, want)
			}
		}
	})

	t.Run("an actor bound to several values keeps the range it redefines", func(t *testing.T) {
		if got := FormatValue(mustEvalIn(t, ctx, root, "test::checkMany.verdict")); got != "[VerdictKind::pass]" {
			t.Fatalf("checkMany.verdict = %s, want [pass]", got)
		}
		many := mustEvalIn(t, ctx, root, "test::checkMany.many")
		if many.Kind != ValSequence || len(elementsOf(many)) != 2 {
			t.Fatalf("checkMany.many = %s, want two actors", FormatValue(many))
		}
	})

	t.Run("a parameter nothing supplies reads undetermined whatever its lower bound", func(t *testing.T) {
		for _, expr := range []string{"test::checkThree.open", "test::checkThree.vals", "test::checkThree.many"} {
			if read := mustEvalIn(t, ctx, root, expr); read.Kind != ValUndetermined {
				t.Errorf("%s = %s, want <undetermined> whatever the lower bound", expr, FormatValue(read))
			}
		}
	})

	t.Run("an actor renamed at its position binds the actor it redefines", func(t *testing.T) {
		for expr, want := range map[string]string{
			"test::crewed.crew.id": "9",
			"test::crewed.pilotId": "9",
			"test::crewed.verdict": "[VerdictKind::pass]",
		} {
			if got := FormatValue(mustEvalIn(t, ctx, root, expr)); got != want {
				t.Errorf("%s = %s, want %s", expr, got, want)
			}
		}
	})

	t.Run("a case on two owners reads two parts, each with its owner's values", func(t *testing.T) {
		if got := FormatValue(mustEvalIn(t, ctx, root, "test::holder.check.gear.w")); got != "6" {
			t.Errorf("holder.check.gear.w = %s, want 6", got)
		}
		if got := FormatValue(mustEvalIn(t, ctx, root, "test::other.check.gear.w")); got != "10" {
			t.Errorf("other.check.gear.w = %s, want 10", got)
		}
		if got := FormatValue(mustEvalIn(t, ctx, root, "test::holder.check.gear != test::other.check.gear")); got != "true" {
			t.Errorf("the two owners' gears compare %s, want distinct objects", got)
		}
	})

	t.Run("restoring a snapshot forgets the occurrence made since, so a reuse of its identity is not it", func(t *testing.T) {
		ctx, idx := libraryShapeContext(t, src)
		root := idx.DocumentRoot("<test>")
		holder := mustEvalIn(t, ctx, root, "test::holder")
		before, err := ctx.Snapshot()
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		gear := mustEvalIn(t, ctx, root, "test::holder.check.gear")
		gearInst, _ := ctx.Instance(gear.Instance)
		occurrence := gearInst.owner.ID
		before.Restore()
		if _, live := ctx.instances[occurrence]; live {
			t.Fatalf("the check occurrence #%d survives the restore", occurrence)
		}
		taker, err := ctx.Instantiate(namedOrFoundSymbol(t, idx, "test::Operator", root, ast.DefPart, ast.UsagePart))
		if err != nil {
			t.Fatalf("Instantiate: %v", err)
		}
		if taker.ID != occurrence {
			t.Fatalf("the unrelated object is #%d, want it to take the freed #%d", taker.ID, occurrence)
		}
		if again := mustEvalIn(t, ctx, root, "test::holder"); again.Instance != holder.Instance {
			t.Fatalf("holder after the restore = #%d, want #%d", again.Instance, holder.Instance)
		}
		again := mustEvalIn(t, ctx, root, "test::holder.check.gear")
		againInst, _ := ctx.Instance(again.Instance)
		if againInst.owner == nil || againInst.owner.ID == taker.ID || againInst.owner.Type != gearInst.owner.Type {
			t.Fatalf("holder.check.gear after the restore is held by %s, want a fresh occurrence of the check",
				FormatValue(Value{Kind: ValInstance, Instance: againInst.owner.ID}))
		}
		if got := FormatValue(mustEvalIn(t, ctx, root, "test::holder.check.gear.w")); got != "6" {
			t.Errorf("holder.check.gear.w after the restore = %s, want 6", got)
		}
	})

	t.Run("an image of the owner carries the occurrence its case is", func(t *testing.T) {
		ctx, idx := libraryShapeContext(t, src)
		root := idx.DocumentRoot("<test>")
		holder := mustEvalIn(t, ctx, root, "test::other")
		gear := mustEvalIn(t, ctx, root, "test::other.check.gear")
		owner, _ := ctx.Instance(holder.Instance)
		dst := imageInto(t, ctx, owner)
		if _, carried := dst.Instance(gear.Instance); !carried {
			t.Fatalf("gear #%d is not in the image", gear.Instance)
		}
		made := len(dst.created)
		copied := mustEvalIn(t, dst, root, "test::other.check.gear")
		if copied.Instance != gear.Instance || len(dst.created) != made {
			t.Fatalf("other.check.gear in the copy = #%d (%d objects made), want the imported #%d and none made",
				copied.Instance, len(dst.created)-made, gear.Instance)
		}
		if got := FormatValue(mustEvalIn(t, dst, root, "test::other.check.gear.w")); got != "10" {
			t.Errorf("other.check.gear.w in the copy = %s, want 10", got)
		}
	})

	t.Run("a feature reusing a redefined name never reads the feature the name was freed from", func(t *testing.T) {
		if read := mustEvalIn(t, ctx, root, "test::reused.tol"); read.Kind != ValUndetermined {
			t.Errorf("reused.tol = %s, want <undetermined>: the new attribute binds no value", FormatValue(read))
		}
		for expr, want := range map[string]string{
			"test::reused.tight":   "1",
			"test::valued.tol":     "5",
			"test::valued.tight":   "2",
			"test::valued.verdict": "[VerdictKind::pass]",
			"test::unvalued.r":     "[10]",
			"test::unvalued.tight": "1",
			"test::unvalued.tol":   "5",
		} {
			if got := FormatValue(mustEvalIn(t, ctx, root, expr)); got != want {
				t.Errorf("%s = %s, want %s", expr, got, want)
			}
		}
	})

	t.Run("a calc nested in a constraint reads the constraint's input through its redefinition", func(t *testing.T) {
		nested := `package test {
			private import ScalarValues::*;
			calc def Scaled {
				attribute tol : Integer default = 1;
				return r : Integer = tol * 10;
			}
			constraint def Bounding {
				in x : Integer;
				calc inner : Scaled { attribute :>> tol = x; }
				inner.r > 25
			}
			part def Holder {
				attribute k : Integer default = 3;
				attribute low : Integer default = 2;
				constraint held : Bounding { in x = k; }
				constraint broken : Bounding { in x = low; }
			}
			part holder : Holder;
		}`
		ctx, idx := libraryShapeContext(t, nested)
		for name, want := range map[string]bool{"test::Holder::held": true, "test::Holder::broken": false} {
			sym := lookupOne(t, idx, name)
			holds, err := ctx.EvaluateConstraint(sym, sym.OwnerScope)
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if holds != want || (err != nil) == want || want == violated {
				t.Errorf("%s holds = %v, %v; want %v", name, holds, err, want)
			}
		}
		// The definition checked with an argument binds the input as a checked usage does.
		bounding := lookupOne(t, idx, "test::Bounding")
		for arg, want := range map[int64]bool{2: false, 3: true} {
			result, err := ctx.CheckConstraintWith(bounding, bounding.OwnerScope, nil, CheckArgs{Positional: []Value{integerValue(arg)}})
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if result.Holds != want || (err != nil && !violated) {
				t.Errorf("test::Bounding(%d) checked: holds = %v, %v; want %v", arg, result.Holds, err, want)
			}
		}
		for expr, want := range map[string]string{"test::Bounding(2)": "false", "test::Bounding(3)": "true"} {
			if got := FormatValue(mustEvalIn(t, ctx, idx.DocumentRoot("<test>"), expr)); got != want {
				t.Errorf("%s = %s, want %s", expr, got, want)
			}
		}
	})

	t.Run("a usage nested in a constraint binds its own inputs from the constraint's", func(t *testing.T) {
		chained := `package test {
			private import ScalarValues::*;
			calc def Scaled {
				attribute tol : Integer default = 1;
				return r : Integer = tol * 10;
			}
			calc def Next { in n : Integer; return r : Integer = n + 1; }
			constraint def Below { in v : Integer; attribute lim : Integer default = 35; v < lim }
			constraint def Chained {
				in x : Integer;
				calc c : Scaled { attribute :>> tol = x; }
				calc inner : Next { in n = c.r; }
				inner.r < 35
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
				inner.r < 35
			}
			part def Holder {
				attribute low : Integer default = 3;
				attribute high : Integer default = 40;
				constraint chained : Chained { in x = low; }
				constraint chainedOver : Chained { in x = high; }
				constraint below : ChainedBelow { in x = low; }
				constraint belowOver : ChainedBelow { in x = high; }
				constraint passing : Passing { in x = low; }
				constraint passingOver : Passing { in x = high; }
			}
			part holder : Holder;
		}`
		ctx, idx := libraryShapeContext(t, chained)
		for name, want := range map[string]bool{
			"test::Holder::chained": true, "test::Holder::chainedOver": false,
			"test::Holder::below": true, "test::Holder::belowOver": false,
			"test::Holder::passing": true, "test::Holder::passingOver": false,
		} {
			sym := lookupOne(t, idx, name)
			holds, err := ctx.EvaluateConstraint(sym, sym.OwnerScope)
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if holds != want || (err != nil) == want || want == violated {
				t.Errorf("%s holds = %v, %v; want %v", name, holds, err, want)
			}
		}
		for _, name := range []string{"test::Chained", "test::ChainedBelow", "test::Passing"} {
			def := lookupOne(t, idx, name)
			for arg, want := range map[int64]bool{3: true, 40: false} {
				result, err := ctx.CheckConstraintWith(def, def.OwnerScope, nil, CheckArgs{Positional: []Value{integerValue(arg)}})
				violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
				if result.Holds != want || (err != nil && !violated) {
					t.Errorf("%s(%d) checked: holds = %v, %v; want %v", name, arg, result.Holds, err, want)
				}
			}
		}
	})

	t.Run("a constraint nested in a required constraint reads the usage's redefinition", func(t *testing.T) {
		required := `package test {
			private import ScalarValues::*;
			constraint def Limited {
				attribute lim : Integer default = 60;
				constraint child { in v : Integer; v < lim }
				child(50)
			}
			requirement tight { require constraint c : Limited { attribute :>> lim = 10; } }
			requirement loose { require constraint c : Limited; }
			constraint def NestedCalc {
				in v : Integer;
				calc s { return r : Integer = v + 1; }
				s() < 100
			}
		}`
		ctx, idx := libraryShapeContext(t, required)
		for name, want := range map[string]bool{"test::tight": false, "test::loose": true} {
			sym := lookupOne(t, idx, name)
			holds, err := ctx.EvaluateRequirement(sym, sym.OwnerScope)
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if holds != want || (err != nil && !violated) {
				t.Errorf("%s holds = %v, %v; want %v", name, holds, err, want)
			}
		}
		def := lookupOne(t, idx, "test::NestedCalc")
		for arg, want := range map[int64]bool{50: true, 100: false} {
			result, err := ctx.CheckConstraintWith(def, def.OwnerScope, nil, CheckArgs{Positional: []Value{integerValue(arg)}})
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if result.Holds != want || (err != nil && !violated) {
				t.Errorf("NestedCalc(%d) checked: holds = %v, %v; want %v", arg, result.Holds, err, want)
			}
		}
	})
	t.Run("a constraint nested in a constraint reads its host's inputs when the host is checked", func(t *testing.T) {
		nested := `package test {
			private import ScalarValues::*;
			constraint def Stepped {
				in v : Integer;
				constraint s { v < 60 }
				s()
			}
			constraint def Local {
				in v : Integer;
				attribute lim : Integer = 60;
				constraint s { v < lim }
				s()
			}
			constraint low : Stepped { in :>> v = 5; }
			constraint high : Stepped { in :>> v = 500; }
		}`
		ctx, idx := libraryShapeContext(t, nested)
		for name, want := range map[string]bool{"test::low": true, "test::high": false} {
			sym := lookupOne(t, idx, name)
			holds, err := ctx.EvaluateConstraint(sym, sym.OwnerScope)
			violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
			if holds != want || (err != nil) == want || want == violated {
				t.Errorf("%s holds = %v, %v; want %v", name, holds, err, want)
			}
		}
		for _, name := range []string{"test::Stepped", "test::Local"} {
			def := lookupOne(t, idx, name)
			for arg, want := range map[int64]bool{50: true, 70: false} {
				result, err := ctx.CheckConstraintWith(def, def.OwnerScope, nil, CheckArgs{Positional: []Value{integerValue(arg)}})
				violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
				if result.Holds != want || (err != nil && !violated) {
					t.Errorf("%s(%d) checked: holds = %v, %v; want %v", name, arg, result.Holds, err, want)
				}
			}
		}
	})

	t.Run("a body a nested calc inherits reads the specializing constraint's values when it is checked", func(t *testing.T) {
		inherited := `package test {
			private import ScalarValues::*;
			constraint def Base {
				in v : Integer;
				attribute lim : Integer default = 60;
				constraint sib { v < 60 }
				constraint inner { in ok : Boolean = sib(); ok }
				calc s { return r : Integer = lim - v; }
			}
			constraint def Stricter :> Base {
				attribute :>> lim = 10;
				calc t :> s;
				t() > 0
			}
			constraint def Sibling :> Base {
				constraint inner2 :> inner;
				inner2()
			}
		}`
		ctx, idx := libraryShapeContext(t, inherited)
		for name, wants := range map[string]map[int64]bool{
			"test::Stricter": {5: true, 50: false},
			"test::Sibling":  {50: true, 100: false},
		} {
			def := lookupOne(t, idx, name)
			for arg, want := range wants {
				result, err := ctx.CheckConstraintWith(def, def.OwnerScope, nil, CheckArgs{Positional: []Value{integerValue(arg)}})
				violated := err != nil && strings.Contains(err.Error(), "evaluated to false")
				if result.Holds != want || (err != nil && !violated) {
					t.Errorf("%s(%d) checked: holds = %v, %v; want %v", name, arg, result.Holds, err, want)
				}
			}
		}
	})

	t.Run("a name the case declares nothing under is an unknown output", func(t *testing.T) {
		_, err := evalIn(t, ctx, root, "test::checkThree.nope")
		if !errors.Is(err, errUnknownOutput) || !strings.Contains(err.Error(), "verdict") {
			t.Fatalf("checkThree.nope: error = %v, want errUnknownOutput naming verdict", err)
		}
	})
}
