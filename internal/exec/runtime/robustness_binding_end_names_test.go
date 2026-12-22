package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// TestRuntimeRobustnessBindingEndNames covers how a name at a binding end of a
// performed action resolves: parameter before performer feature, never a cycle.
func TestRuntimeRobustnessBindingEndNames(t *testing.T) {
	t.Run("parameter_masks_the_performers_feature", testBindingEndParameterMasksFeature)
	t.Run("pin_valued_by_itself_reads_what_it_masks", testBindingEndPinReadsWhatItMasks)
	t.Run("initial_pin_value_reads_what_it_masks", testBindingEndInitialPinReadsWhatItMasks)
	t.Run("inherited_pin_initializer_keeps_enclosing_feature_identity", testBindingEndInheritedPinInitializer)
	t.Run("name_resolving_to_nothing_is_refused", testBindingEndUnresolvedName)
	t.Run("required_pin_given_none_is_refused", testBindingEndRequiredPinGivenNone)
	t.Run("output_bound_to_an_object_feature_needs_a_performer", testBindingEndOutputNeedsPerformer)
	t.Run("imported_enum_literal_masks_object_feature", testBindingEndImportedEnumLiteral)
	t.Run("literal_initializers_need_no_performer", testBindingEndLiteralInitializers)
	t.Run("unbound_performed_output_does_not_mask_imported_variant", testBindingEndPerformedOutputVariant)
	t.Run("aliased_package_value_needs_no_performer", testBindingEndAliasedPackageValue)
	t.Run("reference_subset_feature_needs_a_performer", testBindingEndReferenceSubset)
	t.Run("port_features_need_a_performer", testBindingEndPort)
	t.Run("library_object_features_need_a_performer", testBindingEndLibraryObject)
	t.Run("feature_of_featuring_object_needs_a_performer", testBindingEndFeaturedBy)
	t.Run("featured_write_follows_a_renamed_redefinition", testBindingEndRenamedFeaturedWrite)
	t.Run("qualified_write_reaches_a_runtime_only_slot", testBindingEndRuntimeSlot)
	t.Run("inherited_feature_needs_the_featuring_type", testBindingEndInheritedFeaturing)
	t.Run("nested_definition_does_not_use_enclosing_featuring", testBindingEndNestedDefinition)
	t.Run("subsetting_keeps_explicit_featuring_types", testBindingEndSubsetFeaturing)
	t.Run("subsetting_keeps_standalone_and_inherited_featuring", testBindingEndStandaloneFeaturing)
	t.Run("a_featuring_object_need_not_also_be_its_host", testBindingEndFeaturedPerformer)
	t.Run("featuring_can_name_a_type_declared_in_the_feature", func(t *testing.T) {
		testBindingEndLocalFeaturingType(t, false)
	})
	t.Run("local_featuring_type_shadows_an_outer_type", func(t *testing.T) {
		testBindingEndLocalFeaturingType(t, true)
	})
	t.Run("multiple_featuring_types_require_one_performer_of_all", testBindingEndMultipleFeaturing)
	t.Run("featured_port_needs_a_performer", testBindingEndFeaturedPort)
	t.Run("featured_pin_initial_values_do_not_write_back", testBindingEndFeaturedPinInitialValue)
}

func testBindingEndInheritedPinInitializer(t *testing.T) {
	for _, op := range []string{":=", "default :=", "default =", "default"} {
		t.Run(op, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				action def Base {
					attribute n : Integer default 7;
					first start;
					then action fill {
						inout n : Integer ` + op + ` n;
						out seen : Integer;
						assign seen := n;
					}
					then done;
				}
				action def Shadowed :> Base { attribute n : Integer default 9; }
				action def Redefined :> Base { attribute redefines n : Integer default 11; }
				part def Tank;
				part tank : Tank;
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			tank, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::tank"))
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct{ action, want string }{
				{"Shadowed", "[7]"},
				{"Redefined", "[11]"},
			} {
				action := oneSymbol(t, idx, "Demo::"+tc.action)
				check := func(results map[string]Value, err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
					if got := FormatValue(results["fill.seen"]); got != tc.want {
						t.Errorf("%s fill.seen = %s, want %s", tc.action, got, tc.want)
					}
				}
				check(ctx.ExecuteAction(action))
				check(ctx.ExecuteActionPerformedBy(action, tank, nil))
			}
		})
	}
}

