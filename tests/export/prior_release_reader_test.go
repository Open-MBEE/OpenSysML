package export_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
		readsPriorRelease(t, "subsettings.sysml", "subsettings."+release, release, false)
		readsPriorRelease(t, "inherited.sysml", "inherited."+release, release, false)
	}
}

// TestPriorReleaseShortNameRedefinitionStillReads reads a graph 0.13.0 wrote, where `:>> keyDecisionPoint`
// is the element NPR7123 gives that short name: it is written back by that short name, not today's reading.
func TestPriorReleaseShortNameRedefinitionStillReads(t *testing.T) {
	t.Parallel()
	const release = "v0.13.0"
	const redefinition = "sysml:redefines <urn:sysmlv2:element:05a92cd8-69d8-53f8-9d67-dd4504fce435>"
	dir := filepath.Join("testdata", "releases")
	model, err := os.ReadFile(filepath.Join(dir, "short-name.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	if today := structureOf(t, "short-name.sysml", model, convert.FormatSysML); strings.Contains(today, redefinition) {
		t.Fatal("today's writer reads the redefinition as 0.13.0 did, so the graph no longer tells the two apart")
	}
	turtle, err := os.ReadFile(filepath.Join(dir, "short-name."+release+".ttl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(turtle), redefinition) {
		t.Fatalf("the graph %s wrote does not state %s", release, redefinition)
	}
	document, err := os.ReadFile(filepath.Join(dir, "short-name."+release+".json"))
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
			back, err := convert.Convert(release, g.graph, g.format, convert.FormatSysML)
			if err != nil {
				t.Fatalf("the graph %s wrote is refused: %v", release, err)
			}
			if !strings.Contains(string(back), "redefines NPR7123::keyDecisionPoint = kdpA;") {
				t.Errorf("the redefinition is not written by the short name the graph names the member from:\n%s", back)
			}
			got := structureOf(t, release+".sysml", back, convert.FormatSysML)
			if !strings.Contains(got, redefinition) || !strings.Contains(got, `sysml:name "keyDecisionPoint"`) {
				t.Errorf("the graph %s wrote reads back redefining another element, or under another name:\n%s", release, back)
			}
		})
	}
}

// TestPriorReleaseGraphReadsInAnyTripleOrder states the subsettings of an earlier satisfy and verify
// in other orders, as Turtle may: the order their annotation records still tells the requirement
// from what it subsets, with the kept source and without it.
func TestPriorReleaseGraphReadsInAnyTripleOrder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("testdata", "releases")
	stated := regexp.MustCompile(`(sysml:(?:ownedReferenceSubsetting|subsets)) (elmt:[^;"]+, elmt:[^;"]+) ;`)
	orders := map[string]func([]string){
		"reversed": slices.Reverse[[]string],
		"rotated":  func(terms []string) { slices.Reverse(terms[1:]); slices.Reverse(terms) },
	}
	for _, fixture := range []struct {
		name  string
		lists int
	}{{"requirements", 4}, {"subsettings", 4}} {
		model, err := os.ReadFile(filepath.Join(dir, fixture.name+".sysml"))
		if err != nil {
			t.Fatal(err)
		}
		want := structureOf(t, fixture.name+".sysml", model, convert.FormatSysML)
		for _, release := range earlierRequirementReleases {
			turtle, err := os.ReadFile(filepath.Join(dir, fixture.name+"."+release+".ttl"))
			if err != nil {
				t.Fatal(err)
			}
			if n := len(stated.FindAll(turtle, -1)); n != fixture.lists {
				t.Fatalf("%s.%s states %d lists of subsettings to reorder, want %d", fixture.name, release, n, fixture.lists)
			}
			for order, reorder := range orders {
				reordered := stated.ReplaceAllFunc(turtle, func(list []byte) []byte {
					parts := stated.FindSubmatch(list)
					terms := strings.Split(string(parts[2]), ", ")
					reorder(terms)
					return []byte(string(parts[1]) + " " + strings.Join(terms, ", ") + " ;")
				})
				if string(reordered) == string(turtle) {
					t.Fatalf("%s.%s: %s reorders nothing", fixture.name, release, order)
				}
				for form, graph := range map[string][]byte{"turtle": reordered, "turtle without source": withoutSourceText(t, reordered)} {
					t.Run(fixture.name+"."+release+"/"+order+"/"+form, func(t *testing.T) {
						t.Parallel()
						back, err := convert.Convert(release, graph, convert.FormatTurtle, convert.FormatSysML)
						if err != nil {
							t.Fatalf("the reordered graph %s wrote is refused: %v", release, err)
						}
						if got := structureOf(t, release+".sysml", back, convert.FormatSysML); got != want {
							t.Errorf("the reordered graph %s wrote reads back as another model:\n%s", release, firstDifference(want, got))
						}
					})
				}
			}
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

// vocabularyTerm is a term of the vocabulary as Turtle writes it; a literal is cut out before it is looked for.
var (
	turtleLiteral  = regexp.MustCompile(`"""(?s:.*?)"""|"(?:\\.|[^"\\])*"`)
	vocabularyTerm = regexp.MustCompile(`\b(?:sysml|sysx|json):[A-Za-z][A-Za-z0-9]*`)
)

// termsOf are the vocabulary terms a Turtle graph states.
func termsOf(turtle []byte) []string {
	return vocabularyTerm.FindAllString(string(turtleLiteral.ReplaceAll(turtle, nil)), -1)
}

// TestVocabularyTermsAreFrozen holds the terms the release graphs and today's writer state to
// testdata/releases/frozen-terms.txt, which only grows (docs/reference/rdf-mapping.md, Vocabulary versions).
func TestVocabularyTermsAreFrozen(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("testdata", "releases")
	list, err := os.ReadFile(filepath.Join(dir, "frozen-terms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	frozen := map[string]bool{}
	var listed []string
	for _, line := range strings.Split(string(list), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if frozen[line] {
			t.Errorf("frozen-terms.txt lists %s twice", line)
		}
		frozen[line] = true
		listed = append(listed, line)
	}
	if !slices.IsSorted(listed) {
		t.Error("frozen-terms.txt is not sorted, so two changes adding terms cannot be merged line by line")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	stated := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		switch filepath.Ext(name) {
		case ".ttl":
			for _, term := range termsOf(content) {
				stated[term] = name
			}
		case ".sysml":
			turtle, err := convert.Convert(name, content, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("%s to turtle: %v", name, err)
			}
			for _, term := range termsOf(turtle) {
				if _, ok := stated[term]; !ok {
					stated[term] = "today's graph of " + name
				}
			}
		}
	}
	if len(stated) == 0 {
		t.Fatal("no graph under testdata/releases states a term")
	}
	for _, term := range slices.Sorted(maps.Keys(stated)) {
		if !frozen[term] {
			t.Errorf("%s states %s, which frozen-terms.txt does not list: a new term is added there, and a renamed one keeps a reader for the name it had", stated[term], term)
		}
	}
	for _, term := range listed {
		if _, ok := stated[term]; !ok {
			t.Errorf("no graph under testdata/releases states the frozen term %s any more: commit a graph that states it, as a release wrote it, so that reading it stays gated", term)
		}
	}
}
