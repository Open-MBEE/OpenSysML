package runtime

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestConstructorExpressionIsAValue: `new T(…)` evaluates to the object of T
// its arguments bind, and its arity is checked as a send's is.
func TestConstructorExpressionIsAValue(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	item def Foo { attribute v : Real; attribute w : Real; }
	attribute made : Real = new Foo(2.0, 3.0).w;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for expr, want := range map[string]string{
		"new Foo(2.0).v":          "2.0",
		"new Foo(w = 3.0).w":      "3.0",
		"new Foo(2.0, 3.0).v + 1": "3.0",
		"made":                    "3.0",
	} {
		got, err := evalIn(t, ctx, scope, expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if FormatValue(got) != want {
			t.Errorf("%s = %s, want %s", expr, FormatValue(got), want)
		}
	}
	for expr, want := range map[string]string{
		"new Foo(1.0, 2.0, 3.0)":    "new Foo: self of Foo is answered by the runtime itself; a constructor cannot bind it",
		"new Missing(1.0)":          "new Missing: unresolved reference: Missing",
		"new Foo(v = 1.0, v = 2.0)": "new Foo: v is bound twice",
	} {
		_, err := evalIn(t, ctx, scope, expr)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want an error containing %q", expr, err, want)
		}
	}
}

// A data value is its own `self` (Base.kerml DataValue::self): `new T(v)` of a data
// type declaring no feature is v, which must be a T, and takes no argument past it.
func TestConstructorOfDataTypeBindsSelf(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	enum def Kinds { K1; K2; }
	attribute def Size :> Integer;
	attribute def Pair { attribute a : Integer; attribute b : Integer; }
	item def Box { attribute w : Integer; }
	attribute s : Size default new Size(4);
	attribute one : Integer[0..*] = (4);
	attribute two : Integer[0..*] = (4, 5);
	attribute none : Integer[0..1];
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for expr, want := range map[string]string{
		"new Size(4)":                       "4",
		"new Size(4) + 1":                   "5",
		"new Size(self = 4)":                "4",
		"s":                                 "4",
		"new Kinds(Kinds::K1) == Kinds::K1": "true",
		"new Size(one)":                     "4",
		"new Pair(1, 2).b":                  "2",
	} {
		got, err := evalIn(t, ctx, scope, expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if FormatValue(got) != want {
			t.Errorf("%s = %s, want %s", expr, FormatValue(got), want)
		}
	}
	for expr, want := range map[string]string{
		"new Size(4, 5)":              "new Size: new Size takes 1 argument(s), found 2",
		`new Size("x")`:               "new Size: self: ",
		"new Pair(1, 2, 3, 4)":        "new Pair: new Pair takes 3 argument(s), found 4",
		"new Pair(1, 2, new Pair(3))": "new Pair: self is the whole value, bound together with a feature of it",
		"new Box(1, 2)":               "new Box: self of Box is answered by the runtime itself; a constructor cannot bind it",
		"new Size(two)":               "new Size: self: multiplicity violation",
		"new Size(none)":              "new Size: self: multiplicity violation",
		"new Size(null)":              "new Size: self: multiplicity violation",
		"new Box(self = 2)":           "new Box: self of Box is answered by the runtime itself; a constructor cannot bind it",
	} {
		_, err := evalIn(t, ctx, scope, expr)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want an error containing %q", expr, err, want)
		}
	}
	// A refused argument leaves no object behind.
	before := len(ctx.instances)
	if _, err := evalIn(t, ctx, scope, "new Size(new Box(1))"); err == nil || !strings.Contains(err.Error(), "new Size: self: ") {
		t.Errorf("new Size(new Box(1)) = %v, want a refusal of self", err)
	}
	if got := len(ctx.instances); got != before {
		t.Errorf("a refused new Size(new Box(1)) left %d object(s)", got-before)
	}
}

