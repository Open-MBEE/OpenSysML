package writethrough_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/flexo"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/writethrough"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// model is two owner projects and one that only holds views of them.
const model = `// the library
package Lib { // its header
 private import IdentityMetadata::*; @ProjectRef { projectId = "lib"; branch = "main"; } @ElementId { id = "lib"; }
	metadata def systemRequirement { @ElementId { id = "tag"; } }
	metadata def hidden { @ElementId { id = "hidden"; } }
	#systemRequirement requirement def R1 { @ElementId { id = "r1"; } doc /* first */ }
	requirement def R2 { @ElementId { id = "r2"; } }
	requirement def Unnamed;
	part def Engine { @ElementId { id = "engine"; } }
	variation part def EngineChoice :> Engine { @ElementId { id = "choice"; } variant part electric : Engine; variant part gas : Engine; }
}
package Car { private import IdentityMetadata::*; @ProjectRef { projectId = "car"; branch = "main"; } @ElementId { id = "car"; }
	enum def Color { @ElementId { id = "color"; } enum red; enum blue; }
	part def Vehicle { @ElementId { id = "vehicle"; }
		attribute paint : Color = Color::red { @ElementId { id = "paint"; } }
		variation part engine : Lib::Engine { @ElementId { id = "vengine"; } variant part electric { @ElementId { id = "electric"; } } variant part gas { @ElementId { id = "gas"; } } }
	}
	part v1 : Vehicle { @ElementId { id = "v1"; } part redefines engine = engine::electric { @ElementId { id = "v1e"; } } }
	part v2 : Lib::EngineChoice::gas { @ElementId { id = "v2"; } }
}
package Views { private import IdentityMetadata::*; @ProjectRef { projectId = "views"; branch = "main"; } @ElementId { id = "views"; }
	view reqs { @ElementId { id = "reqs"; } expose Lib::**; filter @Lib::systemRequirement; }
	view visible { @ElementId { id = "visible"; } expose Lib::R2; filter not @Lib::hidden; }
	view cars { @ElementId { id = "cars"; } expose Car::**; }
}
`

