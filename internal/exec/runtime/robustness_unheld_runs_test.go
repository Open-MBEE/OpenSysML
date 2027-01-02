package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// unheldRunsModel: each behavior runs with no object standing for the run, or gets its first value
// through that object; each requirement is false once the behavior has run.
const unheldRunsModel = `package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;

	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	state def Machine { attribute x : Integer := 0; entry; then busy; state busy { entry action { assign x := 5; } } }

	requirement def OptionalRead { subject c : Optional; require constraint { isEmpty(c.run.x) or c.run.x <= 3 } }
	part def Optional { satisfy requirement sat : OptionalRead; action run : Run [0..1]; }

	requirement def OptionalCounted { subject c : Counted; require constraint { isEmpty(c.run) } }
	part def Counted { satisfy requirement sat : OptionalCounted; action run : Run [0..1]; }

	requirement def ManyCounted { subject c : ManyRuns; require constraint { size(c.run) == 0 } }
	part def ManyRuns { satisfy requirement sat : ManyCounted; action run : Run [0..*]; }

	requirement def ManyEmpty { subject c : Emptied; require constraint { isEmpty(c.run) } }
	part def Emptied { satisfy requirement sat : ManyEmpty; action run : Run [0..*]; }

	requirement def DerivedCounted { subject c : Deriving; require constraint { c.idle } }
	part def Deriving { satisfy requirement sat : DerivedCounted; action run : Run [0..*]; attribute idle : Boolean = isEmpty(run); }

	requirement def RunTwice { subject c : Again; require constraint { size(c.run) <= 1 } }
	part def Again {
		satisfy requirement sat : RunTwice;
		action run : Run [0..*];
		action twice { first start; then action one { perform run; } then action two { perform run; } then done; }
	}

	requirement def OptionalMachine { subject c : Stating; require constraint { isEmpty(c.run.x) or c.run.x <= 3 } }
	part def Stating { satisfy requirement sat : OptionalMachine; state run : Machine [0..1]; }

	requirement def MachineCounted { subject c : StatesCounted; require constraint { size(c.run) == 0 } }
	part def StatesCounted { satisfy requirement sat : MachineCounted; state run : Machine [0..*]; }

	requirement def FirstWrite { subject c : Writing; require constraint { c.clear } }
	part def Writing {
		satisfy requirement sat : FirstWrite;
		attribute clear : Boolean := true;
		action run {
			attribute y : Integer [0..1];
			first start;
			then action set { assign run.y := 5; }
			then action copy { assign clear := isEmpty(y); }
			then done;
		}
	}

	requirement def FirstStateWrite { subject c : StateWriting; require constraint { c.clear } }
	part def StateWriting {
		satisfy requirement sat : FirstStateWrite;
		attribute clear : Boolean := true;
		state run {
			attribute y : Integer [0..1];
			entry;
			then busy;
			state busy { entry action { first start; then action set { assign run.y := 5; } then action copy { assign clear := isEmpty(y); } then done; } }
		}
	}

	requirement def HeldRead { subject c : Holder; require constraint { isEmpty(c.held.run.x) or c.held.run.x <= 3 } }
	part def Idle { action run : Run [0..1]; }
	part def Holder {
		satisfy requirement sat : HeldRead;
		part held : Idle;
		action run { first start; then perform held.run; then done; }
	}
}`

// TestRuntimeRobustnessUnheldRuns checks that no search reports clean a satisfied requirement
// false of what a run holds, where no object of the feature's own making stands for the run.
func TestRuntimeRobustnessUnheldRuns(t *testing.T) {
	m := parseLibraryModel(t, unheldRunsModel)
	for _, tc := range []struct {
		object, run string
		state       bool
		want        CheckVerdict
	}{
		{"Optional", "Optional::run", false, CheckViolation},
		{"Counted", "Counted::run", false, CheckViolation},
		{"ManyRuns", "ManyRuns::run", false, CheckViolation},
		{"Emptied", "Emptied::run", false, CheckViolation},
		{"Deriving", "Deriving::run", false, CheckViolation},
		// The second run replaces the ended first, which is then not counted: one or more have run.
		{"Again", "Again::twice", false, CheckUnevaluated},
		{"Stating", "Stating::run", true, CheckViolation},
		{"StatesCounted", "StatesCounted::run", true, CheckViolation},
		{"Writing", "Writing::run", false, CheckViolation},
		{"StateWriting", "StateWriting::run", true, CheckViolation},
		{"Holder", "Holder::run", false, CheckViolation},
	} {
		t.Run(tc.object, func(t *testing.T) {
			searchUnheldRun(t, m, tc.object, tc.run, tc.state, tc.want)
		})
	}
}