// `send new Size(4)` of a data type sends the value its argument binds as `self`,
// typed by the data type, where an accept of that type takes it.
func TestSendNewOfDataTypeSendsTheValue(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package P {
		private import ScalarValues::*;
		attribute def Size :> Integer;
		action pipeline {
			attribute got : Integer = 0;
			first start;
			action sender { send new Size(4) to reader; }
			action reader accept s : Size { assign got := s; }
			done;
			succession first start then sender;
			succession first sender then reader;
			succession first reader then done;
		}
	}`))
	root := idx.DocumentRoot("<test>")
	sym := findSymbolByName(root, "pipeline", ast.DefAction)
	if sym == nil {
		t.Fatal("action pipeline not found")
	}
	outputs, err := ctx.ExecuteAction(sym)
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}
	assertIntOutput(t, outputs, "got", 4)
}

// An expression feature holds a constructor position the run time binds no value to:
// the features after it are bound by label.
func TestConstructorPastAnExpressionFeature(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	item def Frame { attribute x : Integer; calc doubled { x * 2 } attribute y : Integer; }
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	if got, err := evalIn(t, ctx, scope, "new Frame(x = 1, y = 3).y"); err != nil || FormatValue(got) != "3" {
		t.Errorf("new Frame(x = 1, y = 3).y = %v, %v; want 3", FormatValue(got), err)
	}
	const want = "new Frame: doubled of Frame is an expression the object evaluates; a constructor cannot bind a value to it"
	for _, expr := range []string{"new Frame(1, 2, 3)", "new Frame(x = 1, doubled = 2)"} {
		if _, err := evalIn(t, ctx, scope, expr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want an error containing %q", expr, err, want)
		}
	}
}

// An invocation's arguments bind what the invoked type holds: a calc declared before
// them takes no position, where it does in a constructor.
func TestSendInvocationArgumentsPassAnExpressionFeature(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package P {
		private import ScalarValues::*;
		action def Shut { calc c { 1 } in attribute code : Integer; in attribute more : Integer; }
		action pipeline {
			attribute got : Integer = 0;
			first start;
			action sender { send Shut(7, 8) to reader; }
			action reader accept n : Shut;
			action recorder { assign got := n.code; }
			done;
			succession first start then sender;
			succession first sender then reader;
			succession first reader then recorder;
			succession first recorder then done;
		}
	}`))
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "pipeline", ast.DefAction)
	if sym == nil {
		t.Fatal("action pipeline not found")
	}
	outputs, err := ctx.ExecuteAction(sym)
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}
	assertIntOutput(t, outputs, "got", 7)
}

// A constructor argument refused after an earlier one was held leaves nothing: the hold's
// journal, still open to the store, finds the object it was made for already removed.
func TestConstructorRefusedAfterAHeldArgumentIsATypedError(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	part def A { attribute v : Integer; }
	part def W { part a : A; attribute n : Integer[1]; attribute r : Real; }
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	before := len(ctx.instances)
	_, err := evalIn(t, ctx, scope, "new W(new A(1), (1, 2), 1.0)")
	const want = "new W: feature value W.n: multiplicity violation: 2 value(s) bound to a feature with multiplicity upper bound 1"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want an error containing %q", err, want)
	}
	if len(ctx.instances) != before || len(ctx.created) != before {
		t.Errorf("the refused construction left objects behind: %d instances, %d created, want %d", len(ctx.instances), len(ctx.created), before)
	}
	if got, err := evalIn(t, ctx, scope, "new W(new A(1), 2, 1.0).n"); err != nil || FormatValue(got) != "2" {
		t.Errorf("new W(new A(1), 2, 1.0).n = %s, %v, want 2", FormatValue(got), err)
	}
}

