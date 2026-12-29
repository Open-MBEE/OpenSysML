package reposync_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const ownerOne = `package Powertrain {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "p1"; branch = "main"; }
	@ElementId { id = "powertrain"; }
	part def Engine {
		@ElementId { id = "engine"; }
		attribute mass = 2 + 3 { @ElementId { id = "mass"; } }
	}
}
`

const ownerTwo = `package Vehicle {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "p2"; branch = "release"; }
	@ElementId { id = "vehicle"; }
	part def Car {
		@ElementId { id = "car"; }
		part engine : Powertrain::Engine { @ElementId { id = "car-engine"; } }
	}
}
`

const viewProject = `package Views {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "views"; branch = "main"; }
	@ElementId { id = "views"; }
	view all {
		@ElementId { id = "view-all"; }
		expose Powertrain::**;
		expose Vehicle::**;
	}
}
`

// splitOf splits a graph into its per-project parts, keyed by project id.
func splitOf(t *testing.T, g *rdf.Graph) map[string]*rdf.Graph {
	t.Helper()
	parts, err := reposync.Split(g)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	out := map[string]*rdf.Graph{}
	for _, part := range parts {
		out[part.Scope.ProjectID] = part.Graph
	}
	return out
}

func TestSplitGivesEachProjectItsOwnGraph(t *testing.T) {
	parts, err := reposync.Split(graphOf(t, viewProject+ownerOne+ownerTwo))
	if err != nil {
		t.Fatal(err)
	}
	var scopes []reposync.Scope
	for _, part := range parts {
		scopes = append(scopes, part.Scope)
	}
	want := []reposync.Scope{{ProjectID: "p1", Branch: "main"}, {ProjectID: "p2", Branch: "release"}, {ProjectID: "views", Branch: "main"}}
	if !slices.Equal(scopes, want) {
		t.Fatalf("scopes = %v, want %v", scopes, want)
	}
	for i, ids := range [][]string{{"powertrain", "engine", "mass", "mass_pvalue"}, {"vehicle", "car", "car-engine"}, {"views", "view-all"}} {
		held := map[string]bool{}
		for _, subject := range parts[i].Graph.Subjects() {
			held[rdf.LocalName(subject.Value)] = true
			if strings.Contains(strings.TrimPrefix(subject.Value, rdf.Element), ":") && strings.HasPrefix(subject.Value, rdf.Element) {
				t.Errorf("%s keeps a scope qualifier in its own project's graph", subject.Value)
			}
		}
		for _, id := range ids {
			if !held[id] {
				t.Errorf("%s lacks %s", parts[i].Scope, id)
			}
		}
	}
}

// Each part of a multi-project document is what its project alone would
// export, so a branch that agrees with the project has nothing to change.
func TestSplitPartAgreesWithTheProjectAlone(t *testing.T) {
	composite := splitOf(t, graphOf(t, ownerOne+viewProject))
	alone := splitOf(t, graphOf(t, ownerOne))
	set, err := reposync.Diff(composite["p1"], alone["p1"], reposync.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Changes) != 0 {
		t.Errorf("the project's part differs from the project alone:\n%s", set.Text())
	}
}

// structure drops the source-position annotations, which say where in a
// document an element stands rather than what it is.
func structure(g *rdf.Graph) *rdf.Graph {
	out := rdf.NewGraph()
	for _, triple := range g.Triples() {
		if name, ok := strings.CutPrefix(triple.Predicate.Value, rdf.OpenSysML); ok && (strings.HasPrefix(name, "source") || name == "memberIndex") {
			continue
		}
		out.AddTriple(triple)
	}
	return out
}

// A project nested in another's namespace is a root in its own branch: its
// names and derived ids start at it, and the outer project does not own it.
func TestSplitReRootsANestedProject(t *testing.T) {
	inner := `package Inner {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "inner"; branch = "main"; }
	@ElementId { id = "inner"; }
	part def Named;
	part def Kept { @ElementId { id = "kept"; } attribute n = 1 + 2; }
}
`
	outer := func(body string) string {
		return `package 'The Outer' {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "outer"; branch = "main"; }
	@ElementId { id = "outer"; }
	part def First;
` + body + `}
`
	}
	composite := splitOf(t, graphOf(t, outer(inner)))
	for id, alone := range map[string]*rdf.Graph{"inner": graphOf(t, inner), "outer": graphOf(t, outer(""))} {
		set, err := reposync.Diff(structure(composite[id]), structure(alone), reposync.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(set.Changes) != 0 {
			t.Errorf("%s differs from the project alone:\n%s", id, set.Text())
		}
	}
}

func TestSplitRefusesAnElementOfNoProject(t *testing.T) {
	_, err := reposync.Split(graphOf(t, ownerOne+ownerTwo+"package Loose { part def X; }\n"))
	var unscoped *reposync.UnscopedElementError
	if !errors.As(err, &unscoped) || unscoped.Element != "Loose" {
		t.Fatalf("err = %v, want an UnscopedElementError naming Loose", err)
	}
}

func TestSplitRefusesOneProjectOnTwoBranches(t *testing.T) {
	second := strings.NewReplacer("p2", "p1").Replace(ownerTwo)
	if _, err := reposync.Split(graphOf(t, ownerOne+second+viewProject)); !errors.Is(err, reposync.ErrTwoBranches) {
		t.Fatalf("err = %v, want ErrTwoBranches", err)
	}
}

// A reference out of a project is written by bare id, so one naming an id the
// project also holds would silently change what it refers to.
func TestSplitRefusesACapturedReference(t *testing.T) {
	second := strings.Replace(ownerTwo, `"car"`, `"engine"`, 1)
	_, err := reposync.Split(graphOf(t, ownerOne+second))
	var captured *reposync.CapturedReferenceError
	if !errors.As(err, &captured) || captured.ID != "engine" {
		t.Fatalf("err = %v, want a CapturedReferenceError naming engine", err)
	}
}

// One project's document splits into itself, unscoped elements included.
func TestSplitLeavesASingleProjectWhole(t *testing.T) {
	g := graphOf(t, ownerOne+"package Loose { part def X; }\n")
	parts, err := reposync.Split(g)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || parts[0].Graph != g || parts[0].Scope.ProjectID != "p1" {
		t.Fatalf("parts = %+v, want the graph itself under p1", parts)
	}
}

// Comments and expression values the mapping leaves without an owner go with
// the element that holds them.
func TestSplitKeepsNodesHeldByReferenceAlone(t *testing.T) {
	t.Parallel()
	const notation = `// above the first package
package A { @IdentityMetadata::ProjectRef { projectId = "a"; branch = "main"; }
	// inside
	part def X { attribute p; attribute q = p; }
}
// between the packages
package B { @IdentityMetadata::ProjectRef { projectId = "b"; branch = "main"; }
	part def Y;
}
`
	graph, err := convert.SysMLToRDF("model.sysml", []byte(notation))
	if err != nil {
		t.Fatal(err)
	}
	parts, err := reposync.Split(graph)
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]int{}
	for _, part := range parts {
		for _, subject := range part.Graph.Subjects() {
			if part.Graph.Type(subject) == rdf.OpenSysML+"Note" {
				notes[part.Scope.ProjectID]++
			}
		}
	}
	if notes["a"] != 2 || notes["b"] != 1 {
		t.Errorf("comments per project %v, want 2 in a and 1 in b", notes)
	}
}