func graphOf(t *testing.T, notation string) *rdf.Graph {
	t.Helper()
	graph, err := convert.SysMLToRDF("model.sysml", []byte(notation))
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

func partsOf(t *testing.T, graph *rdf.Graph) []reposync.Part {
	t.Helper()
	parts, err := reposync.Split(graph)
	if err != nil {
		t.Fatal(err)
	}
	return parts
}

// stored is a graph as a branch gives it back: what the repository carries,
// every node an element, in no order but the one a collection's annotation records.
func stored(t *testing.T, graph *rdf.Graph) *rdf.Graph {
	t.Helper()
	out := rdf.NewGraph()
	asElement := func(term rdf.Term) rdf.Term {
		if id, ok := strings.CutPrefix(term.Value, rdf.Expression); ok && term.IsIRI() {
			return rdf.IRI(rdf.Element + id)
		}
		return term
	}
	for _, triple := range slices.Backward(graph.Triples()) {
		class := graph.Type(triple.Subject)
		triple.Subject, triple.Object = asElement(triple.Subject), asElement(triple.Object)
		if rdf.IsAnnotationJSON(triple.Predicate.Value) || triple.Predicate.Value == rdf.RDFType {
			out.AddTriple(triple)
			continue
		}
		carried, ok, err := flexo.Representation{}.Carry(triple)
		if err != nil {
			t.Fatal(err)
		}
		if ok && strings.HasPrefix(class, rdf.SysML) {
			out.AddTriple(carried)
		}
	}
	return out
}

// review diffs each project of local against what repository holds of it and
// reviews the sets, returned by project id.
func review(t *testing.T, local, repository string, diff reposync.Options, confirmExits bool) map[string]*reposync.ChangeSet {
	t.Helper()
	diff.Representation = flexo.Representation{}
	graph := graphOf(t, local)
	held := map[string]*rdf.Graph{}
	if repository != "" {
		for _, part := range partsOf(t, graphOf(t, repository)) {
			held[part.Scope.ProjectID] = stored(t, part.Graph)
		}
	}
	parts := partsOf(t, graph)
	branches := make([]writethrough.Branch, len(parts))
	for i, part := range parts {
		if branches[i].Repository = held[part.Scope.ProjectID]; branches[i].Repository == nil {
			branches[i].Repository = rdf.NewGraph()
		}
	}
	projects, err := writethrough.Diff(graph, parts, branches, writethrough.Options{Diff: diff, ConfirmViewExits: confirmExits})
	if err != nil {
		t.Fatal(err)
	}
	sets := map[string]*reposync.ChangeSet{}
	for _, project := range projects {
		sets[project.Scope.ProjectID] = project.Set
	}
	return sets
}

func edit(t *testing.T, old, new string) string {
	t.Helper()
	if strings.Count(model, old) != 1 {
		t.Fatalf("%q occurs %d times in the model", old, strings.Count(model, old))
	}
	return strings.ReplaceAll(strings.Replace(model, old, new, 1), "part v1 : Vehicle", "part v1 : "+typeName(new))
}

// typeName is what v1 is typed by after an edit: a rename of Vehicle carries it along.
func typeName(new string) string {
	if new == "part def Truck" {
		return "Truck"
	}
	return "Vehicle"
}

func TestReview(t *testing.T) {
	t.Parallel()
	const untagged = `requirement def R1`
	for _, tc := range []struct {
		name, old, new string
		confirmExits   bool
		want           map[string]reposync.ConflictKind // "project/id" of every conflict
	}{
		{name: "content edit", old: "/* first */", new: "/* second */"},
		{name: "rename by declared id", old: "part def Vehicle", new: "part def Truck"},
		{name: "tag dropped", old: "#systemRequirement requirement def R1", new: untagged,
			want: map[string]reposync.ConflictKind{"lib/r1": reposync.ConflictViewExit}},
		{name: "tag dropped, confirmed", old: "#systemRequirement requirement def R1", new: untagged, confirmExits: true},
		{name: "hiding tag added", old: "requirement def R2", new: "#hidden requirement def R2",
			want: map[string]reposync.ConflictKind{"lib/r2": reposync.ConflictViewExit}},
		{name: "view narrowed", old: "expose Lib::**; filter @Lib::systemRequirement;", new: "expose Lib::R2;"},
		{name: "view filter dropped", old: "expose Lib::**; filter @Lib::systemRequirement;", new: "expose Lib::**;"},
		{name: "view deleted", old: `	view reqs { @ElementId { id = "reqs"; } expose Lib::**; filter @Lib::systemRequirement; }` + "\n", new: ""},
		{name: "element deleted", old: `	requirement def R2 { @ElementId { id = "r2"; } }` + "\n", new: "\tpart def R2;\n",
			want: map[string]reposync.ConflictKind{"lib/Lib__R2": reposync.ConflictDerivedID, "lib/Lib__R2_om": reposync.ConflictDerivedID}},
		{name: "derived rename", old: "requirement def Unnamed;", new: "requirement def Renamed;",
			want: map[string]reposync.ConflictKind{
				"lib/Lib__Unnamed": reposync.ConflictDerivedID, "lib/Lib__Unnamed_om": reposync.ConflictDerivedID,
				"lib/Lib__Renamed": reposync.ConflictDerivedID, "lib/Lib__Renamed_om": reposync.ConflictDerivedID}},
		{name: "variant rebound", old: "engine::electric {", new: "engine::gas {",
			want: map[string]reposync.ConflictKind{"car/v1e": reposync.ConflictVariantSelection}},
		{name: "variant retyped", old: "EngineChoice::gas", new: "EngineChoice::electric",
			want: map[string]reposync.ConflictKind{"car/v2": reposync.ConflictVariantSelection}},
		{name: "selection dropped", old: "engine = engine::electric {", new: "engine {",
			want: map[string]reposync.ConflictKind{"car/v1e": reposync.ConflictVariantSelection}},
		{name: "enumerated value", old: "Color::red", new: "Color::blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := map[string]reposync.ConflictKind{}
			sets := review(t, edit(t, tc.old, tc.new), model, reposync.Options{ConfirmDeletes: true}, tc.confirmExits)
			changed := 0
			for project, set := range sets {
				changed += len(set.Changes)
				for _, change := range set.Changes {
					if change.Kind == reposync.KindConflict {
						got[project+"/"+change.ID] = change.Conflict
					}
				}
			}
			if changed == 0 {
				t.Error("the edit changed nothing")
			}
			for at, kind := range tc.want {
				if got[at] != kind {
					t.Errorf("%s: conflict %q, want %q", at, got[at], kind)
				}
			}
			for at, kind := range got {
				if tc.want[at] == "" {
					t.Errorf("%s: unexpected conflict %q", at, kind)
				}
			}
			if t.Failed() {
				for _, set := range sets {
					t.Log(set.Text())
				}
			}
		})
	}
}