// An array is a value of a union naming Array (KerML 1.1 §7.3.2.7, §8.4.3), so a feature
// the union types holds it however it is written; a union naming no array type refuses it.
func TestStructuredValueIsWrittenToAUnionNamingItsType(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	private import Collections::*;
	attribute def AS unions Array, String;
	attribute def Wide unions Integer, AS;
	attribute def NS unions Integer, String;
	attribute def Both unions Array, String intersects NS;
	part def HA { attribute v : AS; }
	part def HAM { attribute v : AS[*]; }
	part def HW { attribute v : Wide; }
	part def HN { attribute v : NS; }
	part def HB { attribute v : Both; }
	part def PD { attribute w : AS = arr; }
	attribute def A3 :> Array { :>> dimensions = 3; }
	attribute def A22 :> Array { :>> dimensions = (2, 2); }
	attribute def Tag;
	attribute def I3 intersects A3, Array;
	attribute def I22 intersects A22, Array;
	attribute def IT intersects A22, Tag;
	part def H3 { attribute v : I3; }
	part def H22 { attribute v : I22; }
	part def HT { attribute v : IT; }
	attribute arr : Array { :>> elements = (1, 2, 3, 4); :>> dimensions = (2, 2); }
	attribute flag : Boolean = true;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	const array = "Array(2, 2)[1, 2, 3, 4]"
	for _, c := range []struct{ expr, want string }{
		{`new HA(arr).v`, array},
		{`new HA(arr as Array).v`, array},
		{`new HA(if flag ? arr else "s").v`, array},
		{`new HAM((arr, "s")).v`, "[" + array + `, "s"]`},
		{`new HW(arr).v`, array},
		{`new PD().w`, array},
		{`new HA("s").v`, `"s"`},
		{`new H22(arr).v`, array},
	} {
		if got, err := evalIn(t, ctx, scope, c.expr); err != nil || FormatValue(got) != c.want {
			t.Errorf("%s = %s, %v, want %s", c.expr, FormatValue(got), err, c.want)
		}
	}
	// An intersection takes only an array every type it intersects takes, shape included.
	for _, c := range []struct{ expr, typ string }{
		{`new HN(arr)`, "NS"}, {`new HB(arr)`, "Both"}, {`new H3(arr)`, "A3: it declares dimensions = 3"}, {`new HT(arr)`, "IT"},
	} {
		want := "type mismatch: cannot write " + array + " (array) to a feature typed by " + c.typ
		if _, err := evalIn(t, ctx, scope, c.expr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error containing %q", c.expr, err, want)
		}
	}
}

// A value of an intersection is a value of every type it intersects (KerML 1.1 §8.4.3), so a
// feature typed by one of them, or by a union specializing one, holds it; a value of only
// one intersected type is no value of the intersection.
func TestIntersectionValueIsWrittenToAnIntersectedType(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	part def A; part def B; part def C; part def AB :> A, B;
	part def I intersects A, B;
	part def U :> A unions I, C;
	part def HU { part n : U; } part def HA { part n : A; } part def HI { part n : I; }
	part def PE { part e : A = i; }
	part i : I = new I(); part a : A = new A(); part ab : A = new AB();
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, expr := range []string{
		`new HU(new I()).n istype I`, `new HU(i).n istype I`, `new HA(new I()).n istype I`,
		`new PE().e istype I`, `new HI(ab).n istype AB`, `i istype A`, `(i as A) istype I`,
	} {
		if got, err := evalIn(t, ctx, scope, expr); err != nil || FormatValue(got) != "true" {
			t.Errorf("%s = %s, %v, want true", expr, FormatValue(got), err)
		}
	}
	if got, err := evalIn(t, ctx, scope, `a istype I`); err != nil || FormatValue(got) != "false" {
		t.Errorf("a istype I = %s, %v, want false", FormatValue(got), err)
	}
	for _, expr := range []string{`new HI(new A())`, `new HI(a)`} {
		const want = "an object of A, to a feature typed by I"
		if _, err := evalIn(t, ctx, scope, expr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error containing %q", expr, err, want)
		}
	}
}

