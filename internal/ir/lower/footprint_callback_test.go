package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func TestFootprintSingletonReduceSetupAndUserControlFunctions(t *testing.T) {
	t.Run("singleton_reduce_setup_forms", func(t *testing.T) {
		cases := []struct {
			name          string
			expr          string
			wantRead      string
			forbidRead    string
			forbidDynamic bool
		}{
			{name: "factory_call_live", expr: "reduce((10), PickReducer(shared))", wantRead: "shared"},
			{name: "conditional_live", expr: "reduce((10), if shared > 0 ? FoldLive else FoldLive)", wantRead: "shared"},
			{name: "sequence_wrapped_live", expr: "reduce((10), ((), PickReducer(shared)))", wantRead: "shared"},
			{name: "sequence_wrapped_inline_body_static", expr: "reduce((10), ((), { in a : Integer; in b : Integer; a + b + shared }))", forbidRead: "shared", forbidDynamic: true},
			{name: "named_args_live", expr: "reduce(collection = (10), reducer = PickReducer(shared))", wantRead: "shared"},
			{name: "arrow_form_live", expr: "(10)->reduce(PickReducer(shared))", wantRead: "shared"},
			{name: "empty_reduce_factory_static", expr: "reduce((), PickReducer(shared))", forbidRead: "shared", forbidDynamic: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				src := `
package Test {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  attribute shared : Integer = 0;
  calc def FoldLive { in a : Integer; in b : Integer; return : Integer = a + b + shared; }
  calc def PickReducer { in v : Integer; return r = FoldLive; }
  action def Run {
    out y : Integer;
    first step;
    action step { assign y := ` + tc.expr + `; }
  }
}
`
				p := parser.New(source.New("test.sysml", []byte(src)))
				root := p.ParseFile()
				if len(p.Diagnostics) != 0 {
					t.Fatalf("parse diagnostics: %v", p.Diagnostics)
				}
				idx := libs.NewModelIndex()
				idx.AddDocument("test.sysml", root)
				syms := idx.LookupQualified("Test::Run")
				if len(syms) == 0 {
					t.Fatal("Test::Run not found")
				}
				graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
				if err != nil {
					t.Fatalf("ToActionGraphWith: %v", err)
				}
				fp := FlowFootprint(graph)
				if tc.wantRead != "" && !fp.Dynamic && !hasPlace(fp.Reads, tc.wantRead) {
					t.Errorf("FlowFootprint(Run) for %q missed read %q: Dynamic=false reads=%v", tc.expr, tc.wantRead, placeNames(fp.Reads))
				}
				if tc.forbidDynamic && fp.Dynamic {
					t.Errorf("FlowFootprint(Run) for %q Dynamic=true, want false (reads=%v)", tc.expr, placeNames(fp.Reads))
				}
				if tc.forbidRead != "" && hasPlace(fp.Reads, tc.forbidRead) {
					t.Errorf("FlowFootprint(Run) for %q false read %q: reads=%v", tc.expr, tc.forbidRead, placeNames(fp.Reads))
				}
			})
		}
	})

	t.Run("user_modelled_ControlFunctions_never_skipped", func(t *testing.T) {
		cases := []struct {
			name string
			expr string
		}{
			{name: "qualified_collect_empty", expr: "Test::ControlFunctions::collect((), shared)"},
			{name: "named_args_collect_empty", expr: "collect(mapper = shared, collection = ())"},
			{name: "qualified_reduce_singleton", expr: "Test::ControlFunctions::reduce((10), shared)"},
			{name: "arrow_reduce_singleton", expr: "(10)->Test::ControlFunctions::reduce(shared)"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				src := `
package Test {
  private import ScalarValues::*;
  package ControlFunctions {
    calc def collect { in collection : Integer[0..*]; in mapper : Integer; return : Integer = mapper; }
    calc def reduce { in collection : Integer[0..*]; in reducer : Integer; return : Integer = reducer; }
  }
  private import ControlFunctions::*;
  attribute shared : Integer = 0;
  action def Run {
    out y : Integer;
    first step;
    action step { assign y := ` + tc.expr + `; }
  }
}
`
				p := parser.New(source.New("test.sysml", []byte(src)))
				root := p.ParseFile()
				if len(p.Diagnostics) != 0 {
					t.Fatalf("parse diagnostics: %v", p.Diagnostics)
				}
				idx := libs.NewModelIndex()
				idx.AddDocument("test.sysml", root)
				syms := idx.LookupQualified("Test::Run")
				if len(syms) == 0 {
					t.Fatal("Test::Run not found")
				}
				graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
				if err != nil {
					t.Fatalf("ToActionGraphWith: %v", err)
				}
				fp := FlowFootprint(graph)
				if !fp.Dynamic && !hasPlace(fp.Reads, "shared") {
					t.Errorf("FlowFootprint(Run) for %q missed live arg read: Dynamic=false reads=%v", tc.expr, placeNames(fp.Reads))
				}
			})
		}
	})
	t.Run("auxiliary_and_recursive_calc_outputs", func(t *testing.T) {
		cases := []struct {
			name string
			expr string
		}{
			{name: "calc_def_aux_output_chain", expr: "measure.aux"},
			{name: "calc_def_aux_output_qualified", expr: "measure::aux"},
			{name: "inherited_calc_def_aux_output_chain", expr: "inhMeasure.aux"},
			{name: "recursive_calc_output_guarded", expr: "rec::r"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				src := `
package Test {
  private import ScalarValues::*;
  attribute shared : Integer = 0;
  calc def Measure {
    out aux : Integer = shared;
    return : Integer = 7;
  }
  calc def Rec {
    out r : Integer = if shared > 0 ? 1 else rec::r;
    return : Integer = 7;
  }
  action def Base {
    calc inhMeasure : Measure;
  }
  action def Run :> Base {
    calc measure : Measure;
    calc rec : Rec;
    out y : Integer;
    first step;
    action step { assign y := ` + tc.expr + `; }
  }
}
`
				p := parser.New(source.New("test.sysml", []byte(src)))
				root := p.ParseFile()
				if len(p.Diagnostics) != 0 {
					t.Fatalf("parse diagnostics: %v", p.Diagnostics)
				}
				idx := libs.NewModelIndex()
				idx.AddDocument("test.sysml", root)
				syms := idx.LookupQualified("Test::Run")
				if len(syms) == 0 {
					t.Fatal("Test::Run not found")
				}
				graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
				if err != nil {
					t.Fatalf("ToActionGraphWith: %v", err)
				}
				fp := FlowFootprint(graph)
				if !fp.Dynamic && !hasPlace(fp.Reads, "shared") {
					t.Errorf("FlowFootprint(Run) for %q missed live output read: Dynamic=false reads=%v", tc.expr, placeNames(fp.Reads))
				}
			})
		}
	})
}

