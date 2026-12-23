package repl

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

const vizModel = `package P {
  part def Wheel;
  part def Car { part fl : Wheel; part fr : Wheel; connect fl to fr; }
  part car : Car { part a : Wheel; part b : Wheel; connect a to b; }
  part lone : Wheel;
  part def Device { attribute y; }
  part reader { part second : Device; attribute reading = second.y; }
  state def Lamp { state off; state on; transition off then on; }
  state lamp : Lamp;
  action def Start { action a; action b; first a then b; }
  action start : Start;
  use case def Drive;
  part 'text';
}
`

func vizSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession()
	res := s.Submit(vizModel)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	return s
}

func TestVizChoosesTheKindTheElementsCallFor(t *testing.T) {
	s := vizSession(t)
	cases := []struct {
		line string
		kind string
	}{
		{"%viz P::Lamp", "state rendering"},
		{"%viz P::lamp", "state rendering"},
		{"%viz P::Start", "action rendering"},
		{"%viz P::start", "action rendering"},
		{"%viz P::car", "interconnection rendering"},
		{"%viz P::reader", "interconnection rendering"},
		{"%viz P::Car", "tree rendering"},
		{"%viz P::lone", "tree rendering"},
		{"%viz P", "tree rendering"},
		{"%viz P::Drive", "case rendering"},
		{"%viz P::Lamp P::lamp", "state rendering"},
		{"%viz P::Lamp P::Start", "mixed rendering"},
		{"%viz --view=DEFAULT P::Lamp", "state rendering"},
	}
	for _, c := range cases {
		got := run(t, s, c.line)
		if !strings.HasPrefix(got, c.kind) {
			t.Errorf("%s drew %q, want the %s", c.line, strings.SplitN(got, "\n", 2)[0], c.kind)
		}
		if !strings.Contains(got, "the elements call for") {
			t.Errorf("%s did not say the kind was chosen from the elements:\n%s", c.line, got)
		}
	}
}

func TestVizDrawsSeveralNamesInOneRendering(t *testing.T) {
	s := vizSession(t)
	got := run(t, s, "%viz show=qualifiers P::Lamp P::Start")
	wants(t, got, "rendering P::Lamp, P::Start directly", "state def P::Lamp", "action def P::Start", "off -> on", "a -> b")
}

func TestVizTakesTheViewInAnyCase(t *testing.T) {
	s := vizSession(t)
	cases := map[string]string{
		"%viz --view STATE P::Lamp":          "state rendering",
		"%viz --view=state P::Lamp":          "state rendering",
		"%viz --view Tree P::Lamp":           "tree rendering",
		"%viz P::Lamp --view=Mixed":          "mixed rendering",
		"%viz --view INTERCONNECTION P::car": "interconnection rendering",
		"%viz --view ACTION P::Start":        "action rendering",
		"%viz --view SEQUENCE P::Car":        "sequence rendering",
		"%viz --view CASE P::Drive":          "case rendering",
	}
	for line, want := range cases {
		got := run(t, s, line)
		if !strings.HasPrefix(got, want) || strings.Contains(got, "call for") {
			t.Errorf("%s drew %q, want the %s as asked", line, strings.SplitN(got, "\n", 2)[0], want)
		}
	}
}

func TestVizTakesAFormWhereverItStands(t *testing.T) {
	s := vizSession(t)
	for _, line := range []string{"%viz mermaid P::Lamp", "%viz P::Lamp mermaid", "%viz --view STATE mermaid --style LR P::Lamp"} {
		wants(t, run(t, s, line), "stateDiagram-v2")
	}
	wants(t, run(t, s, "%viz plantuml P::car"), "@startuml")
	wants(t, run(t, s, "%viz --style PUMLCODE P::car"), "@startuml")
	wants(t, run(t, s, "%viz --style pumlcode plantuml P::car"), "@startuml")
	// A quoted word is a name, not a form.
	wants(t, run(t, s, "%viz show=qualifiers 'text'"), "tree rendering", "part P::text")
	wants(t, run(t, s, "%viz 'text'"), "tree rendering", "\npart text")
	wants(t, run(t, s, "%viz show=boxes 'text'"), `unknown notation element "boxes"`, "parameter-symbols", vizUsage)
	if got := run(t, s, "%viz text P::Car"); !strings.HasPrefix(got, "tree rendering") {
		t.Errorf("the text form drew %q", strings.SplitN(got, "\n", 2)[0])
	}
}

