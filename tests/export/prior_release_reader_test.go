package export_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// priorReleases are the releases whose own binary wrote testdata/releases/model.sysml
// as Turtle and API JSON, committed as written: the reader is held to what is in the field.
var priorReleases = []string{"v0.11.0", "v0.12.1", "v0.13.0", "v0.14.1"}

// earlierRequirementReleases wrote requirements.sysml's satisfy, verify and objective, and
// behavior.sysml's send arguments and the names of its unnamed members, otherwise than a
// release since does, and without source the reader can give back as written.
var earlierRequirementReleases = []string{"v0.11.0", "v0.12.1"}

// TestPriorReleaseGraphsStillRead reads the graph each prior release wrote of one
// model, as written and with the kept source removed so the structure alone carries it.
func TestPriorReleaseGraphsStillRead(t *testing.T) {
	t.Parallel()
	for _, release := range priorReleases {
		readsPriorRelease(t, "model.sysml", release, release, true)
	}
	for _, release := range earlierRequirementReleases {
		readsPriorRelease(t, "requirements.sysml", "requirements."+release, release, false)
		readsPriorRelease(t, "behavior.sysml", "behavior."+release, release, false)
		readsPriorRelease(t, "unresolved.sysml", "unresolved."+release, release, false)
	}
}

// TestPriorReleaseGraphReadsInAnyTripleOrder states the subsettings of an earlier satisfy and verify
// in the other order, as Turtle may: the order their annotation records still tells the requirement
// from what it subsets.
func TestPriorReleaseGraphReadsInAnyTripleOrder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("testdata", "releases")
	model, err := os.ReadFile(filepath.Join(dir, "requirements.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	want := structureOf(t, "requirements.sysml", model, convert.FormatSysML)
	for _, release := range earlierRequirementReleases {
		turtle, err := os.ReadFile(filepath.Join(dir, "requirements."+release+".ttl"))
		if err != nil {
			t.Fatal(err)
		}
		stated := regexp.MustCompile(`(sysml:ownedReferenceSubsetting) (elmt:\S+_rs0), (elmt:\S+_rs1) ;`)
		if len(stated.FindAll(turtle, -1)) != 2 {
			t.Fatalf("%s: the fixture no longer states two subsettings of a satisfy and of a verify", release)
		}
		reordered := withoutSourceText(t, stated.ReplaceAll(turtle, []byte("$1 $3, $2 ;")))
		back, err := convert.Convert(release, reordered, convert.FormatTurtle, convert.FormatSysML)
		if err != nil {
			t.Fatalf("the reordered graph %s wrote is refused: %v", release, err)
		}
		if got := structureOf(t, release+".sysml", back, convert.FormatSysML); got != want {
			t.Errorf("the reordered graph %s wrote reads back as another model:\n%s", release, firstDifference(want, got))
		}
	}
}

// TestCurrentObjectiveIsNotReadAsEarlier holds the upgrade of an earlier release's objective off a
// graph today's writer wrote: a named objective keeps the direction and the referential form it
// states, where the nameless referential `in` of a release through 0.12 is restated.
func TestCurrentObjectiveIsNotReadAsEarlier(t *testing.T) {
	t.Parallel()
	const name = "objective.sysml"
	model, err := os.ReadFile(filepath.Join("testdata", "releases", name))
	if err != nil {
		t.Fatal(err)
	}
	want := structureOf(t, name, model, convert.FormatSysML)
	if !strings.Contains(want, `sysml:direction "in"`) || !strings.Contains(want, `sysml:isComposite "false"`) {
		t.Fatalf("the writer no longer states the named objective as a referential `in`:\n%s", want)
	}
	turtle, err := convert.Convert(name, model, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	document, err := convert.Convert(name, model, convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []struct {
		name   string
		graph  []byte
		format convert.Format
	}{
		{"turtle", turtle, convert.FormatTurtle},
		{"turtle without source", withoutSourceText(t, turtle), convert.FormatTurtle},
		{"api-json", document, convert.FormatAPIJSON},
	} {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			back, err := convert.Convert(name, g.graph, g.format, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(back), "in objective goal") {
				t.Errorf("the named objective lost its direction:\n%s", back)
			}
			if got := structureOf(t, name, back, convert.FormatSysML); got != want {
				t.Errorf("today's graph reads back as another model:\n%s", firstDifference(want, got))
			}
		})
	}
}

// readsPriorRelease reads the graphs a release wrote of a model back as that model, and as its
// notation where verbatim says the release kept source today's reader still writes from.
func readsPriorRelease(t *testing.T, modelName, graphName, release string, verbatim bool) {
	t.Helper()
	dir := filepath.Join("testdata", "releases")
	model, err := os.ReadFile(filepath.Join(dir, modelName))
	if err != nil {
		t.Fatal(err)
	}
	// What the model is, as today's writer states it with no source to lean on.
	want := structureOf(t, modelName, model, convert.FormatSysML)
	turtle, err := os.ReadFile(filepath.Join(dir, graphName+".ttl"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := os.ReadFile(filepath.Join(dir, graphName+".json"))
	if err != nil {
		t.Fatal(err)
	}
	graphs := []struct {
		name    string
		graph   []byte
		format  convert.Format
		verbose bool
	}{
		{"turtle", turtle, convert.FormatTurtle, verbatim},
		{"turtle without source", withoutSourceText(t, turtle), convert.FormatTurtle, false},
		{"api-json", document, convert.FormatAPIJSON, verbatim},
	}
	for _, g := range graphs {
		t.Run(graphName+"/"+g.name, func(t *testing.T) {
			t.Parallel()
			back, err := convert.Convert(release, g.graph, g.format, convert.FormatSysML)
			if err != nil {
				t.Fatalf("the graph %s wrote is refused: %v", release, err)
			}
			if g.verbose && string(back) != string(model) {
				t.Errorf("the graph %s wrote reads back as other notation:\n%s", release, back)
			}
			if got := structureOf(t, release+".sysml", back, convert.FormatSysML); got != want {
				t.Errorf("the graph %s wrote reads back as another model:\n%s", release, firstDifference(want, got))
			}
		})
	}
}

// structureOf is a model's Turtle with the kept source removed.
func structureOf(t *testing.T, name string, content []byte, from convert.Format) string {
	t.Helper()
	turtle, err := convert.Convert(name, content, from, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("%s to turtle: %v", name, err)
	}
	return string(withoutSourceText(t, turtle))
}

// firstDifference is the first line at which two graphs part.
func firstDifference(want, got string) string {
	wantLines, gotLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wantLines) && i < len(gotLines); i++ {
		if wantLines[i] != gotLines[i] {
			return fmt.Sprintf("line %d\n  want %s\n  got  %s", i+1, wantLines[i], gotLines[i])
		}
	}
	return fmt.Sprintf("%d lines, want %d", len(gotLines), len(wantLines))
}
