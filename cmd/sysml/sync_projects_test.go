package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/flexo"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// viewedModel is two owner projects and one that only holds views of them.
const viewedModel = `package Lib { private import IdentityMetadata::*; @ProjectRef { projectId = "lib"; branch = "main"; } @ElementId { id = "lib"; }
	metadata def systemRequirement { @ElementId { id = "tag"; } }
	#systemRequirement requirement def R1 { @ElementId { id = "r1"; } doc /* first */ }
}
package Car { private import IdentityMetadata::*; @ProjectRef { projectId = "car"; branch = "main"; } @ElementId { id = "car"; }
	part def Vehicle { @ElementId { id = "vehicle"; }
		variation part engine { @ElementId { id = "engine"; }
			variant part electric { @ElementId { id = "electric"; } }
			variant part gas { @ElementId { id = "gas"; } }
		}
	}
	part v1 : Vehicle { @ElementId { id = "v1"; } part redefines engine = engine::electric { @ElementId { id = "v1e"; } } }
}
package Views { private import IdentityMetadata::*; @ProjectRef { projectId = "views"; branch = "main"; } @ElementId { id = "views"; }
	view reqs { @ElementId { id = "reqs"; } expose Lib::**; filter @Lib::systemRequirement; }
	view cars { @ElementId { id = "cars"; } expose Car::**; }
}
`

// projectStacks is one fake stack per project behind one endpoint.
type projectStacks struct {
	server *httptest.Server
	of     map[string]*fakeStack
}

var projectPath = regexp.MustCompile(`/(?:repos|projects)/([^/]+)/`)

func newProjectStacks(t *testing.T, model string) *projectStacks {
	t.Helper()
	stacks := &projectStacks{of: map[string]*fakeStack{}}
	parts, err := reposync.Split(liveGraph(t, model))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		graph := carriedGraph(t, part.Graph)
		stacks.of[part.Scope.ProjectID] = &fakeStack{graph: graph, head: "commit-0", versions: map[string]*rdf.Graph{"commit-0": graph}}
	}
	stacks.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := projectPath.FindStringSubmatch(r.URL.Path)
		if at == nil || stacks.of[at[1]] == nil {
			http.NotFound(w, r)
			return
		}
		stacks.of[at[1]].serve(w, r)
	}))
	t.Cleanup(stacks.server.Close)
	return stacks
}

// carriedGraph is a graph less the properties a repository has no place for.
func carriedGraph(t *testing.T, graph *rdf.Graph) *rdf.Graph {
	t.Helper()
	out := rdf.NewGraphWithCapacity(graph.Len())
	for _, triple := range graph.Triples() {
		_, carried, err := flexo.Representation{}.Carry(triple)
		if err != nil {
			t.Fatal(err)
		}
		if carried || triple.Predicate.Value == rdf.RDFType || rdf.IsAnnotationJSON(triple.Predicate.Value) {
			out.AddTriple(triple)
		}
	}
	return out
}

func (s *projectStacks) command(binary string, args ...string) *exec.Cmd {
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), flexo.EnvToken+"=test-token", flexo.EnvLayer1URL+"="+s.server.URL)
	return cmd
}

// wantPosted checks how many commits each project took.
func (s *projectStacks) wantPosted(t *testing.T, lib, car, views int, out string) {
	t.Helper()
	for project, want := range map[string]int{"lib": lib, "car": car, "views": views} {
		if got := len(s.of[project].posted()); got != want {
			t.Errorf("project %s took %d commit(s), want %d:\n%s", project, got, want, out)
		}
	}
}

func editedModel(t *testing.T, pairs ...string) string {
	t.Helper()
	out := viewedModel
	for i := 0; i < len(pairs); i += 2 {
		if strings.Count(out, pairs[i]) != 1 {
			t.Fatalf("%q does not occur once in the model", pairs[i])
		}
		out = strings.Replace(out, pairs[i], pairs[i+1], 1)
	}
	return out
}