// A deleted element comes back from its branch whole, its multiplicity and value with it.
func TestReviewOfADeletedNestedElement(t *testing.T) {
	t.Parallel()
	const last = `part redefines engine = engine::electric { @ElementId { id = "v1e"; } }`
	for name, declaration := range map[string]string{
		"typed part":       `part sensor : Lib::Engine { @ElementId { id = "sensor"; } }`,
		"untyped part":     `part sensor { @ElementId { id = "sensor"; } }`,
		"attribute":        `attribute sensor { @ElementId { id = "sensor"; } }`,
		"multiplicity":     `part sensor [4] { @ElementId { id = "sensor"; } }`,
		"value":            `attribute sensor = 3 + 4 { @ElementId { id = "sensor"; } }`,
		"no declared id":   `part sensor;`,
		"nested further":   `part sensor { @ElementId { id = "sensor"; } attribute limit = 3 { @ElementId { id = "limit"; } } }`,
		"id like a suffix": `part sensor { @ElementId { id = "v1_part"; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sets := review(t, model, edit(t, last, last+" "+declaration), reposync.Options{ConfirmDeletes: true}, false)
			// A view edit of an element that declares no id is refused as any other.
			want, conflict := reposync.KindDelete, reposync.ConflictKind("")
			if name == "no declared id" {
				want, conflict = reposync.KindConflict, reposync.ConflictDerivedID
			}
			found := slices.ContainsFunc(sets["car"].Changes, func(change reposync.Change) bool {
				return change.QualifiedName == "Car::v1::sensor" && change.Kind == want && change.Conflict == conflict
			})
			if !found || (sets["car"].Appliable() == nil) != (want == reposync.KindDelete) {
				t.Errorf("want a %s of the sensor:\n%s", want, sets["car"].Text())
			}
		})
	}
}

func TestReviewOfAnUnchangedModel(t *testing.T) {
	t.Parallel()
	for project, set := range review(t, model, model, reposync.Options{}, false) {
		if len(set.Changes) != 0 {
			t.Errorf("%s:\n%s", project, set.Text())
		}
	}
}

// A new element's minted id is the one every project's reference to it names.
func TestDiffSharesMintedIDs(t *testing.T) {
	t.Parallel()
	local := edit(t, "part v2 : Lib::EngineChoice::gas {", "part v3 : Lib::Added { @ElementId { id = \"v3\"; } }\n\tpart v2 : Lib::EngineChoice::gas {")
	local = strings.Replace(local, "requirement def Unnamed;", "requirement def Unnamed;\n\tpart def Added;", 1)
	minted := 0
	sets := review(t, local, model, reposync.Options{MintIDs: true, NewID: func() (string, error) {
		minted++
		return fmt.Sprintf("minted-%d", minted), nil
	}}, false)
	id := sets["lib"].Mints()["Lib__Added"]
	if minted != 1 || id != "minted-1" {
		t.Fatalf("minted %d id(s), Added %q:\n%s", minted, id, sets["lib"].Text())
	}
	named := false
	for _, change := range sets["car"].Changes {
		for _, triple := range change.Content {
			named = named || triple.Object == rdf.IRI(rdf.Element+id)
			if triple.Object == rdf.IRI(rdf.Element+"Lib__Added") {
				t.Errorf("%s still names the derived id by %s", change.ID, triple.Predicate.Value)
			}
		}
	}
	if !named {
		t.Errorf("no change of the referencing project names %s:\n%s", id, sets["car"].Text())
	}
}

// An import names its target's owning membership, whose id derives from the minted one.
func TestDiffNamesTheMembershipOfAMintedElement(t *testing.T) {
	t.Parallel()
	local := edit(t, "requirement def Unnamed;", "requirement def Unnamed; part def Added;")
	local = strings.Replace(local, "\tenum def Color", "\tprivate import Lib::Added;\n\tenum def Color", 1)
	sets := review(t, local, model, reposync.Options{MintIDs: true, NewID: func() (string, error) { return "minted", nil }}, false)
	named := false
	for _, change := range sets["car"].Changes {
		for _, triple := range change.Content {
			named = named || triple.Object == rdf.IRI(rdf.Element+"minted_om")
			if triple.Object == rdf.IRI(rdf.Element+"Lib__Added_om") {
				t.Errorf("%s still names the derived membership by %s", change.ID, triple.Predicate.Value)
			}
		}
	}
	if !named {
		t.Errorf("no change of the importing project names minted_om:\n%s", sets["car"].Text())
	}
}

// An id two projects use names, in a branch, the one the model's project references.
func TestReviewTellsAnIDTwoProjectsUseApart(t *testing.T) {
	t.Parallel()
	declared := edit(t, "variant part gas : Engine;", `variant part gas : Engine { @ElementId { id = "lgas"; } }`)
	twin := strings.NewReplacer("package Lib {", "package Aux {", `projectId = "lib"`, `projectId = "aux"`).Replace(declared[strings.Index(declared, "package Lib"):strings.Index(declared, "package Car")])
	repository := declared + twin
	local := strings.Replace(repository, "part v2 :", "part w2 :", 1)
	set := review(t, local, repository, reposync.Options{}, false)["car"]
	if set.Conflicts() != 0 || len(set.Changes) == 0 {
		t.Errorf("a rename is refused:\n%s", set.Text())
	}
}

// A view may expose a nested project created with it, or one the branch has.
func TestReviewOfAnExposedNestedProject(t *testing.T) {
	t.Parallel()
	repository := edit(t, "view cars {", `package Inner { @ProjectRef { projectId = "inner"; branch = "main"; } @ElementId { id = "inner"; } part def P { @ElementId { id = "p"; } } }
	view inner { @ElementId { id = "vinner"; } expose Inner; expose Lib; }
	view cars {`)
	for id, set := range review(t, repository, repository, reposync.Options{}, false) {
		if len(set.Changes) != 0 {
			t.Errorf("%s is not as its branch holds it:\n%s", id, set.Text())
		}
	}
	for id, set := range review(t, strings.Replace(repository, "part def P {", "part def Q {", 1), repository, reposync.Options{}, false) {
		if set.Conflicts() != 0 || (len(set.Changes) != 0) != (id == "inner") {
			t.Errorf("%s:\n%s", id, set.Text())
		}
	}
}

// The filter a view inherits from its definition decides what it shows, and an
// element another view still shows has not left the views.
func TestReviewReadmitsAgainstEveryView(t *testing.T) {
	t.Parallel()
	const own = "view reqs { @ElementId { id = \"reqs\"; } expose Lib::**; filter @Lib::systemRequirement; }"
	const inherited = `view def Tagged { filter @Lib::systemRequirement; }
	view reqs : Tagged { @ElementId { id = "reqs"; } expose Lib::**; }`
	for _, tc := range []struct {
		name, views string
		exits       int
	}{
		{"inherited filter", inherited, 1},
		{"shown by another view", inherited + "\n\tview all { expose Lib::**; }", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			was := edit(t, own, tc.views)
			is := strings.Replace(was, "#systemRequirement requirement def R1", "requirement def R1", 1)
			set := review(t, is, was, reposync.Options{ConfirmDeletes: true}, false)["lib"]
			if set.ViewExits() != tc.exits || set.Conflicts() != tc.exits {
				t.Errorf("want %d view exit(s) and no other conflict:\n%s", tc.exits, set.Text())
			}
		})
	}
}

// Without a view of another project, edits go to their projects unreviewed.
func TestReviewOfProjectsNoViewShows(t *testing.T) {
	t.Parallel()
	was := model[:strings.Index(model, "package Views")]
	for project, set := range review(t, strings.Replace(was, "requirement def Unnamed;", "requirement def Renamed;", 1), was, reposync.Options{ConfirmDeletes: true}, false) {
		if set.Conflicts() != 0 {
			t.Errorf("%s:\n%s", project, set.Text())
		}
	}
}

// A project nested in another's namespace is reviewed under the names it has there.
func TestReviewOfANestedProject(t *testing.T) {
	t.Parallel()
	nest := func(model string) string {
		return `package 'The Outer' { @IdentityMetadata::ProjectRef { projectId = "outer"; branch = "main"; } @IdentityMetadata::ElementId { id = "outer"; }
` + model + "}\n"
	}
	was := nest(strings.NewReplacer("Lib::", "'The Outer'::Lib::", "Car::", "'The Outer'::Car::").Replace(model))
	is := strings.Replace(strings.Replace(was, "#systemRequirement requirement def R1", "requirement def R1", 1), "engine::electric {", "engine::gas {", 1)
	sets := review(t, is, was, reposync.Options{ConfirmDeletes: true}, false)
	got := map[string]reposync.ConflictKind{}
	for project, set := range sets {
		for _, change := range set.Changes {
			if change.Kind == reposync.KindConflict {
				got[project+"/"+change.ID] = change.Conflict
			}
		}
	}
	want := map[string]reposync.ConflictKind{"lib/r1": reposync.ConflictViewExit, "car/v1e": reposync.ConflictVariantSelection}
	if !maps.Equal(got, want) {
		t.Errorf("conflicts %v, want %v\n%s%s", got, want, sets["lib"].Text(), sets["car"].Text())
	}
}

// A first sync creates every project, and no view showed anything before it.
func TestReviewOfAFirstSync(t *testing.T) {
	t.Parallel()
	for project, set := range review(t, model, "", reposync.Options{MintIDs: true}, false) {
		if len(set.Changes) == 0 || set.Conflicts() != 0 {
			t.Errorf("%s:\n%s", project, set.Text())
		}
	}
}