// TestRuntimeRobustnessSubsettedRuns checks that a condition on what both a run and a feature
// subsetting its feature hold is not evaluated, for that reason, in whatever order it reads them.
func TestRuntimeRobustnessSubsettedRuns(t *testing.T) {
	behaviors := map[string]string{
		"action": "def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }",
		"state":  "def Run { attribute x : Integer := 0; entry; then busy; state busy { entry action { assign x := 5; } } }",
	}
	for _, kind := range []string{"action", "state"} {
		for name, condition := range map[string]string{
			"alone":                  "c.run.x <= 3",
			"before_the_subsetter":   "c.run.x <= 3 and c.s.x >= 0",
			"after_the_subsetter":    "c.s.x >= 0 and c.run.x <= 3",
			"count_then_value":       "c.s.x >= 0 and (size(c.run) >= 0 and c.run.x <= 3)",
			"count_before_subsetter": "(size(c.run) >= 0 and c.run.x <= 3) and c.s.x >= 0",
			"value_then_count":       "c.s.x >= 0 and (c.run.x <= 3 and size(c.run) >= 0)",
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	%[1]s %[2]s
	requirement def Limit { subject c : Subsetted; require constraint { %[3]s } }
	part def Subsetted { satisfy requirement sat : Limit; %[1]s run : Run [0..*]; %[1]s s : Run :> run; }
}`, kind, behaviors[kind], condition))
				searchUnheldRun(t, m, "Subsetted", "Subsetted::run", kind == "state", CheckUnevaluated, "operator '<=' is not defined for a sequence")
			})
		}
	}
}

// TestRuntimeRobustnessCountedRuns checks what size answers as runs follow one another, on the
// object and on the one its image makes: exact until a run replaces an ended one.
func TestRuntimeRobustnessCountedRuns(t *testing.T) {
	m := parseLibraryModel(t, unheldRunsModel)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	self, err := ctx.Instantiate(lookupOne(t, m.idx, "test::ManyRuns"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1", UndeterminedText} {
		// The requirement the run makes false is not what is judged here.
		_, _ = ctx.ExecuteActionPerformedBy(lookupOne(t, m.idx, "test::ManyRuns::run"), self, nil)
		image, err := ctx.Image(self)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := m.fresh()
		if err != nil {
			t.Fatal(err)
		}
		if err := image.Materialize(dst); err != nil {
			t.Fatal(err)
		}
		made, _ := dst.Instance(self.ID)
		const size = "SequenceFunctions::size(run)"
		if here, got := FormatValue(mustEvalOn(t, ctx, self, size)), FormatValue(mustEvalOn(t, dst, made, size)); here != want || got != want {
			t.Errorf("size(run) = %s, in the image's object %s, want %s", here, got, want)
		}
	}
}

// TestRuntimeRobustnessRunsBesideSubsetters checks that a feature counts a run and the objects its
// subsetters hold, up to its upper bound, on an object made to be read as on one made to run.
func TestRuntimeRobustnessRunsBesideSubsetters(t *testing.T) {
	m := parseLibraryModel(t, `package test {
	private import ScalarValues::*;
	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	part def Reader;
	part def Open { action run : Run [0..*]; action s : Run :> run; }
	part def Full { action run : Run [2]; action s : Run :> run; action u : Run :> run; }
	part anOpen : Open;
	part aFull : Full;
}`)
	for _, c := range []struct{ part, def, values string }{
		{"test::anOpen", "test::Open", "[0, 5]"},
		{"test::aFull", "test::Full", ""},
	} {
		for _, read := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/read=%t", c.part, read), func(t *testing.T) {
				ctx, err := m.fresh()
				if err != nil {
					t.Fatal(err)
				}
				var self *Instance
				if read {
					reader, err := ctx.Instantiate(lookupOne(t, m.idx, "test::Reader"))
					if err != nil {
						t.Fatal(err)
					}
					id, _ := mustEvalOn(t, ctx, reader, c.part).Object()
					self, _ = ctx.Instance(id)
				} else if self, err = ctx.Instantiate(lookupOne(t, m.idx, c.part)); err != nil {
					t.Fatal(err)
				}
				if _, err := ctx.ExecuteActionPerformedBy(lookupOne(t, m.idx, c.def+"::run"), self, nil); err != nil {
					t.Fatal(err)
				}
				if got := FormatValue(mustEvalOn(t, ctx, self, "SequenceFunctions::size("+c.part+".run)")); got != "2" {
					t.Errorf("size(run) = %s, want 2", got)
				}
				if got := FormatValue(mustEvalOn(t, ctx, self, c.part+".run.x")); c.values != "" && got != c.values {
					t.Errorf("run.x = %s, want %s", got, c.values)
				}
			})
		}
	}
}

// TestRuntimeRobustnessRunsAgainstTheBound checks that a run beside subsetters that fill the
// declared multiplicity adds no value, and that more runs or subsetters than it admits are told.
func TestRuntimeRobustnessRunsAgainstTheBound(t *testing.T) {
	const two, three = "action s : Run :> run; action u : Run :> run;", "action s : Run :> run; action u : Run :> run; action v : Run :> run;"
	const clean, violated, open = CheckExhaustive, CheckViolation, CheckUnevaluated
	for _, tc := range []struct {
		name, features, condition, performed string
		want                                 CheckVerdict
	}{
		{"exact/run", "action run : Run [2];" + two, "size(c.run) <= 2", "run", clean},
		{"exact/count", "action run : Run [2];" + two, "size(c.run) == 2", "run", clean},
		{"exact/values", "action run : Run [2];" + two, "size(c.run.x) == 2", "run", clean},
		{"exact/all", "action run : Run [2];" + two, "size(c.run) <= 2 and size(c.run.x) <= 2", "run s u", clean},
		{"exact/too_many", "action run : Run [2];" + three, "size(c.run) <= 2", "run", violated},
		{"exact/value", "action run : Run [2];" + two, "c.run.x->ControlFunctions::forAll { in v : Integer; v <= 3 }", "run", violated},
		{"exact/compared", "action run : Run [2];" + two, "c.run.x <= 3", "run", open},
		{"some/run", "action run : Run [1..2];" + two, "size(c.run) <= 2", "run", clean},
		{"some/all", "action run : Run [1..2];" + two, "size(c.run) <= 2", "run s u", clean},
		{"some/too_many", "action run : Run [1..2];" + three, "size(c.run) <= 2", "run", violated},
		{"up_to/run", "action run : Run [0..2];" + two, "size(c.run) <= 2", "run", clean},
		{"up_to/all", "action run : Run [0..2];" + two, "size(c.run) <= 2", "run s u", clean},
		{"up_to/too_many", "action run : Run [0..2];" + three, "size(c.run) <= 2", "run", violated},
		{"up_to/room", "action run : Run [0..2]; action s : Run :> run;", "size(c.run) <= 1", "run", violated},
		{"any/run", "action run : Run [0..*]; action s : Run :> run;", "size(c.run) == 2", "run", violated},
		{"any/counted", "action run : Run [0..*]; action s : Run :> run;", "size(c.run) >= 1", "run", clean},
		{"any/all", "action run : Run [0..*]; action s : Run :> run;", "size(c.run) <= 1", "run s", violated},
		{"two_or_more", "action run : Run [2..*];" + two, "size(c.run) <= 2", "run", violated},
		{"one/run", "action run : Run [1];", "size(c.run) == 1", "run", clean},
		{"optional/run", "action run : Run [0..1]; action s : Run [0..1] :> run;", "size(c.run) <= 1", "run", clean},
		{"optional/all", "action run : Run [0..1]; action s : Run :> run;", "size(c.run) <= 1", "run s", clean},
		{"exact/counts_three", "action run : Run [2];" + three, "size(c.run) == 3", "run s u v", clean},
		{"two_or_more/all", "action run : Run [2..*];" + two, "size(c.run) <= 2", "run s u", violated},
		{"redefined/run", "action :>> run : Run [2];" + two, "size(c.run) == 2", "run", clean},
		{"redefined/all", "action :>> run : Run [2];" + two, "size(c.run) == 2", "run s u", clean},
		{"redefined/renamed", "action r :>> run : Run [2]; action s : Run :> r; action u : Run :> r;", "size(c.r) == 2", "r", clean},
	} {
		for _, order := range []string{"sequential", "parallel"} {
			t.Run(tc.name+"/"+order, func(t *testing.T) {
				general := ""
				if strings.Contains(tc.features, ":>> run") {
					general = ":> General"
				}
				m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	part def General { action run : Run [0..*]; }
	requirement def Limit { subject c : C; require constraint { %s } }
	part def C %s { satisfy requirement sat : Limit; action go { %s } %s }
}`, tc.condition, general, performingAll(order, strings.Fields(tc.performed)), tc.features))
				searchUnheldRun(t, m, "C", "C::go", false, tc.want)
			})
		}
	}
}

