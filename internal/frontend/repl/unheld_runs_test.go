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
