package symbols

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// reversedPackage declares n members of package P in descending name order, so
// each sorts ahead of every member indexed before it.
func reversedPackage(n int) []byte {
	var sb strings.Builder
	sb.WriteString("package P {\n")
	for i := n - 1; i >= 0; i-- {
		fmt.Fprintf(&sb, "\tattribute a%06d : Real;\n", i)
	}
	sb.WriteString("}\n")
	return []byte(sb.String())
}

func indexingTime(t *testing.T, members int) time.Duration {
	t.Helper()
	root := parser.New(source.New("m.sysml", reversedPackage(members))).ParseFile()
	scope := Build(root)
	best := time.Duration(0)
	for range 3 {
		start := time.Now()
		NewIndex().AddDocumentScope("m.sysml", root, scope)
		if d := time.Since(start); best == 0 || d < best {
			best = d
		}
	}
	return best
}

// Indexing a namespace costs its members once each, not each member a shift of
// the ones before it: 16 times the members used to take about 150 times as long.
func TestIndexingAFlatNamespaceIsNotQuadratic(t *testing.T) {
	small, large := indexingTime(t, 4_000), indexingTime(t, 64_000)
	if large > 60*small {
		t.Errorf("64000 members index in %v, 4000 in %v: want under 60 times as long for 16 times the members", large, small)
	}
}

// The children a document's indexing leaves are the ones inserting each name in
// turn left: sorted, duplicate-free, short names included, at every depth.
func TestIndexedChildrenAreSortedAndComplete(t *testing.T) {
	text := `package P {
	part def <z> Zeta { attribute m; attribute <b> beta; attribute a; }
	part def Alpha;
	package Inner { part q; part <c> p; }
	part def <m> Mid;
}
package O { part x; }
`
	root := parser.New(source.New("m.sysml", []byte(text))).ParseFile()
	idx := NewIndex()
	idx.AddDocumentScope("m.sysml", root, Build(root))
	want := map[string][]string{
		"":         {"O", "P"},
		"O":        {"O::x"},
		"P":        {"P::Alpha", "P::Inner", "P::Mid", "P::Zeta", "P::m", "P::z"},
		"P::Zeta":  {"P::Zeta::a", "P::Zeta::b", "P::Zeta::beta", "P::Zeta::m"},
		"P::Inner": {"P::Inner::c", "P::Inner::p", "P::Inner::q"},
	}
	for parent, names := range want {
		if got := idx.children.at(parent); !slices.Equal(got, names) {
			t.Errorf("children of %q = %v, want %v", parent, got, names)
		}
	}

	// A second document adds to a namespace the first opened, and re-adding the
	// first changes nothing.
	more := parser.New(source.New("n.sysml", []byte("package P { part def Beta; part def Alpha; }\n"))).ParseFile()
	idx.AddDocumentScope("n.sysml", more, Build(more))
	idx.AddDocumentScope("m.sysml", root, Build(root))
	if got, names := idx.children.at("P"), []string{"P::Alpha", "P::Beta", "P::Inner", "P::Mid", "P::Zeta", "P::m", "P::z"}; !slices.Equal(got, names) {
		t.Errorf("children of P over two documents = %v, want %v", got, names)
	}
}

// linkChildren copies a slice the frozen layer owns rather than writing into it,
// owns nothing when every name is already there, and leaves a few names over
// many children to link.
func TestLinkChildrenLeavesTheFrozenLayerAlone(t *testing.T) {
	base := NewIndex()
	base.linkChildren("P", []string{"P::m", "P::c"})
	over := &Index{children: overLayer(base.children, &indexGeneration{})}
	over.linkChildren("P", []string{"P::c", "P::m", "P::c"})
	if over.children.owns("P") {
		t.Fatal("naming present children copied the slice")
	}
	over.linkChildren("P", []string{"P::z"})
	if over.children.owns("P") {
		t.Fatal("one name over two children was merged rather than left to link")
	}
	over.linkChildren("P", []string{"P::z", "P::a", "P::a"})
	if got := base.children.at("P"); !slices.Equal(got, []string{"P::c", "P::m"}) {
		t.Fatalf("base P changed under the overlay: %v", got)
	}
	if got := over.children.at("P"); !slices.Equal(got, []string{"P::a", "P::c", "P::m", "P::z"}) {
		t.Fatalf("overlay P = %v", got)
	}
}
