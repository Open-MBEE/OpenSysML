package repl

import (
	"strings"
	"testing"

	_ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids"
)

const controlActionQueryModel = `package P {
	private import ScalarValues::*;
	action def A {
		attribute v : Integer;
		attribute xs : Integer[*];
		action both if v < 2 { action t; } else { action e; }
		action only if v < 3 { action t2; }
		action during while v < 5 { action w; } until v > 7;
		action forever loop { action l; }
		action each for i in xs { action f; }
		action set assign v := 4;
		action stop terminate;
		action wait accept after 5 [SI::s];
	}
}`

func controlActionSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession()
	if res := s.Submit(controlActionQueryModel); len(errorDiagnostics(res.Diagnostics)) > 0 {
		t.Fatalf("model did not analyse cleanly: %v", res.Diagnostics)
	}
	return s
}

// A query reads the properties the metamodel evaluator serves and the semantic model does not,
// as GetElementProperties answers them: an argument, an action, and null where the form states none.
func TestRunQueryReadsEvaluatorServedProperties(t *testing.T) {
	s := controlActionSession(t)
	for _, c := range []struct {
		name, element, properties string
		want                      []string
	}{
		{"if arguments and actions", "both", `"ifArgument.operator", "thenAction.ownedMember", "elseAction.ownedMember"`,
			[]string{`ifArgument.operator = "<"`, "thenAction.ownedMember = t", "elseAction.ownedMember = e"}},
		{"if without else", "only", `"ifArgument.@type", "thenAction.ownedMember", "elseAction"`,
			[]string{`ifArgument.@type = "OperatorExpression"`, "thenAction.ownedMember = t2", "elseAction = (none)"}},
		{"while", "during", `"whileArgument.operator", "untilArgument.operator", "bodyAction.ownedMember"`,
			[]string{`whileArgument.operator = "<"`, `untilArgument.operator = ">"`, "bodyAction.ownedMember = w"}},
		{"loop states neither argument", "forever", `"whileArgument", "untilArgument", "bodyAction.ownedMember"`,
			[]string{"whileArgument = (none)", "untilArgument = (none)", "bodyAction.ownedMember = l"}},
		{"for", "each", `"seqArgument.referent", "bodyAction.ownedMember"`,
			[]string{"seqArgument.referent = P::A::xs", "bodyAction.ownedMember = f"}},
		{"assign", "set", `"referent", "valueExpression.value", "targetArgument"`,
			[]string{"referent = P::A::v", "valueExpression.value = 4", "targetArgument = (none)"}},
		{"terminate", "stop", `"terminatedOccurrenceArgument"`, []string{"terminatedOccurrenceArgument = (none)"}},
		{"accept", "wait", `"payloadArgument.@type"`, []string{`payloadArgument.@type = "TriggerInvocationExpression"`}},
		{"an unnamed element by its positional name", "both", `"thenAction"`, []string{"thenAction = P::A::both::''"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := run(t, s, `%run-query inline Project(Named("P::A::`+c.element+`"), (`+c.properties+`,))`)
			wants(t, got, append([]string{"✓ Inline query returned 1 row", "Row 1: P::A::" + c.element}, c.want...)...)
		})
	}
}

// A library feature the evaluator answers with is a row by its own symbol; a value no symbol
// stands for (a library membership) leaves the property unserved.
func TestRunQueryReadsLibraryFeaturesAndRefusesValuesWithoutASymbol(t *testing.T) {
	s := controlActionSession(t)
	wants(t, run(t, s, `%run-query inline Project(Named("P::A"), ("inheritedFeature",))`),
		"✓ Inline query returned 1 row", "inheritedFeature = [", "Actions::Action::self")
	got := run(t, s, `%run-query inline Project(Named("P"), ("importedMembership",))`)
	wants(t, got, "reads Namespace::importedMembership of P, a metamodel property OpenSysML does not derive yet")
	if strings.Contains(got, "✓") {
		t.Errorf("importedMembership answered:\n%s", got)
	}
}
