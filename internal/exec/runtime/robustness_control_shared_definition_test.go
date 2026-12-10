package runtime

import "testing"

// controlSharedDefinitionModel decides on an order-dependent value in Inner, each branch
// forking to a path through meet and a longer one past it; one and two both merge Inner's body.
const controlSharedDefinitionModel = `package test {
	private import ScalarValues::*;
	action def Inner {
		out x : Integer = 0;
		out seen : Integer = 0;
		first start then split;
		fork split;
		first split then a;
		first split then b;
		action a { assign x := 1; }
		action b { assign x := 2; }
		first a then sync;
		first b then sync;
		join sync;
		first sync then choose;
		decide choose;
		if x == 1 then low;
		if x == 2 then high;
		fork low;
		fork high;
		first low then lowPre;
		first low then lowEnd;
		first high then highPre;
		first high then highEnd;
		action lowPre;
		action highPre;
		first lowPre then meet;
		first highPre then meet;
		action meet { assign seen := 1; }
		action lowEnd;
		action highEnd;
		first lowEnd then lowLinger;
		first highEnd then highLinger;
		action lowLinger;
		action highLinger;
		first lowLinger then lowLast;
		first highLinger then highLast;
		action lowLast;
		action highLast;
		first lowLast then lowDone;
		first highLast then highDone;
		action lowDone;
		action highDone;
	}
	action def Outer {
		out later : Integer = 0;
		first start then one;
		action one : Inner { action extra; first meet then extra; }
		first one then two;
		action two : Inner {
			action extra;
			first meet then extra;
			action more;
			first extra then more;
			action most;
			first more then most;
			action last;
			first most then last;
		}
		first two then tail;
		action tail { assign later := 7; }
		first tail then done;
	}
	action def OuterOne {
		out later : Integer = 0;
		first start then one;
		action one : Inner { action extra; first meet then extra; }
		first one then tail;
		action tail { assign later := 7; }
		first tail then done;
	}
}`

func TestRuntimeRobustnessControlSharedDefinition(t *testing.T) {
	t.Run("a_decision_left_standing_marks_what_is_written_after_its_flow", func(t *testing.T) {
		testControlSharedDefinition(t, "OuterOne", 2, 2)
	})
	t.Run("a_node_of_the_second_performance_leaves_the_decision_of_the_first_standing", func(t *testing.T) {
		testControlSharedDefinition(t, "Outer", 4, 2)
	})
}

// testControlSharedDefinition runs the named action and checks its unresolved choice
// points and how many of them the value written after the performances stands on.
func testControlSharedDefinition(t *testing.T, action string, unresolved, later int) {
	t.Helper()
	m := parseExploreModel(t, controlSharedDefinitionModel)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	exec, err := ctx.CreateActionExecutor(m.action(t, action))
	if err != nil {
		t.Fatalf("CreateActionExecutor(%s): %v", action, err)
	}
	if err := runWithWatchdog(t, exec.RunToCompletion); err != nil {
		t.Fatalf("RunToCompletion: %v", err)
	}
	if got := FormatValue(soleElement(exec.Results()["later"])); got != "7" {
		t.Fatalf("later = %s, want 7", got)
	}
	if n := ctx.UnresolvedChoices(); n != unresolved {
		t.Errorf("unresolved choice points = %d, want %d", n, unresolved)
	}
	if n := ctx.OrderDependent("later"); n != later {
		t.Errorf("order-dependent later = %d choice points, want %d", n, later)
	}
}
