package runtime

import (
	"errors"
	"strings"
	"testing"
)

// A chain end of a namespace-owned binding whose last feature states no value takes the
// class's value: no object of its own is made for it, composite or referential.
func TestRuntimeRobustnessNamespaceBindingChainEndTakesClassValue(t *testing.T) {
	const conflict = `package test {
		part def Inner;
		part def Outer;
		part def SpecialOuter :> Outer { part inner : Inner; }
		part def Holder { PART outer : Outer; }
		part holder : Holder[1];
		part special : SpecialOuter[1];
		bind holder.outer = special;
		requirement def OnOuter { subject o : Outer; }
		requirement def OnInner { subject i : Inner; }
		requirement onOuter : OnOuter;
		requirement onInner : OnInner;
		satisfy onOuter by special;
		satisfy onInner by special.inner;
	}`
	const value = `package test {
		private import ScalarValues::Real;
		part def Box { attribute x : Real; }
		part def SpecialBox :> Box { attribute :>> x = 1.0; }
		part def Holder { PART box : Box; }
		part holder : Holder[1];
		part special : SpecialBox[1];
		bind holder.box = special;
		requirement def XIsOne { subject b : Box; require constraint { b.x == 1.0 } }
		requirement xIsOne : XIsOne;
		satisfy xIsOne by holder.box;
	}`
	for _, kind := range []string{"part", "ref part"} {
		name := strings.ReplaceAll(kind, " ", "_")
		t.Run("satisfactions_hold_"+name, func(t *testing.T) {
			for _, model := range []string{conflict, value} {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, strings.Replace(model, "PART", kind, 1)))
				assertions := ctx.SatisfyAssertionsIn(idx.DocumentRoot("<test>"))
				if len(assertions) == 0 {
					t.Fatal("no satisfy assertions")
				}
				for _, a := range assertions {
					if ok, err := ctx.EvaluateSatisfaction(a); err != nil || !ok {
						t.Errorf("%s = %v, %v, want it to hold", a.Text(), ok, err)
					}
				}
			}
		})
		for _, order := range [][]string{
			{"special.inner", "holder.outer.inner", "holder.outer === special", "holder.outer.inner === special.inner"},
			{"holder.outer.inner === special.inner", "holder.outer === special", "special.inner"},
			{"holder", "special", "holder.outer === special", "holder.outer.inner === special.inner"},
		} {
			t.Run("one_object_"+name+"_"+strings.ReplaceAll(order[0], " ", "_"), func(t *testing.T) {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, strings.Replace(conflict, "PART", kind, 1)))
				scope := oneSymbol(t, idx, "test").Scope
				for _, src := range order {
					val, err := evalIn(t, ctx, scope, src)
					if err != nil {
						t.Fatalf("%s: %v", src, err)
					}
					if strings.Contains(src, "===") && !(val.isBool() && val.Const.Bool) {
						t.Errorf("%s = %v, want true", src, val)
					}
				}
			})
		}
		t.Run("value_"+name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, strings.Replace(value, "PART", kind, 1)))
			val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, "holder.box.x == 1.0")
			if err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("holder.box.x == 1.0 = %v, %v, want true", val, err)
			}
		})
	}
	// A chain end whose value the model states carries it into the class.
	t.Run("stated_end", func(t *testing.T) {
		stated := strings.Replace(conflict, "PART outer : Outer;", "ref part outer : Outer = other;", 1)
		stated = strings.Replace(stated, "part holder", "part other : Outer[1];\n\t\t\tpart holder", 1)
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, stated))
		scope := oneSymbol(t, idx, "test").Scope
		for _, src := range []string{"special === other", "holder.outer === other"} {
			if val, err := evalIn(t, ctx, scope, src); err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("%s = %v, %v, want true", src, val, err)
			}
		}
	})
	// An optional last feature takes the class's value as a required one does.
	t.Run("optional_end", func(t *testing.T) {
		optional := strings.Replace(conflict, "PART outer : Outer;", "part outer : Outer[0..1];", 1)
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, optional))
		scope := oneSymbol(t, idx, "test").Scope
		for _, src := range []string{"special === holder.outer", "holder.outer.inner === special.inner"} {
			if val, err := evalIn(t, ctx, scope, src); err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("%s = %v, %v, want true", src, val, err)
			}
		}
	})
	// A required last feature bound with an optional part: the class's object is the one it requires.
	t.Run("required_end_optional_member", func(t *testing.T) {
		for _, kind := range []string{"part", "ref part"} {
			for _, bind := range []string{"bind holder.outer = twin;", "bind twin = holder.outer;"} {
				src := `package test {
					part def Outer;
					part def Holder { ` + kind + ` outer : Outer[1]; }
					part holder : Holder[1];
					part twin : Outer[0..1];
					` + bind + `
				}`
				for _, first := range []string{"holder.outer === twin", "twin === holder.outer"} {
					idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
					if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, first); err != nil || !val.isBool() || !val.Const.Bool {
						t.Errorf("%s, %s: %s = %v, %v, want true", kind, bind, first, val, err)
					}
				}
			}
		}
	})
	// A chain led by a valued reference reaches the object the reference names: its last
	// feature holds the class's value however the object is read.
	t.Run("valued_reference_head", func(t *testing.T) {
		for _, kind := range []string{"part", "ref part"} {
			src := `package test {
				part def Outer;
				part def SpecialOuter :> Outer;
				part def Holder { ` + kind + ` outer : Outer[1]; }
				part holder : Holder[1];
				ref part h : Holder = holder;
				part special : SpecialOuter[1];
				bind h.outer = special;
			}`
			for _, order := range [][]string{
				{"h.outer === special", "holder.outer === special"},
				{"holder.outer === special", "h.outer === special"},
				{"special === h.outer", "special === holder.outer"},
			} {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
				for _, expr := range order {
					if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
						t.Errorf("%s, %s first: %s = %v, %v, want true", kind, order[0], expr, val, err)
					}
				}
			}
		}
	})

	// A valued attribute's value is the class's: the unstated last feature holds it.
	t.Run("scalar_member", func(t *testing.T) {
		src := `package test {
			private import ScalarValues::Real;
			part def Holder { attribute x : Real; }
			part holder : Holder[1];
			attribute v : Real = 1.0;
			bind holder.x = v;
		}`
		for _, order := range [][]string{{"holder.x == 1.0", "v == 1.0"}, {"v == 1.0", "holder.x == 1.0"}} {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			for _, expr := range order {
				if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
					t.Errorf("%s first: %s = %v, %v, want true", order[0], expr, val, err)
				}
			}
		}
	})
	// A reference whose value fails names no object: a feature of that name on another object
	// reads as it would without the binding.
	t.Run("failing_reference_head", func(t *testing.T) {
		src := `package test {
			part def Outer;
			part def Holder { ref part outer : Outer[0..1]; }
			part a : Holder[1];
			part b : Holder[1];
			ref part h : Holder[1] = (a, b);
			part special : Outer[1];
			bind h.outer = special;
		}`
		exprs := []string{"a.outer == null"}
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		for _, expr := range exprs {
			if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("%s = %v, %v, want true", expr, val, err)
			}
		}
	})
	// Each valued attribute keeps the value it states: resolving the binding changes neither's type.
	t.Run("scalar_members_keep_their_values", func(t *testing.T) {
		src := `package test {
			private import ScalarValues::*;
			attribute a : Integer = 1;
			attribute b : Real = 1.0;
			bind a = b;
		}`
		exprs := []string{"a == b", "a hastype Integer", "not (b hastype Integer)"}
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		for _, expr := range exprs {
			if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("%s = %v, %v, want true", expr, val, err)
			}
		}
	})
	// A last feature whose upper bound the model leaves unknown still takes the value supplied.
	t.Run("unknown_upper_bound", func(t *testing.T) {
		src := `package test {
			private import ScalarValues::*;
			part def Outer;
			attribute n : Integer;
			part def Holder { part outer : Outer[1..n]; }
			part holder : Holder[1];
			part special : Outer[1];
			bind holder.outer = special;
		}`
		exprs := []string{"holder.outer === special"}
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		for _, expr := range exprs {
			if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
				t.Errorf("%s = %v, %v, want true", expr, val, err)
			}
		}
	})
	// A last feature with a lower bound of * rejects the finite value supplied, as it does unbound.
	t.Run("infinite_lower_bound", func(t *testing.T) {
		src := `package test {
			part def Outer;
			part def Holder { part outer : Outer[*..*]; }
			part holder : Holder[1];
			part special : Outer[1];
			bind holder.outer = special;
		}`
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		if _, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, "holder.outer === special"); !errors.Is(err, errInfiniteLowerBound) {
			t.Errorf("holder.outer === special: %v, want errInfiniteLowerBound", err)
		}
	})
	// Valued members stating one value as an Integer and as a Real give an Integer chain end
	// the Integer, in whichever order the bindings are written.
	for name, binds := range map[string]string{
		"chain_first":  "bind holder.x = b; bind a = b;",
		"chain_last":   "bind b = a; bind holder.x = b;",
		"integer_led":  "bind a = b; bind holder.x = b;",
		"chain_to_int": "bind b = a; bind holder.x = a;",
	} {
		t.Run("merged_scalar_types_"+name, func(t *testing.T) {
			src := `package test {
				private import ScalarValues::*;
				part def Holder { attribute x : Integer; }
				part holder : Holder[1];
				attribute a : Integer = 1;
				attribute b : Real = 1.0;
				` + binds + `
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			for _, expr := range []string{"holder.x == 1", "holder.x hastype Integer", "a hastype Integer", "not (b hastype Integer)"} {
				if val, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
					t.Errorf("%s = %v, %v, want true", expr, val, err)
				}
			}
		})
	}
	// The Real inherits the exact class value even when binary64 rounds it.
	// A separately computed Real at the adjacent integer still conflicts.
	for name, binds := range map[string]string{
		"chain_last":  "bind r = q; bind q = i; bind holder.x = r;",
		"chain_first": "bind holder.x = r; bind r = q; bind q = i;",
	} {
		t.Run("merged_scalar_rounded_"+name, func(t *testing.T) {
			src := `package test {
				private import ScalarValues::*;
				part def Holder { attribute x : Integer; }
				part holder : Holder[1];
				attribute q : Rational = 18014398509481986/2;
				attribute i : Integer = 9007199254740993;
				attribute r : Real;
				` + binds + `
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			scope := oneSymbol(t, idx, "test").Scope
			for _, expr := range []string{"holder.x == 9007199254740993", "holder.x hastype Integer", "r == q", "r == i", "r != 9007199254740992"} {
				if val, err := evalIn(t, ctx, scope, expr); err != nil || !val.isBool() || !val.Const.Bool {
					t.Errorf("%s = %v, %v, want true", expr, val, err)
				}
			}

			src = strings.Replace(src, "r : Real;", "r : Real = (1.0 ** 0.5) * 9007199254740992;", 1)
			idx, _, ctx = buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			if _, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, "holder.x"); !errors.Is(err, errBindingConflict) {
				t.Errorf("holder.x: %v, want errBindingConflict", err)
			}
		})
	}
	// A value of required objects too many for the end is refused by its count, never enumerated.
	t.Run("required_objects_over_upper_bound", func(t *testing.T) {
		src := `package test {
			part def Outer;
			part def Holder { part outer : Outer[1]; }
			part holder : Holder[1];
			part big : Outer[2000000000];
			bind holder.outer = big;
		}`
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		if _, err := evalIn(t, ctx, oneSymbol(t, idx, "test").Scope, "holder.outer"); !errors.Is(err, errBindingConflict) {
			t.Errorf("holder.outer: %v, want errBindingConflict", err)
		}
	})
}