// A union keeps its members (KerML 1.1 §8.4.3) when it specializes the union naming it, which
// restates what the unions already say, and whatever base its kind implies.
func TestUnionKeepsItsMembersUnderItsSupertypes(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	part def Sedan; part def SUV; part def Boat;
	part def Vehicle unions Car, Boat;
	part def Car :> Vehicle unions Sedan, SUV;
	part def Garage { part v : Vehicle; } part def CarPark { part c : Car; }
	private import ScalarValues::*;
	attribute def SA unions Sedan, String; attribute def D1; part def CU unions D1, Sedan;
	part def HSA { attribute v : SA; }
	part def PW { part w : Car = s; part g : Vehicle = s; }
	part s : Sedan = new Sedan();
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, c := range []struct{ expr, want string }{
		{`new Sedan() @ Car`, "true"}, {`new Sedan() @ Vehicle`, "true"},
		{`new Sedan() istype Car`, "true"}, {`new Sedan() istype Vehicle`, "true"},
		{`(new Sedan() as Car) istype Sedan`, "true"}, {`(new Sedan() as Vehicle) istype Sedan`, "true"},
		{`new CarPark(new Sedan()).c istype Sedan`, "true"}, {`new Garage(new Sedan()).v istype Sedan`, "true"},
		{`new CarPark(s).c istype Sedan`, "true"}, {`new PW().w istype Sedan`, "true"},
		{`new PW().g istype Sedan`, "true"}, {`new Garage(new Boat()).v istype Boat`, "true"},
		{`new Boat() @ Car`, "false"}, {`new Boat() as Car`, "[]"},
		// The base a union's kind implies is not asked of a member.
		{`new Sedan() @ SA`, "true"}, {`(new Sedan() as SA) istype Sedan`, "true"},
		{`new HSA(new Sedan()).v istype Sedan`, "true"}, {`new HSA("s").v`, `"s"`},
		{`new D1() @ CU`, "true"}, {`new Boat() @ SA`, "false"}, {`3 @ CU`, "false"},
		// Nor does it make a member of another kind a value of that base (KerML 1.1 §8.4.4.2).
		{`(new Sedan() as SA) istype Base::DataValue`, "false"}, {`(new Sedan() as SA) @ Base::DataValue`, "false"},
		{`new HSA(new Sedan()).v istype Base::DataValue`, "false"}, {`(new Sedan() as SA) as Base::DataValue`, "[]"},
		{`new HSA("s").v istype Base::DataValue`, "true"}, {`("s" as SA) @ Base::DataValue`, "true"},
	} {
		if got, err := evalIn(t, ctx, scope, c.expr); err != nil || FormatValue(got) != c.want {
			t.Errorf("%s = %s, %v, want %s", c.expr, FormatValue(got), err, c.want)
		}
	}
	const want = "an object of Boat, to a feature typed by Car"
	if _, err := evalIn(t, ctx, scope, `new CarPark(new Boat())`); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("new CarPark(new Boat()): got %v, want an error containing %q", err, want)
	}
}

// A scalar is a value of an intersection when each intersected type holds it (KerML 1.1
// §8.4.3), so a feature the intersection types takes it by constructor and by feature value.
func TestScalarIsWrittenToAnIntersectionOfScalarSubtypes(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	attribute def MyInt :> Integer;
	attribute def MyReal :> Real;
	attribute def IR :> MyInt, MyReal;
	attribute def Inter intersects MyInt, MyReal;
	attribute def Nested intersects Inter, Real;
	attribute def IS intersects MyInt, String;
	part def HI { attribute n : Inter; }
	part def HNested { attribute n : Nested; }
	part def HS { attribute n : IS; }
	part def PW { attribute w : Inter = ir; }
	attribute ir : IR = 3;
	attribute rr : Real = 2.5;
	attribute def UI unions Inter, String;
	attribute def NoInt differences Real, Integer;
	attribute def XI :> NoInt intersects MyInt, MyReal;
	attribute def XU :> NoInt unions MyInt, MyReal;
	attribute def RI :> Real intersects MyInt, MyReal;
	attribute def RU :> Real unions MyInt, MyReal;
	part def HUI { attribute n : UI; }
	part def PWU { attribute w : UI = ir; }
	part def HXI { attribute n : XI; }
	part def HXU { attribute n : XU; }
	part def HRI { attribute n : RI; }
	part def HRU { attribute n : RU; }
	attribute it : Inter = ir;
	attribute mi : MyInt = 3;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, expr := range []string{
		`new HI(ir).n`, `new PW().w`, `new HNested(ir).n`,
		// A union holds the scalar an intersection it names holds.
		`new HUI(ir).n`, `new HUI(it).n`, `new PWU().w`, `new HRI(ir).n`, `new HRU(mi).n`,
	} {
		if got, err := evalIn(t, ctx, scope, expr); err != nil || FormatValue(got) != "3" {
			t.Errorf("%s = %s, %v, want 3", expr, FormatValue(got), err)
		}
	}
	// A cast shares the reading: a bare 3 is undecided for Inter as for each type it intersects.
	const undecided = "whether 3 (an Integer) is a value of Inter is not stated by the value"
	for _, c := range []struct{ expr, want string }{
		{`3 istype Inter`, "false"}, {`3 @ Inter`, "false"}, {`3 hastype Inter`, "false"}, {`2.5 as Inter`, "[]"},
		{`new HUI("s").n`, `"s"`},
		// A composed type is one of every type it specializes, and NoInt holds no Integer.
		{`3 as XI`, "[]"}, {`3 as XU`, "[]"},
	} {
		if got, err := evalIn(t, ctx, scope, c.expr); err != nil || FormatValue(got) != c.want {
			t.Errorf("%s = %s, %v, want %s", c.expr, FormatValue(got), err, c.want)
		}
	}
	for _, c := range []struct{ expr, want string }{
		{`new HS(ir)`, "cannot write 3 (an Integer) to a feature typed by IS"},
		{`new HI(rr)`, "to a feature typed by Inter"},
		{`new HXI(ir)`, "cannot write 3 (an Integer) to a feature typed by XI"},
		{`new HXU(mi)`, "cannot write 3 (an Integer) to a feature typed by XU"},
		{`3 as RI`, "whether 3 (an Integer) is a value of RI is not stated by the value"},
		{`3 as RU`, "whether 3 (an Integer) is a value of RU is not stated by the value"},
		{`3 as Inter`, undecided},
		{`(3, 2.5, "s") as Inter`, undecided},
	} {
		if _, err := evalIn(t, ctx, scope, c.expr); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error containing %q", c.expr, err, c.want)
		}
	}
}