func testBindingEndFeaturedPinInitialValue(t *testing.T) {
	for _, op := range []string{":=", "default :=", "default =", "default"} {
		t.Run(op, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Tank { attribute level : Integer default 2; }
				part tank : Tank;
				part probe featured by Tank {
					action run {
						first start;
						then action fill {
							inout result : Integer ` + op + ` Tank::level;
							assign result := result + 5;
						}
						then done;
					}
				}
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::probe::run")
			check := func(results map[string]Value, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				if got := FormatValue(results["fill.result"]); got != "[7]" {
					t.Errorf("fill.result = %v, want [7]", got)
				}
			}
			check(ctx.ExecuteAction(action))
			tank, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::tank"))
			if err != nil {
				t.Fatal(err)
			}
			check(ctx.ExecuteActionPerformedBy(action, tank, nil))
			if got := readInt(t, ctx, tank, "level"); got != 2 {
				t.Errorf("tank.level = %d, want 2", got)
			}
		})
	}
}

func testBindingEndFeaturedPort(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		port def P { attribute x : Integer default 0; }
		part rack { port p : P; }
		part probe featured by P {
			action run {
				first start;
				then action fill {
					inout result : Integer = P::x;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	action := oneSymbol(t, idx, "Demo::probe::run")
	if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
		!strings.Contains(err.Error(), "P::x: needs an object of Demo::P") {
		t.Errorf("detached run: error = %v, want ErrNeedsObject for P", err)
	}
	rack, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::rack"))
	if err != nil {
		t.Fatal(err)
	}
	port := readInstance(t, ctx, rack, "p")
	if _, err := ctx.ExecuteActionPerformedBy(action, port, nil); err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, ctx, port, "x"); got != 5 {
		t.Errorf("rack.p.x = %d, want 5", got)
	}
}

func testBindingEndMultipleFeaturing(t *testing.T) {
	for _, order := range []string{"Left, Right", "Right, Left"} {
		t.Run(order, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Base { attribute level : Integer default 0; }
				part def Left :> Base;
				part def Right :> Base;
				part def Both :> Left, Right;
				part def Other :> Base;
				part left : Left;
				part right : Right;
				part both : Both;
				part host {
					part leftFirst : Left, Right;
					part rightFirst : Right, Left;
					part inner {
						part three : Other, Left, Right;
						part missingRight : Other, Left;
					}
				}
				part probe featured by ` + order + ` {
					action run {
						first start;
						then action fill {
							inout result : Integer = Base::level;
							assign result := 5;
						}
						then done;
					}
				}
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::probe::run")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
				!strings.Contains(err.Error(), "needs an object of Demo::Left and Demo::Right") {
				t.Errorf("detached run: error = %v, want ErrNeedsObject for Left and Right", err)
			}
			for _, tc := range []struct {
				name string
				want int64
			}{{"left", 0}, {"right", 0}, {"both", 5}} {
				object, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::"+tc.name))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ctx.ExecuteActionPerformedBy(action, object, nil); err != nil {
					t.Fatal(err)
				}
				if got := readInt(t, ctx, object, "level"); got != tc.want {
					t.Errorf("%s.level = %d, want %d", tc.name, got, tc.want)
				}
			}
			host, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::host"))
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"leftFirst", "rightFirst"} {
				object := readInstance(t, ctx, host, name)
				if _, err := ctx.ExecuteActionPerformedBy(action, object, nil); err != nil {
					t.Fatal(err)
				}
				if got := readInt(t, ctx, object, "level"); got != 5 {
					t.Errorf("host.%s.level = %d, want 5", name, got)
				}
			}
			inner := readInstance(t, ctx, host, "inner")
			for _, tc := range []struct {
				name string
				want int64
			}{{"three", 5}, {"missingRight", 0}} {
				object := readInstance(t, ctx, inner, tc.name)
				if _, err := ctx.ExecuteActionPerformedBy(action, object, nil); err != nil {
					t.Fatal(err)
				}
				if got := readInt(t, ctx, object, "level"); got != tc.want {
					t.Errorf("host.inner.%s.level = %d, want %d", tc.name, got, tc.want)
				}
			}
		})
	}
}