// Two projects may use one id, but a third naming both would write one bare id for two elements.
func TestSplitRefusesOneIDForTwoForeignTargets(t *testing.T) {
	second := strings.NewReplacer("Powertrain", "Drivetrain", `"p1"`, `"p3"`, `"powertrain"`, `"drivetrain"`).Replace(ownerOne)
	both := strings.Replace(ownerTwo, "part engine :", "part other : Drivetrain::Engine { @ElementId { id = \"car-other\"; } }\n\t\tpart engine :", 1)
	_, err := reposync.Split(graphOf(t, ownerOne+second+both))
	var ambiguous *reposync.AmbiguousReferenceError
	if !errors.As(err, &ambiguous) || ambiguous.ID != "engine" {
		t.Fatalf("err = %v, want an AmbiguousReferenceError naming engine", err)
	}
}

const nestedInOverview = `package Overview {
	private import IdentityMetadata::*;
	@ProjectRef { projectId = "overview"; branch = "main"; }
	package Vehicles {
		@ProjectRef { projectId = "PROJECT"; branch = "main"; }
		part def Car;
	}
	view shown { expose Vehicles; }
}
`

// An expose of a nested project names its root's membership, as one of a project at the top does.
func TestSplitKeepsAnExposeOfANestedProject(t *testing.T) {
	parts := splitOf(t, graphOf(t, strings.Replace(nestedInOverview, "PROJECT", "vehicles", 1)))
	var exposes []rdf.Term
	for _, subject := range parts["overview"].Subjects() {
		if parts["overview"].Type(subject) == rdf.SysML+"MembershipExpose" {
			exposes = append(exposes, subject)
		}
	}
	if len(exposes) != 1 {
		t.Fatalf("%d exposes, want 1", len(exposes))
	}
	target, ok := parts["overview"].Object(exposes[0], rdf.SysML+"importedMembership")
	if want := rdf.IRI(rdf.Element + "Vehicles_om"); !ok || target != want {
		t.Errorf("exposes %q, want %q", target.Value, want.Value)
	}
}

// So does an expose of a whole project at the top, whose membership no subject of the graph states.
func TestSplitNamesATopProjectByItsBareID(t *testing.T) {
	views := strings.Replace(viewProject, "expose Powertrain::**;", "expose Powertrain;", 1)
	graph := splitOf(t, graphOf(t, ownerOne+ownerTwo+views))["views"]
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value != rdf.SysML+"importedMembership" {
			continue
		}
		if want := rdf.IRI(rdf.Element + "powertrain_om"); triple.Object != want {
			t.Errorf("exposes %q, want %q", triple.Object.Value, want.Value)
		}
		return
	}
	t.Error("the view exposes no membership")
}

// A package repeating the ProjectRef of the project enclosing it is no root of its own.
func TestSplitKeepsAPackageRepeatingItsProject(t *testing.T) {
	parts := splitOf(t, graphOf(t, strings.Replace(nestedInOverview, "PROJECT", "overview", 1)+ownerOne))
	overview := parts["overview"]
	owner, ok := overview.Object(rdf.IRI(rdf.Element+"Overview__Vehicles"), rdf.SysML+"owningMembership")
	if want := rdf.IRI(rdf.Element + "Overview__Vehicles_om"); !ok || owner != want {
		t.Errorf("Vehicles is owned through %q, want %q", owner.Value, want.Value)
	}
}

// An id the package around a nested project declares says nothing about the ids inside it.
func TestSplitReRootsUnderADeclaredIDEqualToTheName(t *testing.T) {
	model := strings.Replace(nestedInOverview, "branch = \"main\"; }", "branch = \"main\"; }\n\t@ElementId { id = \"Overview\"; }", 1)
	parts := splitOf(t, graphOf(t, strings.Replace(model, "PROJECT", "vehicles", 1)))
	if car := rdf.IRI(rdf.Element + "Vehicles__Car"); parts["vehicles"].Type(car) == "" {
		t.Errorf("the nested project does not hold %s: %v", car.Value, parts["vehicles"].Subjects())
	}
}