func TestVizMapsTheStylesItDraws(t *testing.T) {
	s := vizSession(t)
	wants(t, run(t, s, "%viz --style LR mermaid P::Lamp"), "direction LR")
	wants(t, run(t, s, "%viz --style=lr mermaid P::Car"), "flowchart LR")
	wants(t, run(t, s, "%viz --style BT mermaid P::Car"), "flowchart BT")
	wants(t, run(t, s, "%viz --style cameo dot P::Car"), "Arial")
	wants(t, run(t, s, "%viz --style okabe-ito --style full mermaid P::car"), "flowchart")
	if got := run(t, s, "%viz --style DEFAULT mermaid P::Car"); !strings.Contains(got, "flowchart") || strings.Contains(got, "not represented") {
		t.Errorf("the pilot's DEFAULT style is the pilot drawing style, not a note:\n%s", got)
	}
}

func TestVizNotesThePilotStylesItDoesNotDraw(t *testing.T) {
	s := vizSession(t)
	got := run(t, s, "%viz --style showlib --style LR --style ShowInherited --style SHOWLIB P::Car")
	wants(t, got, "tree rendering", "not represented:", "style SHOWLIB (show elements of the standard libraries) is not drawn", "style SHOWINHERITED (show inherited members) is not drawn")
	if strings.Count(got, "SHOWLIB") != 1 {
		t.Errorf("a style given twice is noted once:\n%s", got)
	}
}

// The pilot's COMPMOST and COMPTREE styles fold a tree's owned members into
// compartment rows of their owner: COMPMOST every usage, COMPTREE the ports,
// and both together COMPMOST, which folds what COMPTREE folds and more.
func TestVizDrawsTheCompartmentStyles(t *testing.T) {
	s := vizSession(t)
	got := run(t, s, "%viz --style compmost dot P::Car")
	if strings.Contains(got, "not represented: style") {
		t.Errorf("COMPMOST is drawn, not noted:\n%s", got)
	}
	wants(t, got, "parts</font>", "fl : Wheel<br/>fr : Wheel", "drawn as compartment rows of their owner")
	if strings.Count(got, "[label=") != 1 {
		t.Errorf("COMPMOST folds Car's parts into one node:\n%s", got)
	}
	got = run(t, s, "%viz --style COMPTREE --style comptree P::Car")
	if strings.Contains(got, "not represented") || !strings.Contains(got, "  part fl") {
		t.Errorf("COMPTREE folds only ports, leaving Car's parts as nodes with nothing noted:\n%s", got)
	}
	for _, styles := range []string{"--style COMPTREE --style COMPMOST", "--style compmost --style comptree"} {
		wants(t, run(t, s, "%viz "+styles+" P::Car"), "parts", "fl : P::Wheel", "fr : P::Wheel")
	}
	wants(t, run(t, s, "%viz --style=COMPMOST --style ORTHOLINE plantuml P::Car"), "fl : Wheel", "skinparam linetype ortho")
}

// The pilot's ORTHOLINE and POLYLINE styles route the DOT and PlantUML edges
// rather than being noted: `splines=ortho|polyline` on the DOT graph and
// `skinparam linetype ortho|polyline` in PlantUML, in any letter case and
// given twice once; a form that routes no edge notes the routing, and two
// routings at once are refused.
func TestVizDrawsThePilotLineStyles(t *testing.T) {
	s := vizSession(t)
	got := run(t, s, "%viz --style ortholine --style ORTHOLINE dot P::Car")
	wants(t, got, "splines=ortho")
	if strings.Contains(got, "not represented") {
		t.Errorf("ORTHOLINE is drawn, not noted:\n%s", got)
	}
	wants(t, run(t, s, "%viz --style polyline plantuml P::Car"), "skinparam linetype polyline")
	wants(t, run(t, s, "%viz --style POLYLINE dot P::Car"), "splines=polyline")
	if got := run(t, s, "%viz --style ortholine dot P::Car"); !strings.Contains(got, "splines=ortho") || strings.Contains(got, "splines=polyline") {
		t.Errorf("ORTHOLINE routes orthogonally:\n%s", got)
	}
	wants(t, run(t, s, "%viz --style polyline mermaid P::Car"), "%% not represented: lines polyline; mermaid routes no edge itself, the dot and plantuml forms do", "flowchart")
	wants(t, run(t, s, "%viz --style ortholine --style polyline dot P::Car"), errPrefix+"style POLYLINE asks for polyline lines, but ortho lines were asked for", vizUsage)
}

