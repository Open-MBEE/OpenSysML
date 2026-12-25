package corpus

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

var updateAPIJSONProjectReadBack = flag.Bool("update-api-json-project-readback", false,
	"regenerate testdata/api_json_project_readback_expected.txt from the current behaviour")

const apiJSONProjectReadBackExpected = "testdata/api_json_project_readback_expected.txt"

// projectReadBackRaceSkipped is the one directory TestExamplesProjectReadBack leaves out under
// the race detector.
const projectReadBackRaceSkipped = "self-model"

// Byte-identical to the committed file's header, so regenerating without a
// movement rewrites it unchanged.
const apiJSONProjectReadBackHeader = "# Read-back verdict for every directory of two or more models committed under\n" +
	"# examples/, as \"<verdict>\t<directory>\": the directory's models converted as\n" +
	"# one model -> the API's JSON in the interchange form, which holds no sysx: key\n" +
	"# (hop 1) -> notation -> the interchange form (hop 2). A model that imports from\n" +
	"# a sibling file reads back only here: converted alone, its import has no\n" +
	"# element to refer to. Verdicts are those of api_json_readback_expected.txt.\n" +
	"# This is a per-directory ratchet, not a claim that any verdict is right;\n" +
	"# see docs/project/rdf-corpus-roundtrip.md. Regenerate with:\n" +
	"#   go test ./tests/corpus -run TestExamplesProjectReadBack -update-api-json-project-readback\n"

// exampleProjects groups the committed models by directory, as slash paths relative to
// examples/, and keeps the directories holding two or more: the models that can import from
// one another.
func exampleProjects(t *testing.T) map[string][]string {
	t.Helper()
	files, _, _ := corpusRoundTripFiles(t, sweepCommitted)
	projects := map[string][]string{}
	for _, rel := range files {
		dir := path.Dir(rel)
		projects[dir] = append(projects[dir], rel)
	}
	for dir, models := range projects {
		if dir == "." || len(models) < 2 {
			delete(projects, dir)
		}
	}
	return projects
}

// apiJSONProjectReadBackVerdict is apiJSONReadBackVerdict over a directory's models as one model.
func apiJSONProjectReadBackVerdict(dir string, models []string) (string, error) {
	inputs := make([]convert.Input, len(models))
	for i, rel := range models {
		data, err := os.ReadFile(filepath.Join(corpusRoundTripExamples, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		inputs[i] = convert.Input{Name: rel, Data: data}
	}
	hop1, err := convert.ConvertModel(inputs, convert.FormatAPIJSON, convert.Options{Interchange: true})
	return apiJSONReadBackVerdict(dir, hop1, err)
}

// TestExamplesProjectReadBack pins how each example directory reads back from the interchange
// form when its models are converted together, which is how a project's graph reaches a reader.
func TestExamplesProjectReadBack(t *testing.T) {
	t.Parallel()
	projects := exampleProjects(t)
	if len(projects) == 0 {
		t.Fatal("no example directory holds two or more models; the examples moved")
	}
	dirs := make([]string, 0, len(projects))
	for dir := range projects {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	// The converter holds a directory's models as one graph several times over, and for
	// examples/self-model that passes 20 GB under the race detector, more than the merge
	// queue's runner has. Until the converter's memory for that directory is brought down,
	// the runs without -race (make test-quick, every pull-request push) are what measure it.
	skipped := map[string]bool{}
	if raceBuild {
		if *updateAPIJSONProjectReadBack {
			t.Fatalf("-update-api-json-project-readback under -race would drop %s; regenerate without -race", projectReadBackRaceSkipped)
		}
		kept := dirs[:0]
		for _, dir := range dirs {
			if dir == projectReadBackRaceSkipped {
				skipped[dir] = true
				fmt.Fprintf(os.Stderr, "\n!!! GATE NOT RUN: the read-back of %s in %s SKIPPED - converting it takes about 20 GB under the race detector.\n"+
					"    It is measured without -race; remove this skip once the converter's memory for it is brought down.\n\n", dir, t.Name())
				continue
			}
			kept = append(kept, dir)
		}
		dirs = kept
	}

	verdicts, failures := make([]string, len(dirs)), make([]error, len(dirs))
	var measuring sync.WaitGroup
	for i, dir := range dirs {
		measuring.Go(func() {
			verdicts[i], failures[i] = apiJSONProjectReadBackVerdict(dir, projects[dir])
		})
	}
	measuring.Wait()

	got := make(map[string]string, len(dirs))
	counts := map[string]int{}
	for i, dir := range dirs {
		if failures[i] != nil {
			t.Fatalf("%s: %v", dir, failures[i])
		}
		verdict := verdicts[i]
		got[dir] = verdict
		if strings.HasPrefix(verdict, "refused:") {
			verdict = "refused"
		}
		counts[verdict]++
	}
	t.Logf("api-json interchange project read-back: %d directories: %d stable, %d graph-diff, %d unwritable, %d unparseable, %d refused",
		len(dirs), counts["stable"], counts["graph-diff"], counts["unwritable"], counts["unparseable"], counts["refused"])

	if *updateAPIJSONProjectReadBack {
		var b bytes.Buffer
		b.WriteString(apiJSONProjectReadBackHeader)
		for _, dir := range dirs {
			fmt.Fprintf(&b, "%s\t%s\n", got[dir], dir)
		}
		if err := os.WriteFile(apiJSONProjectReadBackExpected, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	gate := roundTripGate{expected: apiJSONProjectReadBackExpected}
	_, want := gate.readExpected(t)
	const regenerate = "adjudicate the change, then regenerate with -update-api-json-project-readback"
	for _, dir := range dirs {
		switch verdict, recorded := want[dir]; {
		case !recorded:
			t.Errorf("%s: %s but the directory is not recorded; %s", dir, got[dir], regenerate)
		case verdict != got[dir]:
			t.Errorf("%s: %s, expected %s; %s", dir, got[dir], verdict, regenerate)
		}
	}
	for _, dir := range sortedStringKeys(want) {
		if _, measured := got[dir]; !measured && !skipped[dir] {
			t.Errorf("%s: recorded %s but the directory no longer holds two models; %s", dir, want[dir], regenerate)
		}
	}
}