// performingAll is the body of an action performing each of names, in sequence or in parallel.
func performingAll(order string, names []string) string {
	var b strings.Builder
	if order == "sequential" {
		b.WriteString("first start; ")
		for _, name := range names {
			fmt.Fprintf(&b, "then action p_%[1]s { perform %[1]s; } ", name)
		}
		return b.String() + "then done;"
	}
	b.WriteString("first start; then fork f; ")
	for _, name := range names {
		fmt.Fprintf(&b, "action p_%[1]s { perform %[1]s; } first f then p_%[1]s; first p_%[1]s then j; ", name)
	}
	return b.String() + "join j; then done;"
}

// TestRuntimeRobustnessUnsetOutputsOfRuns checks that what a run has not written yet counts as many
// values as it declares, as on an object, and that a condition on the value itself stays unevaluated.
func TestRuntimeRobustnessUnsetOutputsOfRuns(t *testing.T) {
	const two = "run : Run [2]; BEHAVIOR s : Run :> run; BEHAVIOR u : Run :> run;"
	for _, tc := range []struct {
		name, output, features, condition string
		want                              CheckVerdict
	}{
		{"alone", "[2]", "run : Run;", "size(c.run.y) == 2", CheckExhaustive},
		{"alone/one", "[1]", "run : Run;", "notEmpty(c.run.y) and size(c.run.y) == 1", CheckExhaustive},
		{"alone/wrong", "[2]", "run : Run;", "size(c.run.y) == 1", CheckViolation},
		{"alone/value", "[2]", "run : Run;", "includes(c.run.y, 2)", CheckViolation},
		{"optional/value", "[2]", "run : Run [0..1];", "includes(c.run.y, 2)", CheckUnevaluated},
		{"filled", "[2]", two, "size(c.run.y) == 4", CheckExhaustive},
		{"filled/wrong", "[2]", two, "size(c.run.y) == 3", CheckViolation},
		{"room", "[2]", "run : Run [0..*]; BEHAVIOR s : Run :> run;", "size(c.run.y) == 2 or size(c.run.y) == 4", CheckExhaustive},
	} {
		for behavior, body := range map[string]string{
			"action": "first start; then action raise { assign y := (1, 2); } then done;",
			"state":  "entry; then idle; state idle; transition first idle do assign y := (1, 2) then busy; state busy;",
		} {
			t.Run(tc.name+"/"+behavior, func(t *testing.T) {
				if tc.output == "[1]" {
					body = strings.Replace(body, "(1, 2)", "2", 1)
				}
				m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	%[1]s def Run { attribute y : Integer %[2]s; %[3]s }
	requirement def Limit { subject c : C; require constraint { %[4]s } }
	part def C { satisfy requirement sat : Limit; %[1]s %[5]s }
}`, behavior, tc.output, body, tc.condition, strings.ReplaceAll(tc.features, "BEHAVIOR", behavior)))
				searchUnheldRun(t, m, "C", "C::run", behavior == "state", tc.want)
			})
		}
	}
}

// TestRuntimeRobustnessOpenOutputsOfRuns checks that an unwritten attribute of an open multiplicity counts the fewest
// values it declares, and that such an output's count is any its bounds allow (KerML 1.0 §7.4.12), so violated outside them.
func TestRuntimeRobustnessOpenOutputsOfRuns(t *testing.T) {
	for _, features := range []struct {
		name, declared string
		before, after  int // the values of run
	}{
		{"alone", "action run : Run;", 1, 1},
		{"filled", "action run : Run [2]; action s : Run :> run; action u : Run :> run;", 2, 2},
		{"room", "action run : Run [0..*]; action s : Run :> run;", 1, 2},
	} {
		for _, open := range []struct {
			output       string
			fewest, most int // most is -1 where the output has no upper bound
		}{{"[1..3]", 1, 3}, {"[0..1]", 0, 1}, {"[*]", 0, -1}, {"[2..*]", 2, -1}} {
			output, fewest := open.output, open.fewest
			outside := func(size, runs int) bool {
				return size < fewest*runs || open.most >= 0 && size > open.most*runs
			}
			for _, direction := range []string{"", "out "} {
				for _, size := range []int{0, 1, 2, 4} {
					t.Run(fmt.Sprintf("%s/%s%s/%d", features.name, direction, output, size), func(t *testing.T) {
						m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	action def Run { %sattribute y : Integer %s; first start; then done; }
	requirement def Limit { subject c : C; require constraint { size(c.run.y) == %d } }
	part def C { satisfy requirement sat : Limit; action go { first start; then action p { perform run; } then done; } %s }
}`, direction, output, size, features.declared))
						switch {
						case direction != "" && (outside(size, features.before) || outside(size, features.after)):
							searchUnheldRun(t, m, "C", "C::go", false, CheckViolation)
						case direction != "":
							searchUnheldRun(t, m, "C", "C::go", false, CheckUnevaluated, "run.y has no value in the model")
						case size == fewest*features.before && size == fewest*features.after:
							searchUnheldRun(t, m, "C", "C::go", false, CheckExhaustive)
						default:
							searchUnheldRun(t, m, "C", "C::go", false, CheckViolation)
						}
					})
				}
			}
		}
	}
}