func TestVizMisuseShowsUsage(t *testing.T) {
	s := vizSession(t)
	cases := map[string]string{
		"%viz":                                        "name at least one element",
		"%viz --view STATE":                           "name at least one element",
		"%viz --view":                                 "--view takes a view name",
		"%viz --style":                                "--style takes a style name",
		"%viz --view nope P::Car":                     `unknown view "nope"; the views are DEFAULT, TREE, INTERCONNECTION, STATE, ACTION, SEQUENCE, MIXED, CASE`,
		"%viz --view=TABLE P::Car":                    `unknown view "TABLE"`,
		"%viz --view TREE --view TREE P::Car":         "--view is given twice",
		"%viz --style nosuch P::Car":                  `unknown style "nosuch"; the styles are TB, LR, RL, BT, blueprint, editorial, pilot, cameo, `,
		"%viz --style LR --style TB P::Car":           "style LR and style TB both set the direction",
		"%viz --style pilot --style cameo P::Car":     "both set the drawing style",
		"%viz --style minimal --style full P::Car":    "both set the port display",
		"%viz --style viridis --style cividis P::Car": "both set the palette",
		"%viz --bogus P::Car":                         `unknown option "--bogus"; the options are --view and --style`,
		"%viz mermaid dot P::Car":                     "mermaid and dot both name the form",
		"%viz --style PUMLCODE mermaid P::Car":        "style PUMLCODE asks for the plantuml form, but the mermaid form was asked for",
		"%viz mermaid --style PUMLCODE P::Car":        "style PUMLCODE asks for the plantuml form, but the mermaid form was asked for",
	}
	for line, want := range cases {
		out, _, err := s.RunMeta(line)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 2 || !strings.HasPrefix(out[0], errPrefix) || !strings.Contains(out[0], want) || out[1] != vizUsage {
			t.Errorf("%q = %q, want %q and the usage line", line, out, want)
		}
		_, err = s.Viz(MetaArgs(line)[1:], view.FormText)
		var usage *UsageError
		if !asUsageError(err, &usage) || !slices.Equal(usage.Lines, out) || usage.Error() != strings.TrimPrefix(out[0], errPrefix) {
			t.Errorf("Viz(%q) = %v, want a *UsageError holding %q", line, err, out)
		}
	}
	for _, line := range []string{"%viz --help", "%viz -h", "%viz P::Car --help"} {
		if out, _, _ := s.RunMeta(line); !slices.Equal(out, []string{vizUsage}) {
			t.Errorf("%q = %q, want the usage line", line, out)
		}
	}
}

func TestVizNamesWhatItCannotResolve(t *testing.T) {
	s := vizSession(t)
	got := run(t, s, "%viz P::Car P::Nope")
	if !strings.HasPrefix(got, errPrefix) || !strings.Contains(got, "P::Nope") {
		t.Errorf("an unresolved name was not reported by name: %q", got)
	}
	if _, err := s.Viz([]string{"Nope"}, view.FormText); err == nil || !strings.Contains(err.Error(), "Nope") {
		t.Errorf("Viz(Nope) = %v, want an error naming it", err)
	}
	var usage *UsageError
	if _, err := s.Viz([]string{"Nope"}, view.FormText); asUsageError(err, &usage) {
		t.Error("an unresolved name is no usage problem")
	}
}

