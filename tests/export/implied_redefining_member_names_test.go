package export_test

import (
	"strings"
	"testing"
)

// turtleBlock is the block of subject in turtle, "" where it has none.
func turtleBlock(turtle []byte, subject string) string {
	for _, block := range strings.Split(string(turtle), "\n\n") {
		if strings.HasPrefix(block, subject+"\n") || strings.HasPrefix(block, subject+" ") {
			return block
		}
	}
	return ""
}

// wantImpliedMemberNames checks that the Turtle and the api-json of src each state, for every member, its name
// and the same memberName on the membership owning it, declared by neither.
func wantImpliedMemberNames(t *testing.T, src string, want map[string]string) {
	t.Helper()
	turtle := roundTripsExactly(t, src)
	elements := apiJSONOf(t, src)
	for member, name := range want {
		for subject, property := range map[string]string{member: "name", member + "_om": "memberName"} {
			block := turtleBlock(turtle, subject)
			if block == "" {
				t.Errorf("no block for %s", subject)
				continue
			}
			if !strings.Contains(block, "sysml:"+property+` "`+name+`"`) {
				t.Errorf("%s lacks sysml:%s %q\n%s", subject, property, name, block)
			}
			if strings.Contains(block, "sysml:declaredName") {
				t.Errorf("%s declares a name the notation does not write\n%s", subject, block)
			}
			_, id, _ := strings.Cut(subject, ":")
			element, ok := elements[id]
			if !ok {
				t.Errorf("the api-json has no element %s", id)
				continue
			}
			if got := element[property]; got != name {
				t.Errorf("api-json %s: %s = %v, want %q", id, property, got, name)
			}
			if declared := element["declaredName"]; declared != nil {
				t.Errorf("api-json %s declares the name %v the notation does not write", id, declared)
			}
		}
	}
}

// TestTransitionImpliedMembersStateTheirEffectiveNames: a transition's link parameter and its transitionLink
// are named by the TransitionPerformance features they redefine (KerML 8.3.3.3.4), as the model reflects them.
func TestTransitionImpliedMembersStateTheirEffectiveNames(t *testing.T) {
	t.Parallel()
	src := `package P {
	state def S {
		state a;
		state b;
		transition t first a then b;
	}
}
`
	wantImpliedMemberNames(t, src, map[string]string{
		"elmt:P__S__t_linkparam":      "transitionLinkSource",
		"elmt:P__S__t_transitionlink": "transitionLink",
	})
}

// TestExpressionImpliedParametersStateTheirEffectiveNames: the parameters an expression implies are named by
// the parameters of its function they redefine, and its result by Expression::result.
func TestExpressionImpliedParametersStateTheirEffectiveNames(t *testing.T) {
	t.Parallel()
	src := `package Q0 {
	calc def C {
		in a;
		in b;
		return r = a + b;
	}
}
`
	wantImpliedMemberNames(t, src, map[string]string{
		"expr:Q0__C__r_pvalue_pin0":     "x",
		"expr:Q0__C__r_pvalue_pin1":     "y",
		"expr:Q0__C__r_pvalue_pout":     "result",
		"expr:Q0__C__r_pvalue_pa0_pout": "result",
		"expr:Q0__C__r_pvalue_pa1_pout": "result",
	})
}

// TestBareSendOwnsNoEmptyPayloadParameter: a send whose head states no message, `via` or `to` owns only the
// parameters its body declares (SysML.xtext SendNode), so the payload its body declares is the one named payload.
func TestBareSendOwnsNoEmptyPayloadParameter(t *testing.T) {
	t.Parallel()
	src := `package S {
    part monitor {
        action sendReadingTo {
            in part destination;
            action sendReading send {
                in payload;
                in sender = monitor;
                in receiver = destination;
            }
            flow destination to sendReading.payload;
        }
    }
}
`
	roundTripsExactly(t, src)
	elements := apiJSONOf(t, src)
	send := elements["S__monitor__sendReadingTo__sendReading"]
	if send == nil {
		t.Fatal("the api-json has no send action")
	}
	owned, _ := send["ownedFeature"].([]any)
	if len(owned) != 3 {
		t.Errorf("the send owns %d features, want the three its body declares: %v", len(owned), owned)
	}
	payload := elements["S__monitor__sendReadingTo__sendReading__payload"]
	if want := "S::monitor::sendReadingTo::sendReading::payload"; payload["qualifiedName"] != want {
		t.Errorf("the declared payload's qualifiedName = %v, want %q", payload["qualifiedName"], want)
	}
}

// An invocation's result takes its name from the result of the function invoked, the first feature it redefines.
func TestInvocationResultStatesTheFunctionResultName(t *testing.T) {
	t.Parallel()
	src := `package I {
    calc def F {
        in o;
        return verdict;
    }
    attribute v = F(1);
}
`
	wantImpliedMemberNames(t, src, map[string]string{
		"expr:I__v_pvalue_pin0": "o",
		"expr:I__v_pvalue_pout": "verdict",
	})
}

// A send that declares an element id still mints its argument parameters off its qualified name, and they are
// named by the SendAction parameters they redefine like any other send's.
func TestIdentifiedSendArgumentsStateTheirEffectiveNames(t *testing.T) {
	t.Parallel()
	src := `package E {
	private import IdentityMetadata::*;
	part def M {
		port p;
	}
	part m : M {
		action a {
			action s send 1 via p {
				@ElementId { id = "11111111-1111-4111-8111-111111111111"; }
			}
		}
	}
}
`
	wantImpliedMemberNames(t, src, map[string]string{
		"elmt:E__m__a__s___400": "payload",
		"elmt:E__m__a__s___401": "sender",
	})
}

// A transition that declares an element id still mints its trigger's accept off its qualified name, so the
// accept's argument parameter and the parts of its `after` expression are named like any other trigger's.
func TestIdentifiedTransitionTriggerArgumentsStateTheirEffectiveNames(t *testing.T) {
	t.Parallel()
	src := `package T {
    private import IdentityMetadata::*;
    state def S {
        state a;
        state b;
        transition w first b accept after 5 [SI::s] then a {
            @ElementId { id = "33333333-3333-4333-8333-333333333333"; }
        }
    }
}
`
	wantImpliedMemberNames(t, src, map[string]string{
		"elmt:T__S__w___40trigger___400":             "payload",
		"expr:T__S__w___40trigger___400_pvalue_pin0": "delay",
	})
}

// A change trigger's result is named by TriggerWhen's, and the reference wrapping its condition, which shares the
// trigger's node, keeps its own result.
func TestChangeTriggerResultStatesTheTriggerFunctionResultName(t *testing.T) {
	t.Parallel()
	src := `package W {
	part def P {
		attribute c : ScalarValues::Boolean;
		action a {
			accept when c;
		}
	}
}
`
	turtle := string(roundTripsExactly(t, src))
	for name, want := range map[string]int{"changeSignal": 2, "condition": 2} {
		if got := strings.Count(turtle, `ame "`+name+`"`); got != want {
			t.Errorf("%d name and memberName statements of %q, want %d", got, name, want)
		}
	}
	named := map[string]bool{}
	for id, element := range apiJSONOf(t, src) {
		if !strings.HasSuffix(id, "_pout") {
			continue
		}
		name, _ := element["name"].(string)
		if name == "" {
			t.Errorf("api-json %s states no name", id)
		}
		named[name] = true
	}
	if !named["changeSignal"] || !named["result"] {
		t.Errorf("the results are named %v, want the trigger's changeSignal and the references' result", named)
	}
}
