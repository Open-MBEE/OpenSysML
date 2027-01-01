package repl

import "testing"

// TestEvalCountsARunBesideItsSubsetters checks that the prompt reads, of an action's feature, both
// the run performed and what an action subsetting it holds.
func TestEvalCountsARunBesideItsSubsetters(t *testing.T) {
	t.Run("read", func(t *testing.T) { evalRunBesideSubsetters(t) })
	t.Run("instantiated", func(t *testing.T) {
		evalRunBesideSubsetters(t, "%instantiate Demo::anOpen", "%instantiate Demo::full")
	})
}

func evalRunBesideSubsetters(t *testing.T, before ...string) {
	t.Helper()
	s := NewSession()
	submitModel(t, s, `package Demo {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	part def Open { action run : Run [0..*]; action s : Run :> run; }
	part def Full { action run : Run [2]; action s : Run :> run; action u : Run :> run; }
	part anOpen : Open;
	part full : Full;
	action go {
		first start;
		then action one { perform anOpen.run; }
		then action two { perform full.run; }
		then done;
	}
}`)
	for _, line := range before {
		metaOK(t, s, line)
	}
	wants(t, evalOK(t, s, "SequenceFunctions::size(Demo::anOpen.run)"), "= 1")
	metaOK(t, s, "%action Demo::go")
	metaOK(t, s, "%continue")
	wants(t, evalOK(t, s, "SequenceFunctions::size(Demo::anOpen.run)"), "= 2")
	wants(t, evalOK(t, s, "Demo::anOpen.run.x"), "= [0, 5]")
	wants(t, evalOK(t, s, "SequenceFunctions::size(Demo::full.run)"), "= 2")
	wants(t, evalOK(t, s, "SequenceFunctions::size(Demo::full.run.x)"), "= 2")
}

// TestEvalCountsUnsetOutputsBesideARun checks that an output no run wrote counts as many values as
// it declares beside those a run wrote, and that a multiplicity fixing no number leaves the count open.
func TestEvalCountsUnsetOutputsBesideARun(t *testing.T) {
	const filled = "action run : Run [2]; action s : Run :> run; action u : Run :> run;"
	const room = "action run : Run [0..*]; action s : Run :> run;"
	for _, tc := range []struct{ name, features, output, written, size string }{
		{"filled/two", filled, "[2]", "(1, 2)", "= 4"},
		{"filled/three", filled, "[3]", "(1, 2, 3)", "= 6"},
		{"filled/optional", filled, "[0..1]", "2", "= <undetermined>"},
		{"filled/one_or_two", filled, "[1..2]", "(1, 2)", "= <undetermined>"},
		{"filled/any", filled, "[0..*]", "(1, 2)", "= <undetermined>"},
		{"room/two", room, "[2]", "(1, 2)", "= 4"},
		{"room/three", room, "[3]", "(1, 2, 3)", "= 6"},
		{"room/optional", room, "[0..1]", "2", "= <undetermined>"},
		{"room/one_or_two", room, "[1..2]", "(1, 2)", "= <undetermined>"},
		{"room/any", room, "[0..*]", "(1, 2)", "= <undetermined>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			submitModel(t, s, `package Demo {
	private import ScalarValues::*;
	action def Run { out attribute y : Integer `+tc.output+`; first start; then action raise { assign y := `+tc.written+`; } then done; }
	part def Holder { `+tc.features+` }
	part holder : Holder;
	action go { first start; then perform holder.run; then done; }
}`)
			metaOK(t, s, "%action Demo::go")
			metaOK(t, s, "%continue")
			wants(t, evalOK(t, s, "SequenceFunctions::size(Demo::holder.run.y)"), tc.size)
			wants(t, evalOK(t, s, "SequenceFunctions::includes(Demo::holder.run.y, 2)"), "= true")
		})
	}
}