// TestRuntimeRobustnessBoundedOutputCounts checks that a condition on the count of an output no run writes is decided
// where every count its bounds allow answers alike, and not evaluated otherwise (KerML 1.0 §7.4.12).
func TestRuntimeRobustnessBoundedOutputCounts(t *testing.T) {
	for _, tc := range []struct {
		output, condition string
		want              CheckVerdict
	}{
		{"[1..3]", "size(c.run.y) == 4", CheckViolation},
		{"[1..3]", "size(c.run.y) == 0", CheckViolation},
		{"[1..3]", "size(c.run.y) > 3", CheckViolation},
		{"[1..3]", "size(c.run.y) < 1", CheckViolation},
		{"[1..3]", "size(c.run.y) != 2", CheckUnevaluated},
		{"[1..3]", "4 == size(c.run.y)", CheckViolation},
		{"[1..3]", "3 < size(c.run.y)", CheckViolation},
		{"[2..*]", "size(c.run.y) < 2", CheckViolation},
		{"[2..*]", "size(c.run.y) == 1", CheckViolation},
		{"[2..*]", "size(c.run.y) <= 1", CheckViolation},
		{"[1..3]", "size(c.run.y) >= 1", CheckExhaustive},
		{"[1..3]", "size(c.run.y) <= 3", CheckExhaustive},
		{"[1..3]", "size(c.run.y) != 4", CheckExhaustive},
		{"[1..3]", "size(c.run.y) > 0", CheckExhaustive},
		{"[1..3]", "size(c.run.y) < 4", CheckExhaustive},
		{"[1..3]", "1 <= size(c.run.y)", CheckExhaustive},
		{"[1..3]", "size(c.run.y) >= 1 and size(c.run.y) <= 3", CheckExhaustive},
		{"[2..*]", "size(c.run.y) >= 2", CheckExhaustive},
		{"[2..*]", "size(c.run.y) > 1", CheckExhaustive},
		{"[1..3]", "size(c.run.y) == 1", CheckUnevaluated},
		{"[1..3]", "size(c.run.y) == 2", CheckUnevaluated},
		{"[1..3]", "size(c.run.y) == 3", CheckUnevaluated},
		{"[1..3]", "size(c.run.y) >= 2", CheckUnevaluated},
		{"[1..3]", "size(c.run.y) < 3", CheckUnevaluated},
		{"[2..*]", "size(c.run.y) == 2", CheckUnevaluated},
		{"[2..*]", "size(c.run.y) > 2", CheckUnevaluated},
		{"[2..*]", "size(c.run.y) <= 5", CheckUnevaluated},
		{"[0..1]", "isEmpty(c.run.y)", CheckUnevaluated},
		{"[0..1]", "notEmpty(c.run.y)", CheckUnevaluated},
		{"[0..1]", "size(c.run.y) <= 1", CheckExhaustive},
		{"[0..1]", "size(c.run.y) == 2", CheckViolation},
		{"[0..*]", "isEmpty(c.run.y)", CheckUnevaluated},
		{"[0..*]", "notEmpty(c.run.y)", CheckUnevaluated},
		{"[0..*]", "size(c.run.y) >= 0", CheckExhaustive},
		{"[1..*]", "isEmpty(c.run.y)", CheckViolation},
		{"[1..*]", "notEmpty(c.run.y)", CheckExhaustive},
		{"[1..3]", "isEmpty(c.run.y)", CheckViolation},
		{"[1..3]", "notEmpty(c.run.y)", CheckExhaustive},
	} {
		t.Run(tc.output+"/"+tc.condition, func(t *testing.T) {
			m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	action def Run { out attribute y : Integer %s; first start; then done; }
	requirement def Limit { subject c : C; require constraint { %s } }
	part def C { satisfy requirement sat : Limit; action go { first start; then action p { perform run; } then done; } action run : Run; }
}`, tc.output, tc.condition))
			if tc.want == CheckUnevaluated {
				searchUnheldRun(t, m, "C", "C::go", false, tc.want, "run.y has no value in the model")
				return
			}
			searchUnheldRun(t, m, "C", "C::go", false, tc.want)
		})
	}
}

// TestRuntimeRobustnessUnwrittenAttributesOfRuns checks that an attribute no run writes is read through to its
// members, and holds what the attributes subsetting it do, whether or not an object stands for the run.
func TestRuntimeRobustnessUnwrittenAttributesOfRuns(t *testing.T) {
	const (
		nested    = "attribute p : Pair;"
		subsetted = "attribute o : Integer [0..1]; attribute m : Integer [0..1] :> o; attribute v : Integer :> m = 5;"
		written   = "attribute o : Integer [0..1]; attribute v : Integer :> o = z;"
		parameter = "out attribute o : Integer [0..1]; attribute v : Integer :> o = 5;"
		short     = "attribute o : Integer [3]; attribute v : Integer :> o = 5;"
		several   = "attribute o : Wide [0..*]; attribute v : Pair :> o; attribute w : Pair :> o;"
		deep      = "attribute o : Pair [0..*]; attribute v : Pair :> o; attribute w : Pair :> o; attribute x : Pair :> o;"
		redefined = "KIND def Sub :> Run { attribute :>> o : Pair [2]; attribute v : Pair :> o; } "
		filled    = "KIND run : Run [2]; KIND s : Run :> run; KIND u : Run :> run;"
		room      = "KIND run : Run [0..*]; KIND s : Run :> run;"
	)
	for _, tc := range []struct {
		name, attributes, features, condition string
		want                                  CheckVerdict
	}{
		{"nested/alone", nested, "KIND run : Run;", "size(c.run.p.a) == 2", CheckExhaustive},
		{"nested/optional", nested, "KIND run : Run [0..1];", "size(c.run.p.a) == 2", CheckExhaustive},
		{"nested/optional/wrong", nested, "KIND run : Run [0..1];", "size(c.run.p.a) == 1", CheckViolation},
		{"nested/filled", nested, filled, "size(c.run.p.a) == 4", CheckExhaustive},
		{"nested/room", nested, room, "size(c.run.p.a) == 4", CheckExhaustive},
		{"nested/any", nested, "KIND run : Run [0..*];", "size(c.run.p.a) == 2", CheckExhaustive},
		{"nested/any/wrong", nested, "KIND run : Run [0..*];", "size(c.run.p.a) == 1", CheckViolation},
		{"nested/twice/optional", nested, "KIND run : Run [0..1];", "size(c.run.p.q.a) == 2", CheckExhaustive},
		{"nested/twice/filled", nested, filled, "size(c.run.p.q.a) == 4", CheckExhaustive},
		{"subsetted/once/filled", "attribute o : Integer [0..1]; attribute v : Integer :> o = 5;", filled, "size(c.run.o) == 2", CheckExhaustive},
		{"subsetted/any/optional", "attribute o : Integer [0..*]; attribute v : Integer :> o := 5;", "KIND run : Run [0..1];", "isEmpty(c.run.o)", CheckViolation},
		{"subsetted/several/alone", "attribute o : Integer [1..3]; attribute v : Integer [2] :> o = (5, 6);", "KIND run : Run;", "size(c.run.o) == 2", CheckExhaustive},
		{"written/any/alone", "attribute o : Integer [0..*]; attribute v : Integer :> o = z;", "KIND run : Run;", "includes(c.run.o, 0)", CheckViolation},
		{"subsetted/alone", subsetted, "KIND run : Run;", "size(c.run.o) == 1 and includes(c.run.o, 5)", CheckExhaustive},
		{"subsetted/optional", subsetted, "KIND run : Run [0..1];", "size(c.run.o) == 1 and includes(c.run.o, 5)", CheckExhaustive},
		{"subsetted/optional/wrong", subsetted, "KIND run : Run [0..1];", "isEmpty(c.run.o)", CheckViolation},
		{"subsetted/filled", subsetted, filled, "size(c.run.o) == 2", CheckExhaustive},
		{"subsetted/room", subsetted, room, "size(c.run.o) == 2", CheckExhaustive},
		{"written/alone", written, "KIND run : Run;", "includes(c.run.o, 0) or includes(c.run.o, 1)", CheckExhaustive},
		{"written/alone/wrong", written, "KIND run : Run;", "includes(c.run.o, 0)", CheckViolation},
		{"written/optional", written, "KIND run : Run [0..1];", "includes(c.run.o, 0) or includes(c.run.o, 1)", CheckExhaustive},
		{"written/optional/wrong", written, "KIND run : Run [0..1];", "includes(c.run.o, 0)", CheckViolation},
		{"parameter/optional", parameter, "KIND run : Run [0..1];", "size(c.run.o) == 1", CheckExhaustive},
		{"short/optional", short, "KIND run : Run [0..1];", "size(c.run.o) == 3 and includes(c.run.o, 5)", CheckExhaustive},
		{"short/optional/wrong", short, "KIND run : Run [0..1];", "size(c.run.o) == 1", CheckViolation},
		{"several/nested/filled", several, filled, "size(c.run.o.a) == 8", CheckExhaustive},
		{"several/nested/filled/wrong", several, filled, "size(c.run.o.a) == 4", CheckViolation},
		{"several/nested/optional", several, "KIND run : Run [0..1];", "size(c.run.o.a) == 4", CheckExhaustive},
		{"several/nested/short/filled", "attribute o : Pair [2]; attribute v : Pair :> o;", filled, "size(c.run.o.a) == 8", CheckExhaustive},
		{"several/nested/short/optional", "attribute o : Pair [2]; attribute v : Pair :> o;", "KIND run : Run [0..1];", "size(c.run.o.a) == 4", CheckExhaustive},
		{"several/nested/twice/filled", deep, filled, "size(c.run.o.q.a) == 12", CheckExhaustive},
		{"several/nested/twice/optional", deep, "KIND run : Run [0..1];", "size(c.run.o.q.a) == 6", CheckExhaustive},
		{"several/nested/redefined/filled", "attribute o : Pair [2];", redefined + "KIND run : Sub [2]; KIND s : Sub :> run; KIND u : Sub :> run;", "size(c.run.o.a) == 8", CheckExhaustive},
		{"several/nested/redefined/optional", "attribute o : Pair [2];", redefined + "KIND run : Sub [0..1];", "size(c.run.o.a) == 4", CheckExhaustive},
		{"unbound/out/alone", "attribute o : Integer [2]; out attribute w : Integer [0..1] :> o;", "KIND run : Run;", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/out/filled", "attribute o : Integer [2]; out attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 4", CheckExhaustive},
		{"unbound/out/filled/wrong", "attribute o : Integer [2]; out attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 2", CheckViolation},
		{"unbound/out/optional", "attribute o : Integer [2]; out attribute w : Integer [0..1] :> o;", "KIND run : Run [0..1];", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/out/valued/filled", "attribute o : Integer [1..3]; out attribute w : Integer [0..1] :> o; attribute v : Integer :> o = 5;", filled, "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/out/any/filled", "attribute o : Integer [0..*]; out attribute w : Integer [0..1] :> o;", filled, "isEmpty(c.run.o)", CheckExhaustive},
		{"unbound/in/alone", "attribute o : Integer [2]; in attribute w : Integer [0..1] :> o;", "KIND run : Run;", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/in/filled", "attribute o : Integer [2]; in attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 4", CheckExhaustive},
		{"unbound/in/filled/wrong", "attribute o : Integer [2]; in attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 2", CheckViolation},
		{"unbound/in/optional", "attribute o : Integer [2]; in attribute w : Integer [0..1] :> o;", "KIND run : Run [0..1];", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/in/valued/filled", "attribute o : Integer [1..3]; in attribute w : Integer [0..1] :> o; attribute v : Integer :> o = 5;", filled, "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/in/any/filled", "attribute o : Integer [0..*]; in attribute w : Integer [0..1] :> o;", filled, "isEmpty(c.run.o)", CheckExhaustive},
		{"unbound/inout/alone", "attribute o : Integer [2]; inout attribute w : Integer [0..1] :> o;", "KIND run : Run;", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/inout/filled", "attribute o : Integer [2]; inout attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 4", CheckExhaustive},
		{"unbound/inout/filled/wrong", "attribute o : Integer [2]; inout attribute w : Integer [0..1] :> o;", filled, "size(c.run.o) == 2", CheckViolation},
		{"unbound/inout/optional", "attribute o : Integer [2]; inout attribute w : Integer [0..1] :> o;", "KIND run : Run [0..1];", "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/inout/valued/filled", "attribute o : Integer [1..3]; inout attribute w : Integer [0..1] :> o; attribute v : Integer :> o = 5;", filled, "size(c.run.o) == 2", CheckExhaustive},
		{"unbound/inout/any/filled", "attribute o : Integer [0..*]; inout attribute w : Integer [0..1] :> o;", filled, "isEmpty(c.run.o)", CheckExhaustive},
		{"unbound/many/optional", "attribute o : Integer [2]; out attribute w : Integer [*] :> o;", "KIND run : Run [0..1];", "size(c.run.o) == 2", CheckExhaustive},
	} {
		for behavior, body := range map[string]string{
			"action": "first start; then action raise { assign z := 1; } then done;",
			"state":  "entry; then busy; state busy { entry action { assign z := 1; } }",
		} {
			t.Run(tc.name+"/"+behavior, func(t *testing.T) {
				m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	attribute def Wide { attribute a : Integer [0..*]; }
	attribute def Pair :> Wide { attribute :>> a : Integer [2]; attribute q : Box; }
	attribute def Box { attribute a : Integer [2]; }
	%[1]s def Run { attribute z : Integer := 0; %[2]s %[3]s }
	requirement def Limit { subject c : C; require constraint { %[4]s } }
	part def C { satisfy requirement sat : Limit; %[5]s }
}`, behavior, tc.attributes, body, tc.condition, strings.ReplaceAll(tc.features, "KIND", behavior)))
				searchUnheldRun(t, m, "C", "C::run", behavior == "state", tc.want)
			})
		}
	}
}

