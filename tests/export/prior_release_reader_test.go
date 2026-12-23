package export_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// priorReleases are the releases whose own binary wrote testdata/releases/model.sysml
// as Turtle and as the API's JSON element form. The documents are committed as
// each release wrote them, so the reader is held to what is already in the
// field rather than to what today's writer would emit.
var priorReleases = []string{"v0.11.0", "v0.12.1", "v0.13.0", "v0.14.1"}

// TestPriorReleaseGraphsStillRead reads the graph each prior release wrote of
// one model: as written, where the kept source carries the declarations, and
// with the source removed, where the structural predicates alone must.
func TestPriorReleaseGraphsStillRead(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("testdata", "releases")
	model, err := os.ReadFile(filepath.Join(dir, "model.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	// What the model is, as today's writer states it with no source to lean on.
	want := structureOf(t, "model.sysml", model, convert.FormatSysML)
	for _, release := range priorReleases {
		turtle, err := os.ReadFile(filepath.Join(dir, release+".ttl"))
		if err != nil {
			t.Fatal(err)
		}
		document, err := os.ReadFile(filepath.Join(dir, release+".json"))
		if err != nil {
			t.Fatal(err)
		}
		graphs := []struct {
			name    string
			graph   []byte
			format  convert.Format
			verbose bool
		}{
			{"turtle", turtle, convert.FormatTurtle, true},
			{"turtle without source", withoutSourceText(t, turtle), convert.FormatTurtle, false},
			{"api-json", document, convert.FormatAPIJSON, true},
		}
		for _, g := range graphs {
			t.Run(release+"/"+g.name, func(t *testing.T) {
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