// Documented conservative over-marks pinned per exact shape (asserting the conservative mark).
func TestFootprintDocumentedRunningCalcAndNestedHelperOvermarks(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "part_owned_nested_helper_const_base_live_override",
			src: `
				attribute shared : Integer = 0;
				part def Base {
					calc sample { return : Integer = 7; }
					calc helper { return : Integer = Base::sample(); }
				}
				part def Derived :> Base {
					calc :>> sample { return : Integer = shared; }
				}
				action def Run {
					part d : Derived;
					out y : Integer;
					first step;
					action step { assign y := d.helper(); }
				}
			`,
		},
		{
			name: "running_calc_direct_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
				}
				calc def RunCalc :> Base {
					calc :>> sample { return : Integer = 7; }
					return : Integer = sample();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "running_calc_local_alias_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
					alias localA for sample;
				}
				calc def RunCalc :> Base {
					calc :>> sample { return : Integer = 7; }
					return : Integer = localA();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "running_calc_base_qualified_alias_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
				}
				alias BaseA for Base::sample;
				calc def RunCalc :> Base {
					calc :>> sample { return : Integer = 7; }
					return : Integer = BaseA();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "running_calc_base_qualified_call_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
				}
				calc def RunCalc :> Base {
					calc :>> sample { return : Integer = 7; }
					return : Integer = Base::sample();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "running_calc_multilevel_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
				}
				calc def Mid :> Base;
				calc def RunCalc :> Mid {
					calc :>> sample { return : Integer = 7; }
					return : Integer = Base::sample();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "running_calc_diamond_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
				}
				calc def MidL :> Base;
				calc def MidR :> Base;
				calc def RunCalc :> MidL, MidR {
					calc :>> sample { return : Integer = 7; }
					return : Integer = Base::sample();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
		{
			name: "constant_nested_outer_qualified_reading",
			src: `
				action def Run {
					calc outer {
						calc inner { out reading : Integer = 7; return : Integer = 7; }
						out reading : Integer = inner::reading;
						return : Integer = 7;
					}
					out y : Integer;
					first step;
					action step { assign y := outer::reading; }
				}
			`,
		},
		{
			name: "constant_nested_outer_inner_qualified_reading",
			src: `
				action def Run {
					calc outer {
						calc inner { out reading : Integer = 7; return : Integer = 7; }
						out reading : Integer = inner::reading;
						return : Integer = 7;
					}
					out y : Integer;
					first step;
					action step { assign y := outer::inner::reading; }
				}
			`,
		},
		{
			name: "constant_nested_outer_inner_dotted_reading",
			src: `
				action def Run {
					calc outer {
						calc inner { out reading : Integer = 7; return : Integer = 7; }
						out reading : Integer = inner.reading;
						return : Integer = 7;
					}
					out y : Integer;
					first step;
					action step { assign y := outer.inner.reading; }
				}
			`,
		},
		{
			name: "constant_nested_outer_dotted_reading",
			src: `
				action def Run {
					calc outer {
						calc inner { out reading : Integer = 7; return : Integer = 7; }
						out reading : Integer = inner.reading;
						return : Integer = 7;
					}
					out y : Integer;
					first step;
					action step { assign y := outer.reading; }
				}
			`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(source.New("test.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("test.sysml", root)
			doc := idx.DocumentRoot("test.sysml")
			decl := actionDefinition(t, root, "Run")
			graph, err := ToActionGraphWith(decl, doc.ChildFor(decl), resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if !fp.Dynamic && !hasPlace(fp.Reads, "shared") {
				t.Errorf("documented over-mark %s is no longer conservative (Dynamic=false, reads=%v); update PR/docs if intentionally tightened", tc.name, placeNames(fp.Reads))
			}
		})
	}
}

func TestFootprintCalcOutputNeighboursAndConstants(t *testing.T) {
	cases := []struct {
		name        string
		src         string
		wantRead    string
		wantVia     string
		wantDynamic bool
		wantStatic  bool
	}{
		{
			name: "3a_alias_via_reading_live_override",
			src: `package P {
	attribute shared : Integer := 0;
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	calc def LiveMeasure { out reading : Integer = shared; return : Integer = shared; }
	part def Base { calc measure : ConstMeasure; }
	part def Run :> Base {
		calc :>> measure : LiveMeasure;
		alias via for Base::measure;
		attribute outv : Integer := 0;
		action work { assign outv := via.reading; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "3b_child_measure_reading_live_redef_precise",
			src: `package P {
	attribute shared : Integer := 0;
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	calc def LiveMeasure { out reading : Integer = shared; return : Integer = shared; }
	part def Base { calc measure : ConstMeasure; }
	part def Child :> Base { calc :>> measure : LiveMeasure; }
	part def Run {
		part child : Child;
		attribute outv : Integer := 0;
		action work { assign outv := child.measure.reading; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "3b_child_measure_bare_live_redef_precise",
			src: `package P {
	attribute shared : Integer := 0;
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	calc def LiveMeasure { out reading : Integer = shared; return : Integer = shared; }
	part def Base { calc measure : ConstMeasure; }
	part def Child :> Base { calc :>> measure : LiveMeasure; }
	part def Run {
		part child : Child;
		attribute outv : Integer := 0;
		action work { assign outv := child.measure; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "3b_ref_child_measure_reading_dynamic",
			src: `package P {
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	part def Base { calc measure : ConstMeasure; }
	part def Run {
		ref part child : Base;
		attribute outv : Integer := 0;
		action work { assign outv := child.measure.reading; }
	}
}`,
			wantDynamic: true,
		},
		{
			name: "3b_in_child_measure_reading_dynamic",
			src: `package P {
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	part def Base { calc measure : ConstMeasure; }
	part def Run {
		attribute outv : Integer := 0;
		action work {
			in child : Base;
			assign outv := child.measure.reading;
		}
	}
}`,
			wantDynamic: true,
		},
		{
			name: "3c_default_param_aux_output_qualified",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			out reading : Integer = v;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure::reading; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "3c_default_param_aux_output_dotted",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			out reading : Integer = v;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure.reading; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "3c_default_param_bare_return_static",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			out reading : Integer = v;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure; }
	}
}`,
			wantStatic: true,
		},
		{
			name: "5_base_qualified_dotted_constant_base_live_override_static",
			src: `package P {
	attribute shared : Integer := 0;
	calc def ConstMeasure { out reading : Integer = 7; return : Integer = 7; }
	calc def LiveMeasure { out reading : Integer = shared; return : Integer = shared; }
	part def Base { calc measure : ConstMeasure; }
	part def Run :> Base {
		calc :>> measure : LiveMeasure;
		attribute outv : Integer := 0;
		action work { assign outv := Base::measure.reading; }
	}
}`,
			wantStatic: true,
		},
		{
			name: "review_output_short_name_dotted",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			out <r> reading : Integer = shared;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure.r; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_output_short_name_qualified",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			out <r> reading : Integer = shared;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure::r; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_inherited_output_short_name_dotted",
			src: `package P {
	attribute shared : Integer := 0;
	calc def BaseCalc {
		out <r> reading : Integer = shared;
		return : Integer = 7;
	}
	calc def SubCalc :> BaseCalc;
	part def Run {
		calc measure : SubCalc;
		attribute outv : Integer := 0;
		action work { assign outv := measure.r; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_inherited_output_short_name_qualified",
			src: `package P {
	attribute shared : Integer := 0;
	calc def BaseCalc {
		out <r> reading : Integer = shared;
		return : Integer = 7;
	}
	calc def SubCalc :> BaseCalc;
	part def Run {
		calc measure : SubCalc;
		attribute outv : Integer := 0;
		action work { assign outv := measure::r; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_qualified_calc_chain_multi_segment_precise",
			src: `package P {
	part def Box { attribute level : Integer := 0; }
	part def Run {
		part box : Box;
		calc measure { out target : Box = box; return : Integer = 7; }
		attribute outv : Integer := 0;
		action work { assign outv := Run::measure.target.level; }
	}
}`,
			wantRead: "level",
			wantVia:  "target",
		},
		{
			name: "review_unqualified_calc_chain_multi_segment_via_target",
			src: `package P {
	part def Box { attribute level : Integer := 0; }
	part def Run {
		part box : Box;
		calc measure { out target : Box = box; return : Integer = 7; }
		attribute outv : Integer := 0;
		action work { assign outv := measure.target.level; }
	}
}`,
			wantRead: "level",
			wantVia:  "target",
		},
		{
			name: "review_qualified_calc_chain_constant_control_static",
			src: `package P {
	attribute shared : Integer := 0;
	part def Box { attribute level : Integer := 7; }
	part def Run {
		part box : Box;
		calc measure { out target : Box = box; return : Integer = 7; }
		attribute outv : Integer := 0;
		action work { assign outv := Run::measure.target.level; }
	}
}`,
			wantStatic: true,
		},
		{
			name: "review_unqualified_calc_chain_constant_control_static",
			src: `package P {
	attribute shared : Integer := 0;
	part def Box { attribute level : Integer := 7; }
	part def Run {
		part box : Box;
		calc measure { out target : Box = box; return : Integer = 7; }
		attribute outv : Integer := 0;
		action work { assign outv := measure.target.level; }
	}
}`,
			wantStatic: true,
		},
		{
			name: "review_direct_calc_input_default_dotted",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure.v; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_direct_calc_input_default_qualified",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := measure::v; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "review_direct_calc_input_default_host_qualified_dotted",
			src: `package P {
	attribute shared : Integer := 0;
	part def Run {
		calc measure {
			in v : Integer default = shared;
			return : Integer = 7;
		}
		attribute outv : Integer := 0;
		action work { assign outv := Run::measure.v; }
	}
}`,
			wantRead: "shared",
		},
		{
			name: "4_host_specializes_base_child_measure_reading_projects_via_child",
			src: `package P {
	part def Base {
		attribute x : Integer := 0;
		calc measure { out reading : Integer = 7; return : Integer = 7; }
	}
	part def Child :> Base {
		calc :>> measure { out reading : Integer = x; return : Integer = x; }
	}
	part def Run :> Base {
		part child : Child;
		attribute outv : Integer := 0;
		action work { assign outv := child.measure.reading; }
	}
}`,
			wantRead: "x",
			wantVia:  "child",
		},
		{
			name: "4_host_specializes_base_child_measure_bare_projects_via_child",
			src: `package P {
	part def Base {
		attribute x : Integer := 0;
		calc measure { out reading : Integer = 7; return : Integer = 7; }
	}
	part def Child :> Base {
		calc :>> measure { out reading : Integer = x; return : Integer = x; }
	}
	part def Run :> Base {
		part child : Child;
		attribute outv : Integer := 0;
		action work { assign outv := child.measure; }
	}
}`,
			wantRead: "x",
			wantVia:  "child",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(source.New("test.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("test.sysml", root)
			syms := idx.LookupQualified("P::Run::work")
			if len(syms) == 0 {
				t.Fatalf("P::Run::work not found")
			}
			graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if tc.wantStatic {
				if fp.Dynamic || hasPlace(fp.Reads, "shared") {
					t.Errorf("%s expected static footprint, got Dynamic=%v reads=%v", tc.name, fp.Dynamic, placeNames(fp.Reads))
				}
				return
			}
			if tc.wantDynamic {
				if !fp.Dynamic {
					t.Errorf("%s expected Dynamic=true, got Dynamic=false reads=%v", tc.name, placeNames(fp.Reads))
				}
				return
			}
			if fp.Dynamic {
				t.Errorf("%s expected precise non-Dynamic read %q, got Dynamic=true reads=%v", tc.name, tc.wantRead, placeNames(fp.Reads))
				return
			}
			if !hasPlace(fp.Reads, tc.wantRead) {
				t.Errorf("%s missed %q read (Dynamic=%v reads=%v)", tc.name, tc.wantRead, fp.Dynamic, placeNames(fp.Reads))
			}
			if tc.wantVia != "" {
				foundVia := false
				for _, r := range fp.Reads {
					if r.Name == tc.wantRead && r.Via != nil && r.Via.Name == tc.wantVia {
						foundVia = true
						break
					}
				}
				if !foundVia {
					t.Errorf("%s expected read %q with Via=%q, got reads=%+v", tc.name, tc.wantRead, tc.wantVia, fp.Reads)
				}
			}
		})
	}
}