func testBindingEndRenamedFeaturedWrite(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Tank { attribute level : Integer default 1; }
		part def Derived :> Tank {
			attribute renamed :>> level default 11;
			attribute level : Integer default 99;
		}
		part target : Derived;
		part probe featured by Tank {
			action run {
				first start;
				then action fill {
					inout result : Integer = Tank::level;
					out seen : Integer;
					assign seen := result;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	action := oneSymbol(t, idx, "Demo::probe::run")
	if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) {
		t.Errorf("detached run: error = %v, want ErrNeedsObject", err)
	}
	performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::target"))
	if err != nil {
		t.Fatal(err)
	}
	results, err := ctx.ExecuteActionPerformedBy(action, performer, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatValue(results["fill.seen"]); got != "[11]" {
		t.Errorf("fill.seen = %s, want [11]", got)
	}
	if got := readInt(t, ctx, performer, "renamed"); got != 5 {
		t.Errorf("target.renamed = %d, want 5", got)
	}
	if got := readInt(t, ctx, performer, "level"); got != 99 {
		t.Errorf("target.level = %d, want 99", got)
	}
}

func testBindingEndRuntimeSlot(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Holder;
		part target : Holder;
		part donor {
			attribute level : Integer default 7;
			attribute different : Integer default 3;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	target, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::target"))
	if err != nil {
		t.Fatal(err)
	}
	donor, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::donor"))
	if err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, ctx, donor, "level"); got != 7 {
		t.Fatalf("donor.level = %d, want 7", got)
	}
	slot := *donor.FeatureValues["level"]
	target.FeatureValues["level"] = &slot
	end := boundEnd{PinBinding: lower.PinBinding{
		OtherOwner: oneSymbol(t, idx, "Demo::Holder"), OtherFeature: "level",
		OtherFeatureSym: slot.Feature.Symbol, FromValue: true,
	}, on: target}
	if _, ok := ctx.featureDenoting(target, end.OtherFeatureSym); ok {
		t.Fatal("test slot must not exist in the target's static shape")
	}
	e := &performances{ctx: ctx}
	if err := e.writeQualifiedEnd(end, integerValue(5)); err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, ctx, target, "level"); got != 5 {
		t.Errorf("target.level = %d, want 5", got)
	}
	end.OtherFeatureSym = oneSymbol(t, idx, "Demo::donor::different")
	if err := e.writeQualifiedEnd(end, integerValue(9)); !errors.Is(err, ErrNoSuchFeature) {
		t.Errorf("write to a namesake: error = %v, want ErrNoSuchFeature", err)
	}
	if got := readInt(t, ctx, target, "level"); got != 5 {
		t.Errorf("target.level after a namesake write = %d, want 5", got)
	}
}

func testBindingEndInheritedFeaturing(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Base { attribute level : Integer default 0; }
		part def Tank :> Base;
		part base : Base;
		part tank : Tank;
		part probe featured by Tank {
			action run {
				first start;
				then action fill {
					inout result : Integer = Base::level;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	action := oneSymbol(t, idx, "Demo::probe::run")
	if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
		!strings.Contains(err.Error(), "Base::level: needs an object of Demo::Tank") {
		t.Errorf("detached run: error = %v, want ErrNeedsObject for Tank", err)
	}
	for _, tc := range []struct {
		name string
		want int64
	}{{"base", 0}, {"tank", 5}} {
		t.Run(tc.name, func(t *testing.T) {
			performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::"+tc.name))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ctx.ExecuteActionPerformedBy(action, performer, nil); err != nil {
				t.Fatal(err)
			}
			if got := readInt(t, ctx, performer, "level"); got != tc.want {
				t.Errorf("%s.level = %d, want %d", tc.name, got, tc.want)
			}
		})
	}
}

func testBindingEndNestedDefinition(t *testing.T) {
	const src = `
	package Demo {
		private import ScalarValues::*;
		part def Base { attribute level : Integer default 7; }
		part def Tank :> Base;
		part probe featured by Tank {
			part def Inner :> Base {
				action run {
					first start;
					then action fill {
						inout result : Integer = Base::level;
						out seen : Integer;
						assign seen := result;
						assign result := 5;
					}
					then done;
				}
			}
		}
		part target : probe::Inner;
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	target, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::target"))
	if err != nil {
		t.Fatal(err)
	}
	action := oneSymbol(t, idx, "Demo::probe::Inner::run")
	results, err := ctx.ExecuteActionPerformedBy(action, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatValue(results["fill.seen"]); got != "[7]" {
		t.Errorf("fill.seen = %s, want [7]", got)
	}
	if got := readInt(t, ctx, target, "level"); got != 5 {
		t.Errorf("target.level = %d, want 5", got)
	}
}

func testBindingEndSubsetFeaturing(t *testing.T) {
	for _, tc := range []struct {
		relation, featuring, required string
		narrow, both                  int64
	}{
		{"subsets", "Narrow", "Demo::Narrow", 5, 5},
		{"::>", "Narrow", "Demo::Narrow", 5, 5},
		{"subsets", "Narrow, Other", "Demo::Narrow and Demo::Other", 0, 5},
	} {
		t.Run(tc.relation+" "+tc.featuring, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Base { attribute level : Integer default 0; }
				part def Narrow :> Base;
				part def Other :> Base;
				part def Both :> Narrow, Other;
				part base : Base;
				part narrow : Narrow;
				part other : Other;
				part both : Both;
				part broad featured by Base;
				part probe ` + tc.relation + ` broad featured by ` + tc.featuring + ` {
					action run {
						first start;
						then action fill {
							inout result : Integer = Base::level;
							assign result := 5;
						}
						then done;
					}
				}
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::probe::run")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
				!strings.Contains(err.Error(), "needs an object of "+tc.required+":") {
				t.Errorf("detached run: error = %v, want ErrNeedsObject for %s", err, tc.required)
			}
			for _, run := range []struct {
				name string
				want int64
			}{{"base", 0}, {"narrow", tc.narrow}, {"other", 0}, {"both", tc.both}} {
				performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::"+run.name))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ctx.ExecuteActionPerformedBy(action, performer, nil); err != nil {
					t.Fatal(err)
				}
				if got := readInt(t, ctx, performer, "level"); got != run.want {
					t.Errorf("%s.level = %d, want %d", run.name, got, run.want)
				}
			}
		})
	}
}

func testBindingEndFeaturedPerformer(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Host;
		part def P { attribute level : Integer default 7; }
		part p : P featured by Host;
		part target subsets p featured by Host;
		part probe featured by p {
			action run {
				first start;
				then action fill {
					inout result : Integer = p::level;
					out seen : Integer;
					assign seen := result;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	action := oneSymbol(t, idx, "Demo::probe::run")
	if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
		!strings.Contains(err.Error(), "needs an object of Demo::p:") {
		t.Errorf("detached run: error = %v, want ErrNeedsObject for p", err)
	}
	for _, name := range []string{"p", "target"} {
		performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::"+name))
		if err != nil {
			t.Fatal(err)
		}
		results, err := ctx.ExecuteActionPerformedBy(action, performer, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatValue(results["fill.seen"]); got != "[7]" {
			t.Errorf("%s: fill.seen = %s, want [7]", name, got)
		}
		if got := readInt(t, ctx, performer, "level"); got != 5 {
			t.Errorf("%s.level = %d, want 5", name, got)
		}
	}
}

func testBindingEndLocalFeaturingType(t *testing.T, shadow bool) {
	t.Helper()
	src := `
	package Demo {
		private import ScalarValues::*;
		part probe featured by P {
			part def P { attribute level : Integer default 7; }
			action run {
				first start;
				then action fill {
					inout result : Integer = P::level;
					out seen : Integer;
					assign seen := result;
					assign result := 5;
				}
				then done;
			}
		}
		part target : probe::P;
	}`
	if shadow {
		src = strings.TrimSuffix(src, "}") + `
			part def P { attribute level : Integer default 99; }
			part outer : Demo::P;
		}`
	}
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	action := oneSymbol(t, idx, "Demo::probe::run")
	if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
		!strings.Contains(err.Error(), "needs an object of Demo::probe::P:") {
		t.Errorf("detached run: error = %v, want ErrNeedsObject for probe::P", err)
	}
	performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::target"))
	if err != nil {
		t.Fatal(err)
	}
	results, err := ctx.ExecuteActionPerformedBy(action, performer, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatValue(results["fill.seen"]); got != "[7]" {
		t.Errorf("fill.seen = %s, want [7]", got)
	}
	if got := readInt(t, ctx, performer, "level"); got != 5 {
		t.Errorf("target.level = %d, want 5", got)
	}
	if shadow {
		outer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::outer"))
		if err != nil {
			t.Fatal(err)
		}
		results, err := ctx.ExecuteActionPerformedBy(action, outer, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatValue(results["fill.seen"]); got != "[7]" {
			t.Errorf("outer performer: fill.seen = %s, want [7]", got)
		}
		if got := readInt(t, ctx, outer, "level"); got != 99 {
			t.Errorf("outer.level = %d, want 99", got)
		}
	}
}

func testBindingEndStandaloneFeaturing(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Base { attribute level : Integer default 7; }
		part def Narrow :> Base;
		part def Other :> Base;
		part def Both :> Narrow, Other;
		part base : Base;
		part narrow : Narrow;
		part other : Other;
		part both : Both;
		part broad featured by Narrow;
		part probe subsets broad featured by Base {
			action run {
				first start;
				then action fill {
					inout result : Integer = Base::level;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	for _, tc := range []struct {
		name, standalone, required string
		narrow                     int64
	}{
		{"standalone_narrow", "Narrow", "Demo::Narrow", 5},
		{"standalone_other_and_inherited_narrow", "Other", "Demo::Narrow and Demo::Other", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := libs.NewModelIndex()
			idx.AddDocument("demo.sysml", parser.New(source.New("demo.sysml", []byte(src))).ParseFile())
			rel := "featuring Demo::probe by Demo::" + tc.standalone + ";"
			idx.AddDocument("featuring.kerml", parser.New(source.New("featuring.kerml", []byte(rel))).ParseFile())
			idx.ExpandWildcardImports()
			resolver := resolve.New(idx)
			ctx := NewContext(parsingModel(semantics.NewModel(resolver), resolver), 10000)
			action := oneSymbol(t, idx, "Demo::probe::run")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
				!strings.Contains(err.Error(), "needs an object of "+tc.required+":") {
				t.Errorf("detached run: error = %v, want ErrNeedsObject for %s", err, tc.required)
			}
			for _, run := range []struct {
				name string
				want int64
			}{{"base", 7}, {"narrow", tc.narrow}, {"other", 7}, {"both", 5}} {
				performer, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::"+run.name))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ctx.ExecuteActionPerformedBy(action, performer, nil); err != nil {
					t.Fatal(err)
				}
				if got := readInt(t, ctx, performer, "level"); got != run.want {
					t.Errorf("%s.level = %d, want %d", run.name, got, run.want)
				}
			}
		})
	}
}

func TestRuntimeRobustnessPinInitialValue(t *testing.T) {
	for _, op := range []string{":=", "default :=", "default =", "default"} {
		t.Run(op, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Tank {
					attribute level : Integer default 2;
					action run {
						first start;
						then action fill {
							inout result : Integer ` + op + ` Tank::level;
							assign result := result + 5;
						}
						then done;
					}
				}
				part tank : Tank;
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::Tank::run")
			check := func(results map[string]Value, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				if got := FormatValue(results["fill.result"]); got != "[7]" {
					t.Errorf("fill.result = %v, want [7]", got)
				}
			}
			check(ctx.ExecuteAction(action))
			tank, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::tank"))
			if err != nil {
				t.Fatal(err)
			}
			check(ctx.ExecuteActionPerformedBy(action, tank, nil))
			if got := readInt(t, ctx, tank, "level"); got != 2 {
				t.Errorf("tank.level = %d, want 2", got)
			}
		})
	}
}

func testBindingEndInitialPinReadsWhatItMasks(t *testing.T) {
	for _, op := range []string{":=", "default :=", "default =", "default"} {
		t.Run(op, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Tank {
					attribute n : Integer default 8;
					action run {
						inout n : Integer = 7;
						first start;
						then action fill {
							inout n : Integer ` + op + ` n;
							out seen : Integer;
							assign seen := n;
							assign n := 5;
						}
						then done;
					}
				}
				part tank : Tank;
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::Tank::run")
			check := func(results map[string]Value, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				if got := FormatValue(results["fill.seen"]); got != "[7]" {
					t.Errorf("fill.seen = %s, want [7]", got)
				}
			}
			check(ctx.ExecuteAction(action))
			tank, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::tank"))
			if err != nil {
				t.Fatal(err)
			}
			check(ctx.ExecuteActionPerformedBy(action, tank, nil))
			if got := readInt(t, ctx, tank, "n"); got != 8 {
				t.Errorf("tank.n = %d, want 8", got)
			}
		})
	}
}

func testBindingEndPort(t *testing.T) {
	for _, typing := range []string{"P", "~P"} {
		t.Run(typing, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				port def P { attribute x : Integer default 0; }
				part def Tank {
					port p : ` + typing + ` {
						action fill {
							first start;
							then action measure {
								inout result : Integer = p::x;
								assign result := 5;
							}
							then done;
						}
					}
				}
				part tank : Tank;
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::Tank::p::fill")
			tank, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::tank"))
			if err != nil {
				t.Fatalf("instantiate tank: %v", err)
			}
			port := readInstance(t, ctx, tank, "p")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) || !strings.Contains(err.Error(), "p::x") {
				t.Errorf("detached fill: error = %v, want ErrNeedsObject naming p::x", err)
			}
			if got := readInt(t, ctx, port, "x"); got != 0 {
				t.Errorf("detached fill: tank.p.x = %d, want 0", got)
			}
			if _, err := ctx.ExecuteActionPerformedBy(action, port, nil); err != nil {
				t.Fatalf("fill performed by port: %v", err)
			}
			if got := readInt(t, ctx, port, "x"); got != 5 {
				t.Errorf("performed fill: tank.p.x = %d, want 5", got)
			}
		})
	}
}

func testBindingEndLibraryObject(t *testing.T) {
	for _, tc := range []struct{ kind, endType string }{
		{"connection", "Endpoint"},
		{"interface", "Socket"},
		{"allocation", "Endpoint"},
		{"metadata", ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var ends string
			if tc.endType != "" {
				ends = "end left : " + tc.endType + "; end right : " + tc.endType + ";"
			}
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Endpoint;
				port def Socket;
				` + tc.kind + ` def Coupler {
					` + ends + `
					attribute x : Integer default 0;
					action fill {
						first start;
						then action measure {
							inout result : Integer = Coupler::x;
							assign result := 5;
						}
						then done;
					}
				}
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::Coupler::fill")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) || !strings.Contains(err.Error(), "Coupler::x") {
				t.Errorf("detached fill: error = %v, want ErrNeedsObject naming Coupler::x", err)
			}
		})
	}
}

func testBindingEndFeaturedBy(t *testing.T) {
	for _, target := range []string{"Demo::Tank::level", "Tank::level"} {
		t.Run(target, func(t *testing.T) {
			src := `
			package Demo {
				private import ScalarValues::*;
				part def Tank { attribute level : Integer default 0; }
				part def Other;
				part host { part tank : Other, Tank; }
				part probe featured by Tank {
					action run {
						first start;
						then action fill {
							inout result : Integer = ` + target + `;
							assign result := 5;
						}
						then done;
					}
				}
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "Demo::probe::run")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) ||
				!strings.Contains(err.Error(), target+": needs an object of Demo::Tank") {
				t.Errorf("detached run: error = %v, want ErrNeedsObject for Tank via %s", err, target)
			}
			host, err := ctx.Instantiate(oneSymbol(t, idx, "Demo::host"))
			if err != nil {
				t.Fatal(err)
			}
			tank := readInstance(t, ctx, host, "tank")
			if _, err := ctx.ExecuteActionPerformedBy(action, tank, nil); err != nil {
				t.Fatal(err)
			}
			if got := readInt(t, ctx, tank, "level"); got != 5 {
				t.Errorf("host.tank.level = %d, want 5", got)
			}
		})
	}
}

