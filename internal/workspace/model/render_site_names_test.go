package model

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestRenderedSiteNamesDoNotDependOnAnalysis renders one view of a model with an annotation body
// before and after the document is analysed, over and over, and requires one set of qualified
// names: analysis makes the metadata definition the body's owner, and a site is named through it.
func TestRenderedSiteNamesDoNotDependOnAnalysis(t *testing.T) {
	const doc = "spec-compartments.sysml"
	content, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", doc))
	if err != nil {
		t.Fatal(err)
	}
	namesOf := func(analysed bool) string {
		ws := NewWorkspace()
		ws.Open(doc, content, 1)
		if analysed {
			ws.Diagnostics(doc)
		}
		rendering, snapshot, err := ws.RenderViewLinked(doc, "HeadingViews::nodes")
		if err != nil {
			t.Fatal(err)
		}
		sites := snapshot.Sites()
		var names []string
		var visit func([]*view.Node)
		visit = func(nodes []*view.Node) {
			for _, node := range nodes {
				if site, ok := sites(node.Origin); ok {
					names = append(names, site.QualifiedName)
				}
				for _, compartment := range node.Compartments {
					visit(compartment.Rows)
				}
				visit(node.Children)
			}
		}
		visit(rendering.Roots)
		sort.Strings(names)
		return strings.Join(names, "\n")
	}
	want := namesOf(true)
	if !strings.Contains(want, "Headings::Rationale::text") {
		t.Fatalf("the analysed model names no site Headings::Rationale::text:\n%s", want)
	}
	for run := range 20 {
		if got := namesOf(run%2 == 0); got != want {
			t.Fatalf("run %d, analysed %t: site names\n%s\nwant\n%s", run, run%2 == 0, got, want)
		}
	}
}
