package apijson

import (
	"slices"
	"testing"
)

// The two shards of the pull-request job name every corpus root between them, once.
func TestExceptRootsIsTheComplementOfRoots(t *testing.T) {
	var all []string
	for _, root := range roots() {
		all = append(all, root.Name)
	}
	only, err := chosenRoots("examples", "")
	if err != nil {
		t.Fatal(err)
	}
	rest, err := chosenRoots("", "examples")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(rest, "examples") {
		t.Errorf("-except-roots examples kept examples: %v", rest)
	}
	both := append(slices.Clone(only), rest...)
	slices.Sort(both)
	slices.Sort(all)
	if !slices.Equal(both, all) {
		t.Errorf("the shards name %v, the corpus roots are %v", both, all)
	}
}

func TestChosenRootsRefusesWhatNamesNoRun(t *testing.T) {
	if chosen, err := chosenRoots("", ""); err != nil || chosen != nil {
		t.Errorf("no flag chose %v, %v; want every root", chosen, err)
	}
	var all string
	for i, root := range roots() {
		if i > 0 {
			all += ","
		}
		all += root.Name
	}
	for name, flags := range map[string][2]string{
		"both flags":          {"examples", "training"},
		"an unknown root":     {"exmaples", ""},
		"an unknown except":   {"", "exmaples"},
		"every root left out": {"", all},
	} {
		if chosen, err := chosenRoots(flags[0], flags[1]); err == nil {
			t.Errorf("%s: chose %v, want an error", name, chosen)
		}
	}
}