func testBindingEndReferenceSubset(t *testing.T) {
	src := `
	package Demo {
		private import ScalarValues::*;
		part def Tank { attribute level : Integer default 0; }
		part original : Tank;
		ref part proxy ::> original {
			action run {
				first start;
				then action fill {
					inout result : Integer = proxy::level;
					assign result := 5;
				}
				then done;
			}
		}
		ref part chained ::> proxy {
			action run {
				first start;
				then action fill {
					inout result : Integer = chained::level;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	for _, name := range []string{"proxy", "chained"} {
		t.Run(name, func(t *testing.T) {
			action := oneSymbol(t, idx, "Demo::"+name+"::run")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) || !strings.Contains(err.Error(), name+"::level") {
				t.Errorf("detached run: error = %v, want ErrNeedsObject naming %s::level", err, name)
			}
		})
	}
}

func testBindingEndLiteralInitializers(t *testing.T) {
	src := `
	package Labels {
		enum def Mode { idle; busy; }
	}
	package Demo {
		private import Labels::Mode;
		part def Vehicle;
		variation part def Choice :> Vehicle { variant car; variant truck; }
		part def Tank {
			alias initialMode for Labels::Mode::idle;
			alias indirectMode for initialMode;
			alias L for Labels::Mode;
		}
		action qualified {
			first start;
			then action measure {
				inout result : Vehicle = Choice::car;
				assign result := Choice::truck;
			}
			then done;
		}
		action imported {
			private import Choice::car;
			first start;
			then action measure {
				inout result : Vehicle = car;
				assign result := Choice::truck;
			}
			then done;
		}
		action importedEnum {
			private import Labels::Mode::idle;
			first start;
			then action fill {
				inout result : Mode = idle;
				assign result := Mode::busy;
			}
			then done;
		}
		action aliased {
			first start;
			then action fill {
				inout result : Mode = Tank::initialMode;
				assign result := Mode::busy;
			}
			then done;
		}
		action indirectAlias {
			first start;
			then action fill {
				inout result : Mode = Tank::indirectMode;
				assign result := Mode::busy;
			}
			then done;
		}
		action typeAlias {
			first start;
			then action fill {
				inout result : Mode = Tank::L::idle;
				assign result := Mode::busy;
			}
			then done;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	for _, tc := range []struct {
		action, pin, want string
		symbol            func(Value) *symbols.Symbol
	}{
		{"qualified", "measure.result", "Demo::Choice::truck", Value.Variant},
		{"imported", "measure.result", "Demo::Choice::truck", Value.Variant},
		{"importedEnum", "fill.result", "Labels::Mode::busy", Value.EnumerationLiteral},
		{"aliased", "fill.result", "Labels::Mode::busy", Value.EnumerationLiteral},
		{"indirectAlias", "fill.result", "Labels::Mode::busy", Value.EnumerationLiteral},
		{"typeAlias", "fill.result", "Labels::Mode::busy", Value.EnumerationLiteral},
	} {
		t.Run(tc.action, func(t *testing.T) {
			outputs, err := ctx.ExecuteAction(oneSymbol(t, idx, "Demo::"+tc.action))
			if err != nil {
				t.Fatalf("detached %s: %v", tc.action, err)
			}
			output := outputs[tc.pin]
			want := oneSymbol(t, idx, tc.want)
			if seq := output.Sequence(); seq == nil || seq.Size() != 1 || tc.symbol(seq.Elements()[0]) != want {
				t.Errorf("%s = %s, want %s", tc.pin, FormatValue(output), tc.want)
			}
		})
	}
}

func testBindingEndPerformedOutputVariant(t *testing.T) {
	const model = `
	package Demo {
		part def Vehicle;
		variation part def Choice :> Vehicle { variant car; variant truck; }
		action def Measure {
			out car : Vehicle;
			assign car := Choice::truck;
		}
		action run {
			IMPORT
			first start;
			then action step {
				out later : Vehicle;
				perform action measure : Measure;
				assign later := car;
			}
			then done;
		}
	}`
	for _, tc := range []struct {
		name, importDecl, variant string
		forwarded                 bool
	}{
		{"imported_variant", "private import Choice::car;", "car", false},
		{"no_import", "", "truck", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(model, "IMPORT", tc.importDecl, 1)
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			outputs, err := ctx.ExecuteAction(oneSymbol(t, idx, "Demo::run"))
			if err != nil {
				t.Fatal(err)
			}
			output := outputs["step.later"]
			want := oneSymbol(t, idx, "Demo::Choice::"+tc.variant)
			if seq := output.Sequence(); seq == nil || seq.Size() != 1 || seq.Elements()[0].Variant() != want {
				t.Errorf("step.later = %s, want %s", FormatValue(output), ctx.QualifiedName(want))
			}
			if value, ok := outputs["step.car"]; ok != tc.forwarded {
				t.Errorf("step.car = %s, forwarded = %t, want forwarded = %t", FormatValue(value), ok, tc.forwarded)
			}
		})
	}
}

func testBindingEndAliasedPackageValue(t *testing.T) {
	src := `
	package Probe {
		private import ScalarValues::*;
		attribute seed : Integer = 1;
		part def Tank {
			alias initial for Probe::seed;
			action run {
				first start;
				then action fill {
					inout result : Integer = Tank::initial;
					assign result := 5;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	outputs, err := ctx.ExecuteAction(oneSymbol(t, idx, "Probe::Tank::run"))
	if err != nil {
		t.Fatalf("detached run: %v", err)
	}
	output := outputs["fill.result"]
	if got := FormatValue(output); got != "[5]" {
		t.Errorf("fill.result = %s, want [5]", got)
	}
}

func testBindingEndImportedEnumLiteral(t *testing.T) {
	src := `
	package Labels {
		enum def Tank { level; }
	}
	package Demo {
		private import ScalarValues::*;
		part def Tank {
			attribute level : Integer default 0;
			action run {
				private import Labels::Tank;
				first start;
				then action fill {
					inout result : Tank = Tank::level;
				}
				then done;
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	outputs, err := ctx.ExecuteAction(oneSymbol(t, idx, "Demo::Tank::run"))
	if err != nil {
		t.Fatalf("detached run: %v", err)
	}
	output := outputs["fill.result"]
	want := oneSymbol(t, idx, "Labels::Tank::level")
	if seq := output.Sequence(); seq == nil || seq.Size() != 1 || seq.Elements()[0].EnumerationLiteral() != want {
		t.Errorf("fill.result = %s, want the imported Tank::level literal", FormatValue(output))
	}
}

func testBindingEndOutputNeedsPerformer(t *testing.T) {
	for _, target := range []string{"Tank::level", "level"} {
		t.Run(target, func(t *testing.T) {
			src := `
			package test {
				private import ScalarValues::*;
				part def Tank {
					attribute level : Integer default 0;
					action fill {
						first start;
						then action measure {
							inout result : Integer = ` + target + `;
							assign result := 5;
						}
						then done;
					}
				}
				part tank : Tank;
			}`
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			action := oneSymbol(t, idx, "test::Tank::fill")
			if _, err := ctx.ExecuteAction(action); !errors.Is(err, ErrNeedsObject) || !strings.Contains(err.Error(), target) {
				t.Errorf("detached fill: error = %v, want ErrNeedsObject naming %s", err, target)
			}

			tank, err := ctx.Instantiate(oneSymbol(t, idx, "test::tank"))
			if err != nil {
				t.Fatalf("instantiate tank: %v", err)
			}
			if _, err := ctx.ExecuteActionPerformedBy(action, tank, nil); err != nil {
				t.Fatalf("fill performed by tank: %v", err)
			}
			if got := readInt(t, ctx, tank, "level"); got != 5 {
				t.Errorf("tank.level = %d, want 5", got)
			}
		})
	}
}

// bindingEndHost is a part whose performed action has a parameter named as the
// part's own attribute; the pin of a nested action is bound to that name.
func bindingEndHost(pin, binding string) string {
	return `
	package test {
		private import ScalarValues::*;
		private import SequenceFunctions::*;
		part def Host {
			attribute level : Integer = 7;
			attribute seen : Integer = -1;
			perform action relaying {
				in level : Integer[0..1];
				first start;
				action noting {
					` + pin + `
					assign seen := size(n);
				}
				` + binding + `
				done;
				succession first start then noting;
				succession first noting then done;
			}
		}
	}`
}

// testBindingEndParameterMasksFeature: `bind noting.n = level` written in the
// action's body names the action's parameter, given nothing, not the part's 7.
func testBindingEndParameterMasksFeature(t *testing.T) {
	ctx, inst, err := instantiateWithLibraries(t, bindingEndHost("in n : Integer[0..1];", "bind noting.n = level;"), "test::Host")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := readInt(t, ctx, inst, "seen"); got != 0 {
		t.Fatalf("seen = %v, want 0: the parameter admitting none masks the part's level", got)
	}
}

// testBindingEndPinReadsWhatItMasks: `inout n = n` reads the n around the usage,
// not the pin itself nor the parameter it redefines.
func testBindingEndPinReadsWhatItMasks(t *testing.T) {
	src := `
	package test {
		private import ScalarValues::*;
		action def Noting {
			inout n : Integer[1];
			out twice : Integer[1];
			first start;
			action doubling { assign twice := 2 * n; }
			done;
			succession first start then doubling;
			succession first doubling then done;
		}
		part def Host {
			attribute n : Integer = 7;
			attribute seen : Integer = -1;
			perform action relaying {
				first start;
				action noting : Noting { inout n = n; }
				action recording { assign seen := noting.twice; }
				done;
				succession first start then noting;
				succession first noting then recording;
				succession first recording then done;
			}
		}
	}`
	ctx, inst, err := instantiateWithLibraries(t, src, "test::Host")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := readInt(t, ctx, inst, "seen"); got != 14 {
		t.Fatalf("seen = %v, want 14: the pin reads the part's n", got)
	}
}

// testBindingEndUnresolvedName: a binding end naming nothing is errBindingEnd.
func testBindingEndUnresolvedName(t *testing.T) {
	_, _, err := instantiateWithLibraries(t, bindingEndHost("in n : Integer[0..1];", "bind noting.n = nowhere;"), "test::Host")
	if !errors.Is(err, errBindingEnd) || !strings.Contains(err.Error(), "nowhere") {
		t.Fatalf("error = %v, want errBindingEnd naming nowhere", err)
	}
}

// testBindingEndRequiredPinGivenNone: a required pin bound to an empty parameter
// is refused, not filled from the part.
func testBindingEndRequiredPinGivenNone(t *testing.T) {
	_, _, err := instantiateWithLibraries(t, bindingEndHost("in n : Integer[1];", "bind noting.n = level;"), "test::Host")
	if err == nil {
		t.Fatal("a required pin bound to an empty parameter was accepted")
	}
	if !errors.Is(err, errUnboundParameter) && !errors.Is(err, ErrMultiplicityViolation) {
		t.Fatalf("error = %v, want a typed refusal of the empty required pin", err)
	}
}
