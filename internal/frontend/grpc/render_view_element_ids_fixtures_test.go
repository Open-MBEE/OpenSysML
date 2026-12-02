package grpc

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// TestRenderedElementIDsAreTheElementFormIDs renders every view of every view fixture, and each
// fixture's top-level elements in every kind, and holds the element id of each node and edge drawn
// for a declaration to the id the API element form writes for it, which GetElementProperties reads
// back by that id: a named or positional declaration's, and those minted under the declaration
// that implies the element (a satisfied subject, a connector's end).
func TestRenderedElementIDsAreTheElementFormIDs(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "ir", "view", "testdata", "*.sysml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no view fixtures: %v", err)
	}
	srv := mustNewService(t, 4)
	t.Cleanup(srv.Close)
	sweep := newRenderedIDSweep(srv)
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		if name == "notation.sysml" {
			// Written against the grammar on purpose (`behavior def`): the element form does not hold that declaration.
			continue
		}
		parsed, cached := parseContent(t, srv, string(content))
		reader := cached.elementReader()
		if reader.ids == nil || reader.idsRefusal != nil {
			continue
		}
		var views []string
		for _, doc := range cached.Documents {
			root := cached.Index.DocumentRoot(doc.Source.Name())
			views = append(views, declaredViews(cached.Index, root)...)
			for _, top := range root.AllMembers() {
				if !top.Named() {
					continue
				}
				for _, kind := range view.Kinds() {
					if kind.Supported() {
						views = append(views, "#"+string(kind)+":"+cached.Index.GetFQN(top))
					}
				}
			}
		}
		for _, v := range views {
			sweep.render(parsed.ModelHash, name, v)
		}
	}
	sweep.report(t)
}

// renderedIDSweep reads every element id of the renderings it is given back through
// GetElementProperties, counting each by what drew it.
type renderedIDSweep struct {
	srv      *Service
	checked  int
	counts   map[string]int
	failures map[string]int
	examples map[string]string
	// declared is the declaration each id of a model was drawn for, by its origin.
	declared map[string]string
}

func newRenderedIDSweep(srv *Service) *renderedIDSweep {
	return &renderedIDSweep{srv: srv, counts: map[string]int{}, failures: map[string]int{}, examples: map[string]string{}, declared: map[string]string{}}
}

// render draws the view v of the parsed model in each request shape and checks what it draws.
func (s *renderedIDSweep) render(modelHash, name, v string) {
	requests := []*pb.RenderViewRequest{
		{ModelHash: modelHash, View: v, Ports: "full"},
		{ModelHash: modelHash, View: v, Ports: "full", Show: []string{"all"}, Compartments: "most"},
		{ModelHash: modelHash, View: v, Compartments: "ports"},
	}
	for _, request := range requests {
		rendered, err := s.srv.RenderView(context.Background(), request)
		if err != nil {
			continue
		}
		for _, node := range rendered.Nodes {
			s.check(modelHash, name, v+" "+node.Name, "node "+node.Kind, node.ElementId)
			if !impliedNodeKinds[node.Kind] {
				s.one(modelHash, name, v+" "+node.Name, "node "+node.Kind, node.ElementId, node.Origin)
			}
			for _, port := range node.Ports {
				s.check(modelHash, name, v+" "+node.Name+" "+port.Name, "port of node "+node.Kind, port.ElementId)
			}
		}
		for _, edge := range rendered.Edges {
			s.check(modelHash, name, v+" "+edge.From+"->"+edge.To+" "+edge.Label, "edge "+edge.Kind, edge.ElementId)
			if !relationshipEdgeKinds[edge.Kind] {
				s.one(modelHash, name, v+" "+edge.From+"->"+edge.To+" "+edge.Label, "edge "+edge.Kind, edge.ElementId, edge.Origin)
			}
		}
	}
}

func (s *renderedIDSweep) check(modelHash, name, v, what, id string) {
	s.checked++
	s.counts[what]++
	fail := func(what, example string) {
		if s.failures[what]++; s.failures[what] == 1 {
			s.examples[what] = example
		}
	}
	if id == "" {
		fail(what+": no element id", name+" "+v)
		return
	}
	resp, err := s.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
		ModelHash: modelHash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
	})
	if err != nil || resp.Error != "" || resp.Element.GetId() != id {
		fail(what+": id does not read back", fmt.Sprintf("%s %s: GetElementProperties(%q) = %q, %v %q", name, v, id, resp.GetElement().GetId(), err, resp.GetError()))
	}
}

// relationshipEdgeKinds are the edges that draw a relationship element of their own, which several
// edges may draw from the declarations stating it.
var relationshipEdgeKinds = map[string]bool{
	"typing": true, "specialization": true, "subsetting": true, "redefinition": true,
	"reference subsetting": true, "import": true, "expose": true,
}

// impliedNodeKinds are the nodes drawn for an element the language implies, the `start` and `done`
// every action inherits, which each statement naming one draws again.
var impliedNodeKinds = map[string]bool{"initial": true, "final": true}

// one holds id to the one declaration it was drawn for across a model's renderings.
func (s *renderedIDSweep) one(modelHash, name, v, what, id string, origin *pb.Span) {
	if id == "" || origin == nil {
		return
	}
	// A usage written as its statement (`action a assign x := 1;`) is drawn from either's start.
	at := fmt.Sprintf("%s:%d:%d", origin.File, origin.EndLine, origin.EndCol)
	other, ok := s.declared[modelHash+" "+id]
	if !ok {
		s.declared[modelHash+" "+id] = at
		return
	}
	if other != at {
		what += ": id names two declarations"
		if s.failures[what]++; s.failures[what] == 1 {
			s.examples[what] = fmt.Sprintf("%s %s: %q at %s and at %s", name, v, id, at, other)
		}
	}
}

// report fails the test for each kind of element whose id was absent or rejected.
func (s *renderedIDSweep) report(t *testing.T) {
	t.Helper()
	for _, what := range slices.Sorted(maps.Keys(s.failures)) {
		t.Errorf("%d x %s, e.g. %s", s.failures[what], what, s.examples[what])
	}
	for _, what := range slices.Sorted(maps.Keys(s.counts)) {
		t.Logf("%d x %s", s.counts[what], what)
	}
	t.Logf("%d element ids read back, %d rejected", s.checked, sum(s.failures))
	if s.checked == 0 {
		t.Fatal("no rendered element was checked")
	}
}

func sum(counts map[string]int) int {
	total := 0
	for _, n := range counts {
		total += n
	}
	return total
}

// declaredViews are the qualified names of the views declared under scope.
func declaredViews(index *symbols.Index, scope *symbols.Scope) []string {
	var views []string
	for _, sym := range scope.AllMembers() {
		if semantics.IsView(sym) && sym.Named() {
			views = append(views, index.GetFQN(sym))
		}
		if sym.Scope != nil {
			views = append(views, declaredViews(index, sym.Scope)...)
		}
	}
	return views
}