func TestVizFallsBackToTheFormsTheKindSupports(t *testing.T) {
	s := vizSession(t)
	rendered, err := s.Viz([]string{"P::Lamp"}, view.FormMermaid, view.FormDot)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 2 || rendered[0].Form != view.FormMermaid || rendered[1].Form != view.FormDot {
		t.Fatalf("Viz fell back to %+v, want mermaid then dot", rendered)
	}
	wants(t, strings.Join(rendered[0].Lines, "\n"), "stateDiagram-v2")
	wants(t, strings.Join(rendered[1].Lines, "\n"), "digraph")
	// A sequence rendering has no DOT form, so DOT is left out.
	rendered, err = s.Viz([]string{"--view", "SEQUENCE", "P::Car"}, view.FormMermaid, view.FormDot)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 1 || rendered[0].Form != view.FormMermaid {
		t.Errorf("a sequence rendering fell back to %+v, want mermaid alone", rendered)
	}
	// A form asked for is the only one written.
	rendered, err = s.Viz([]string{"dot", "P::Lamp"}, view.FormMermaid)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 1 || rendered[0].Form != view.FormDot {
		t.Errorf("an asked-for form was answered with %+v", rendered)
	}
	// With no fallback and no form asked for, the text the prompt prints.
	rendered, err = s.Viz([]string{"P::Lamp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 1 || rendered[0].Form != view.FormText {
		t.Fatalf("Viz with no fallback answered %+v, want text", rendered)
	}
	wants(t, strings.Join(rendered[0].Lines, "\n"), "state rendering")
}

func TestVizIsInHelpAndCompletion(t *testing.T) {
	if !strings.Contains(strings.Join(helpText(), "\n"), "%viz [--view=<VIEW>] [--style=<STYLE>...] [form] <name> [<name>...]") {
		t.Error("the viz command is not in help with the pilot's grammar")
	}
	if !slices.Contains(metaCommands(), "%viz") || !KnownMeta("%viz") {
		t.Error("the viz command is not in the command table")
	}
	s := vizSession(t)
	cases := []struct {
		head      string
		want      []string
		forbidden []string
	}{
		{"%vi", []string{"%viz"}, nil},
		{"%viz --", []string{"--view=", "--style="}, nil},
		{"%viz --v", []string{"--view="}, []string{"--style="}},
		{"%viz --view=", []string{"--view=DEFAULT", "--view=TREE", "--view=STATE", "--view=CASE"}, nil},
		{"%viz --view=st", []string{"--view=state"}, []string{"--view=tree", "--view=STATE"}},
		{"%viz --view=ST", []string{"--view=STATE"}, []string{"--view=state"}},
		{"%viz --view=St", []string{"--view=StATE"}, nil},
		{"%viz --view ", []string{"DEFAULT", "TREE", "INTERCONNECTION", "STATE", "ACTION", "SEQUENCE", "MIXED", "CASE"}, []string{"P::Car", "mermaid"}},
		{"%viz --view tr", []string{"tree"}, []string{"state", "TREE"}},
		{"%viz --view TR", []string{"TREE"}, []string{"STATE"}},
		{"%viz --style ", []string{"LR", "TB", "pilot", "cameo", "okabe-ito", "minimal", "ORTHOLINE", "PUMLCODE"}, []string{"P::Car"}},
		{"%viz --style=or", []string{"--style=ortholine"}, nil},
		{"%viz --style=OR", []string{"--style=ORTHOLINE"}, nil},
		{"%viz --style l", []string{"lr"}, []string{"LR"}},
		{"%viz --style LR --style ca", []string{"cameo"}, []string{"P::Car"}},
		{"%viz P::L", []string{"P::Lamp"}, []string{"mermaid"}},
		{"%viz P::l", []string{"P::lamp", "P::lone"}, []string{"mermaid"}},
		{"%viz --view STATE P::L", []string{"P::Lamp"}, nil},
		{"%viz me", []string{"mermaid"}, nil},
		{"%viz ", []string{"text", "mermaid", "dot", "--view=", "--style="}, nil},
		{"%viz mermaid P::L", []string{"P::Lamp"}, nil},
		{"%viz mermaid ", []string{"Car", "Lamp"}, []string{"markdown", "--view="}},
		{"%viz mermaid P::Car ", []string{"Car", "Lamp"}, []string{"markdown"}},
		{"%viz P::Car me", []string{"mermaid"}, nil},
	}
	for _, c := range cases {
		got := s.Complete(c.head, len(c.head))
		for _, want := range c.want {
			if !slices.Contains(got.Candidates, want) {
				t.Errorf("completing %q offered %v, want %s", c.head, got.Candidates, want)
			}
		}
		for _, forbidden := range c.forbidden {
			if slices.Contains(got.Candidates, forbidden) {
				t.Errorf("completing %q offered %s", c.head, forbidden)
			}
		}
		for _, cand := range got.Candidates {
			if !strings.HasPrefix(cand, got.Prefix) {
				t.Errorf("completing %q offered %q, which does not begin with the typed %q", c.head, cand, got.Prefix)
			}
		}
	}
}

func asUsageError(err error, usage **UsageError) bool {
	u, ok := err.(*UsageError)
	if ok {
		*usage = u
	}
	return ok
}