// searchUnheldRun checks that check answers want of run performed by an object of part, and
// that explore agrees; reasons are what each says where the satisfaction was not evaluated.
func searchUnheldRun(t *testing.T, m *exploreModel, object, behavior string, state bool, want CheckVerdict, reasons ...string) {
	t.Helper()
	part, run := lookupOne(t, m.idx, "test::"+object), lookupOne(t, m.idx, "test::"+behavior)
	start := performedBy(part, run)
	if state {
		start = func(ctx *Context) (*Invocation, error) {
			self, err := ctx.Instantiate(part)
			if err != nil {
				return nil, err
			}
			exec, err := ctx.CreateStateExecutorFor(run, self)
			if err != nil {
				return nil, err
			}
			return &Invocation{States: []*StateExecutor{exec}}, nil
		}
	}
	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, unreduced(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Verdict != want {
		t.Errorf("check: %s, want %s", report.Status(), want)
	}
	// A machine explored with no advance is only started.
	x, err := Explore(context.Background(), mustPolicy(t, "explore"), m.fresh, func(ctx *Context) (Outcome, error) {
		inv, err := start(ctx)
		if err != nil {
			return Outcome{}, err
		}
		for _, exec := range inv.Actions {
			if err := exec.RunToCompletion(); err != nil {
				return Outcome{}, err
			}
		}
		return inv.Outcome(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if failed := x.FailedLinearizations() != 0; failed != (want == CheckViolation) || (!failed && x.Complete() != (want == CheckExhaustive)) {
		t.Errorf("explore: failed %v, complete %v, want what check answers: %s", failed, x.Complete(), want)
	}
	for _, reason := range reasons {
		for engine, unevaluated := range map[string][]string{"check": report.Unevaluated, "explore": x.Unevaluated} {
			if !strings.Contains(strings.Join(unevaluated, "; "), reason) {
				t.Errorf("%s: not evaluated for %q, want %q", engine, unevaluated, reason)
			}
		}
	}
}