func TestSyncApplyWritesEachProjectToItsOwnBranch(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, "/* first */", "/* second */", "part v1 :", "part w1 :"))

	out, code := exitCode(t, stacks.command(binary, model, "-sync-diff", stacks.server.URL))
	if code != 0 {
		t.Fatalf("dry run: exit %d:\n%s", code, out)
	}
	for _, scope := range []string{"project lib branch main", "project car branch main", "project views branch main"} {
		if !strings.Contains(out, "sync diff against "+scope) {
			t.Errorf("no change set for %s:\n%s", scope, out)
		}
	}
	stacks.wantPosted(t, 0, 0, 0, out)

	out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 0 {
		t.Fatalf("apply: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
	if body := string(stacks.of["lib"].posted()[0]); !strings.Contains(body, "second") || strings.Contains(body, "w1") {
		t.Errorf("the library's commit is not its own edit alone:\n%s", body)
	}
	if body := string(stacks.of["car"].posted()[0]); !strings.Contains(body, `"identity":{"@id":"v1"}`) || strings.Contains(body, "second") {
		t.Errorf("the car's commit is not its own edit alone:\n%s", body)
	}
	file, err := reposync.LoadStateFile(model + ".sync.json")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, state := range file.Projects {
		seen[state.ProjectID] = state.LastSeenCommit
	}
	if len(seen) != 3 || seen["lib"] != "commit-1" || seen["car"] != "commit-1" || seen["views"] != "commit-0" {
		t.Errorf("last-seen commits %v", seen)
	}

	out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 0 || strings.Count(out, "nothing to change") != 3 {
		t.Errorf("second run: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
}

// One project's refusal keeps every other's edit from being written.
func TestSyncApplyRefusesEveryProjectWithOne(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	for _, tc := range []struct {
		name, old, new, want string
	}{
		{"view exit", "#systemRequirement requirement", "requirement", "-sync-confirm-view-exits"},
		{"variant selection", "engine::electric", "engine::gas", "the model selects Car::Vehicle::engine::gas where the repository branch selects Car::Vehicle::engine::electric"},
		{"derived id", "metadata def systemRequirement", "part def Added; metadata def systemRequirement", "Lib::Added has none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stacks := newProjectStacks(t, viewedModel)
			model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, "/* first */", "/* second */", "part v1 :", "part w1 :", tc.old, tc.new))
			out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-confirm-deletes"))
			if code != 1 || !strings.Contains(out, "refused to apply for project") || !strings.Contains(out, tc.want) {
				t.Errorf("exit %d:\n%s", code, out)
			}
			stacks.wantPosted(t, 0, 0, 0, out)
			if _, err := os.Stat(model + ".sync.json"); !os.IsNotExist(err) {
				t.Error("a refused apply wrote sync state")
			}
		})
	}
}

func TestSyncApplyConfirmsAViewExitApartFromDeletes(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, "#systemRequirement requirement", "requirement"))

	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-confirm-view-exits"))
	if code != 1 || !strings.Contains(out, "delete(s) need explicit confirmation") {
		t.Errorf("confirming the exit confirmed the deletes too: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 0, 0, out)
	out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-confirm-view-exits", "-sync-confirm-deletes"))
	if code != 0 {
		t.Errorf("confirmed: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 0, 0, out)
	out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 0 {
		t.Errorf("second run: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 0, 0, out)
}

// Each project is diffed against what its own branch held at its own commit.
func TestSyncApplyKeepsABaselinePerProject(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", viewedModel)
	if out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL)); code != 0 {
		t.Fatalf("first run: exit %d:\n%s", code, out)
	}
	elsewhere, err := reposync.Split(liveGraph(t, editedModel(t, "part v1 :", "part x1 :")))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range elsewhere {
		if part.Scope.ProjectID == "car" {
			stacks.of["car"].edit(part.Graph)
		}
	}
	writeModel(t, filepath.Dir(model), "model.sysml", editedModel(t, "/* first */", "/* second */", "part v1 :", "part w1 :"))
	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 1 || !strings.Contains(out, "conflict v1") || !strings.Contains(out, "changed in the repository since") || strings.Contains(out, "conflict r1") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 0, 0, out)
}

// A base file of one project leaves the others the commit the state saw them at.
func TestSyncApplyKeepsTheBaselineABaseFileLeavesOut(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	dir := t.TempDir()
	model := writeModel(t, dir, "model.sysml", viewedModel)
	if out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL)); code != 0 {
		t.Fatalf("first run: exit %d:\n%s", code, out)
	}
	base := filepath.Join(dir, "lib.ttl")
	if err := os.WriteFile(base, rdf.WriteTurtle(liveGraph(t, viewedModel[:strings.Index(viewedModel, "package Car")])), 0o644); err != nil {
		t.Fatal(err)
	}
	elsewhere, err := reposync.Split(liveGraph(t, editedModel(t, "part v1 :", "part x1 :")))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range elsewhere {
		if part.Scope.ProjectID == "car" {
			stacks.of["car"].edit(part.Graph)
		}
	}
	writeModel(t, dir, "model.sysml", editedModel(t, "part v1 :", "part w1 :"))
	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-base", base))
	if code != 1 || !strings.Contains(out, "conflict v1") || !strings.Contains(out, "changed in the repository since") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 0, 0, out)
}