// Types that intersect and subtract one another through a cycle are read once each.
func TestMutuallyComposedTypesClassifyWithoutRecurring(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	part def A intersects V, D; part def B unions A, C; part def C differences D, V;
	part def D intersects C, V differences A, C; part def V :> B;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, expr := range []string{`new V() @ A`, `new V() @ B`, `new V() @ C`, `new V() @ D`} {
		if got, err := evalIn(t, ctx, scope, expr); err != nil || FormatValue(got) != "false" {
			t.Errorf("%s = %s, %v, want false", expr, FormatValue(got), err)
		}
	}
}

// A type specializing an intersection holds only what the intersection holds (KerML 1.1 §8.4.3).
func TestScalarIsRefusedByASubtypeOfAnIntersectionRefusingIt(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	attribute def MyInt :> Integer; attribute def MyReal :> Real;
	attribute def Inter intersects MyInt, MyReal; attribute def SubInter :> Inter;
	part def HI { attribute n : Inter; } part def HSub { attribute n : SubInter; }
	attribute mr : MyReal = 2.5;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, c := range []struct{ expr, typ string }{{`new HSub(mr)`, "SubInter"}, {`new HI(mr)`, "Inter"}} {
		want := "cannot write 2.5 (a Real) to a feature typed by " + c.typ
		if _, err := evalIn(t, ctx, scope, c.expr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error containing %q", c.expr, err, want)
		}
	}
	if got, err := evalIn(t, ctx, scope, `2.5 @ SubInter`); err != nil || FormatValue(got) != "false" {
		t.Errorf("2.5 @ SubInter = %s, %v, want false", FormatValue(got), err)
	}
}

// A difference holds a scalar its first type holds and the composed type it subtracts does not
// hold exactly (KerML 1.1 §7.3.2.7): the subtracted type's open verdict does not leave it open.
func TestScalarIsHeldByADifferenceSubtractingATypeRefusingIt(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	attribute def MyInt :> Integer; attribute def MyReal :> Real;
	attribute def Inter intersects MyInt, MyReal; attribute def SubInter :> Inter;
	attribute def DRInter differences Real, Inter; attribute def DRSub differences Real, SubInter;
	attribute r : DRInter = 3;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for _, c := range []struct{ expr, want string }{
		{`3 @ DRInter`, "true"}, {`3 as DRInter`, "3"}, {`2.5 @ DRInter`, "true"}, {`r`, "3"},
		{`3 @ DRSub`, "true"}, {`3 as DRSub`, "3"}, {`3 @ Inter`, "false"},
	} {
		if got, err := evalIn(t, ctx, scope, c.expr); err != nil || FormatValue(got) != c.want {
			t.Errorf("%s = %s, %v, want %s", c.expr, FormatValue(got), err, c.want)
		}
	}
}