// A commit refused once another project's landed keeps that one's record.
func TestSyncApplyRecordsTheProjectsWrittenBeforeAFailure(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, "/* first */", "/* second */", "part v1 :", "part w1 :"))
	stacks.of["lib"].set(func(s *fakeStack) { s.refuse = true })

	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 1 || !strings.Contains(out, "apply failed: project lib branch main") || !strings.Contains(out, "failed     update   Lib__R1") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 1, 0, out)
	state, err := os.ReadFile(model + ".sync.json")
	if err != nil || !strings.Contains(string(state), `"projectId": "car"`) || strings.Contains(string(state), `"projectId": "lib"`) {
		t.Errorf("sync state %v:\n%s", err, state)
	}

	stacks.of["lib"].set(func(s *fakeStack) { s.refuse = false })
	out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 0 {
		t.Errorf("rerun: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
}

// Only the ids of a project whose commit landed are the repository's to declare.
func TestSyncApplyListsTheMintedIDsThatLanded(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	dir := t.TempDir()
	model := writeModel(t, dir, "model.sysml", editedModel(t,
		"metadata def systemRequirement", "part def InLib; metadata def systemRequirement",
		"part def Vehicle {", "part def InCar; part def Vehicle {"))
	stacks.of["lib"].set(func(s *fakeStack) { s.refuse = true })
	annotated := filepath.Join(dir, "annotated.sysml")
	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-mint-ids", "-sync-annotate", annotated))
	_, byHand, listed := strings.Cut(out, "declare the ids the repository now holds by hand")
	if code != 1 || !listed || !strings.Contains(byHand, "Car::InCar") || strings.Contains(byHand, "Lib::InLib") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 1, 0, out)

	stacks.of["lib"].set(func(s *fakeStack) { s.refuse = false })
	declared := editedModel(t,
		"metadata def systemRequirement", "part def InLib; metadata def systemRequirement",
		"part def Vehicle {", "part def InCar; part def Vehicle {")
	_, clauses, _ := strings.Cut(byHand, "\n")
	if err := os.WriteFile(model, []byte(declared+clauses), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, code = exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-mint-ids", "-sync-annotate", annotated)); code != 0 {
		t.Errorf("rerun with the listed ids declared: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
}

// A commit naming an element whose own project then refused it leaves an id no
// branch holds; the next sync still goes through.
func TestSyncApplyRetriesAReferenceThatLandedFirst(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	edited := editedModel(t,
		"metadata def systemRequirement", "part def Added; metadata def systemRequirement",
		"part v1 : Vehicle {", "part v1 : Vehicle, Lib::Added {")
	minted := regexp.MustCompile(`Lib::Added \(minted id ([0-9a-f-]+)\)`)
	for _, tc := range []struct {
		name     string
		retry    func(id string) string
		mints    bool
		lib, car int
	}{
		{"minted again", func(string) string { return edited }, true, 1, 2},
		{"declared", func(id string) string {
			return edited + "metadata : IdentityMetadata::ElementId about Lib::Added { id = \"" + id + "\"; }\n"
		}, false, 1, 1},
		{"undone", func(string) string { return viewedModel }, false, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stacks := newProjectStacks(t, viewedModel)
			dir := t.TempDir()
			model := writeModel(t, dir, "model.sysml", viewedModel)
			sync := func(flags ...string) (string, int) {
				return exitCode(t, stacks.command(binary, append([]string{model, "-sync-apply", stacks.server.URL, "-sync-confirm-deletes"}, flags...)...))
			}
			mint := []string{"-sync-mint-ids", "-sync-annotate", filepath.Join(dir, "annotated.sysml")}
			if out, code := sync(); code != 0 {
				t.Fatalf("first sync: exit %d:\n%s", code, out)
			}
			writeModel(t, dir, "model.sysml", edited)
			stacks.of["lib"].set(func(s *fakeStack) { s.refuse = true })
			out, code := sync(mint...)
			id := minted.FindStringSubmatch(out)
			if code != 1 || id == nil {
				t.Fatalf("partial apply: exit %d:\n%s", code, out)
			}
			stacks.wantPosted(t, 0, 1, 0, out)

			stacks.of["lib"].set(func(s *fakeStack) { s.refuse = false })
			writeModel(t, dir, "model.sysml", tc.retry(id[1]))
			if !tc.mints {
				mint = nil
			}
			writeModel(t, dir, "exit.sysml", strings.Replace(tc.retry(id[1]), "#systemRequirement requirement", "requirement", 1))
			out, code = exitCode(t, stacks.command(binary, filepath.Join(dir, "exit.sysml"), "-sync-diff", stacks.server.URL, "-sync-state", model+".sync.json", "-sync-mint-ids"))
			if code != 1 || !strings.Contains(out, "-sync-confirm-view-exits") {
				t.Errorf("view exit: exit %d:\n%s", code, out)
			}
			if out, code = sync(mint...); code != 0 {
				t.Errorf("retry: exit %d:\n%s", code, out)
			}
			stacks.wantPosted(t, tc.lib, tc.car, 0, out)
			if out, code = exitCode(t, stacks.command(binary, model, "-sync-diff", stacks.server.URL)); !tc.mints && (code != 0 || strings.Count(out, "nothing to change") != 3) {
				t.Errorf("after the retry: exit %d:\n%s", code, out)
			}
		})
	}
}

// An id minted in one project is the one the others reference, and the
// annotated model that declares it has nothing left to sync.
func TestSyncApplyMintsAcrossProjects(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	dir := t.TempDir()
	model := writeModel(t, dir, "model.sysml", editedModel(t,
		"metadata def systemRequirement", "part def Added; metadata def systemRequirement",
		"part v1 : Vehicle {", "part v1 : Vehicle, Lib::Added {"))
	annotated := filepath.Join(dir, "annotated.sysml")
	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL, "-sync-mint-ids", "-sync-annotate", annotated))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
	out, code = exitCode(t, stacks.command(binary, annotated, "-sync-apply", stacks.server.URL))
	if code != 0 || strings.Count(out, "nothing to change") != 3 {
		t.Errorf("annotated model: exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 1, 1, 0, out)
}

func TestSyncDiffOfSeveralProjectsReadsAGraphFile(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	dir := t.TempDir()
	model := writeModel(t, dir, "model.sysml", editedModel(t, "/* first */", "/* second */"))
	repo := filepath.Join(dir, "repo.ttl")
	if err := os.WriteFile(repo, rdf.WriteTurtle(liveGraph(t, viewedModel)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := exitCode(t, exec.Command(binary, model, "-sync-diff", repo, "-sync-base", repo))
	if code != 0 || strings.Count(out, "nothing to change") != 2 || !strings.Contains(out, "update ") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	unscoped := filepath.Join(dir, "unscoped.ttl")
	if err := os.WriteFile(unscoped, rdf.WriteTurtle(liveGraph(t, "package P;")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-sync-diff", unscoped}, {"-sync-diff", repo, "-sync-base", unscoped}} {
		out, code = exitCode(t, exec.Command(binary, append([]string{model}, args...)...))
		if code == 0 || !strings.Contains(out, "names no project") {
			t.Errorf("%v: exit %d:\n%s", args, code, out)
		}
	}
}

func TestSyncRefusesOneLiveProjectUnderTwoScopes(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, `projectId = "car";`, `projectId = "lib"; org = "sysmlv2";`))
	out, code := exitCode(t, stacks.command(binary, model, "-sync-diff", stacks.server.URL))
	if code == 0 || !strings.Contains(out, "one project of the stack") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A branch that moved while the change sets were computed refuses the run
// before another project's commit is posted.
func TestSyncApplyChecksEveryHeadBeforeWriting(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	binary := buildCLI(t)
	stacks := newProjectStacks(t, viewedModel)
	model := writeModel(t, t.TempDir(), "model.sysml", editedModel(t, "/* first */", "/* second */", "part v1 :", "part w1 :"))
	stacks.of["lib"].set(func(s *fakeStack) { s.drift = true })
	out, code := exitCode(t, stacks.command(binary, model, "-sync-apply", stacks.server.URL))
	if code != 1 || !strings.Contains(out, "apply failed: project lib branch main") || !strings.Contains(out, "moved from commit") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	stacks.wantPosted(t, 0, 0, 0, out)
	if _, err := os.Stat(model + ".sync.json"); !os.IsNotExist(err) {
		t.Error("a refused apply wrote sync state")
	}
}
