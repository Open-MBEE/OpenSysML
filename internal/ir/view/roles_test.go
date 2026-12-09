package view

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// TestGoldenSharedRoles locks the forms of the use cases of the shared-roles fixture under RolesShared: myMachine,
// the subject of all three cases, and actor4, an actor of two, are each one node associated with each case.
func TestGoldenSharedRoles(t *testing.T) {
	rendering := render(t, "shared-roles.sysml", "UseCasePkg::caseView")
	for _, form := range []Form{FormDot, FormMermaid, FormPlantUML, FormD2, FormDrawio, FormText} {
		out, err := rendering.WriteWith(form, Options{Roles: RolesShared})
		if err != nil {
			t.Fatalf("write %s: %v", form, err)
		}
		checkGolden(t, filepath.Join("testdata", "shared-roles."+string(form)+".golden"), out)
		plain, err := rendering.WriteWith(form, Options{})
		if err != nil {
			t.Fatalf("write %s: %v", form, err)
		}
		if plain == out {
			t.Errorf("%s: the shared drawing is the default's", form)
		}
		if separate, _ := rendering.WriteWith(form, Options{Roles: RolesSeparate}); separate != plain {
			t.Errorf("%s: separate differs from the default", form)
		}
	}
}

// roleCounts is how many nodes of the data are named name, by kind.
func roleCounts(data Data, name string) map[string]int {
	counts := map[string]int{}
	for _, node := range data.Nodes {
		if node.Name == name {
			counts[node.Kind]++
		}
	}
	return counts
}

// The default keeps one node for each role of each case; RolesShared leaves one node for the roles agreeing on
// kind, name and type, and every association that ended at a merged node ends at the one kept.
func TestSharedRolesMergeTheIssueModel(t *testing.T) {
	rendering := render(t, "shared-roles.sysml", "UseCasePkg::caseView")
	plain := rendering.DataWith(Options{})
	if got := roleCounts(plain, "myMachine")["subject"]; got != 3 {
		t.Errorf("default draws %d myMachine subjects, want one for each of the 3 cases", got)
	}
	if got := roleCounts(plain, "actor4")["actor"]; got != 2 {
		t.Errorf("default draws %d actor4 actors, want one for each of the 2 cases", got)
	}
	shared := rendering.DataWith(Options{Roles: RolesShared})
	for name, kind := range map[string]string{"myMachine": "subject", "actor4": "actor", "actor1": "actor", "actor3": "actor"} {
		if got := roleCounts(shared, name)[kind]; got != 1 {
			t.Errorf("shared draws %d %s %s nodes, want 1", got, kind, name)
		}
	}
	if len(shared.Nodes) != len(plain.Nodes)-3 {
		t.Errorf("shared draws %d nodes of the default's %d, want 3 fewer", len(shared.Nodes), len(plain.Nodes))
	}
	if len(shared.Edges) != len(plain.Edges) {
		t.Errorf("shared draws %d edges, want the default's %d: a shared role keeps an association with each case", len(shared.Edges), len(plain.Edges))
	}
	ids := map[string]string{}
	for _, node := range shared.Nodes {
		ids[node.ID] = node.Name[strings.LastIndex(node.Name, "::")+1:]
	}
	ends := map[string][]string{}
	for _, edge := range shared.Edges {
		from, to := ids[edge.From], ids[edge.To]
		if from == "" || to == "" {
			t.Errorf("edge %s -> %s ends at a node the shared drawing left out", edge.From, edge.To)
		}
		ends[to] = append(ends[to], from)
	}
	if got := strings.Join(ends["myMachine"], ","); got != ":UseCase1,:UseCase2,:UseCase3" {
		t.Errorf("myMachine is associated with %s, want all three cases", got)
	}
	if got := strings.Join(ends["actor4"], ","); got != ":UseCase1,:UseCase3" {
		t.Errorf("actor4 is associated with %s, want UseCase1 and UseCase3", got)
	}
	if len(rendering.Data().Nodes) != len(plain.Nodes) {
		t.Error("sharing roles changed the rendering it was asked of")
	}
}

// Roles are shared by kind, name and type together: an actor is not a subject of the same name, another type or
// name stays its own node, an inherited role is shared with its origin, and an objective is never shared.
func TestSharedRolesKeepWhatDiffers(t *testing.T) {
	const model = `package P {
	part def Machine; part def User; part def Admin;
	use case def A { subject m : Machine; actor u : User; objective { doc /* a */ } }
	use case def B { subject m : Machine; actor u : Admin; actor v : User; objective { doc /* a */ } }
	use case def C :> A { subject :>> m; actor w : User; }
	use case def D { subject u : User; actor m : Machine; }
	use case def E :> A;
}`
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "P")}, KindCase, "")
	if err != nil {
		t.Fatal(err)
	}
	typed := Shown{ElementTypings: true}
	plain, shared := rendering.DataWith(Options{Show: typed}), rendering.DataWith(Options{Show: typed, Roles: RolesShared})
	if untyped := rendering.DataWith(Options{Roles: RolesShared}); len(untyped.Nodes) != len(shared.Nodes) {
		t.Errorf("shared draws %d nodes with types left out, %d with them drawn", len(untyped.Nodes), len(shared.Nodes))
	}
	count := func(data Data, kind, name, typ string) int {
		n := 0
		for _, node := range data.Nodes {
			if node.Kind == kind && node.Name == name && node.Type == typ {
				n++
			}
		}
		return n
	}
	for _, tc := range []struct {
		kind, name, typ string
		plain, shared   int
	}{
		{"subject", "m", "Machine", 4, 1},
		{"actor", "u", "User", 2, 1},
		{"actor", "u", "Admin", 1, 1},
		{"actor", "v", "User", 1, 1},
		{"actor", "w", "User", 1, 1},
		{"subject", "u", "User", 1, 1},
		{"actor", "m", "Machine", 1, 1},
	} {
		if got := count(plain, tc.kind, tc.name, tc.typ); got != tc.plain {
			t.Errorf("default draws %d %s %s : %s, want %d", got, tc.kind, tc.name, tc.typ, tc.plain)
		}
		if got := count(shared, tc.kind, tc.name, tc.typ); got != tc.shared {
			t.Errorf("shared draws %d %s %s : %s, want %d", got, tc.kind, tc.name, tc.typ, tc.shared)
		}
	}
	objectives := func(data Data) int {
		n := 0
		for _, node := range data.Nodes {
			if node.Kind == "objective" {
				n++
			}
		}
		return n
	}
	if objectives(shared) != objectives(plain) || objectives(plain) < 2 {
		t.Errorf("shared draws %d objectives of the default's %d, want each case's own", objectives(shared), objectives(plain))
	}
	for _, node := range shared.Nodes {
		if node.Kind == "actor" && node.Name == "u" && node.Type == "User" && node.Inherited {
			t.Error("the actor A declares and C inherits is drawn inherited")
		}
	}
	if len(shared.Edges) != len(plain.Edges) {
		t.Errorf("shared draws %d edges, want the default's %d", len(shared.Edges), len(plain.Edges))
	}
}

// A note or an edge at a merged role moves to the node kept, which takes the first position and style and is inherited
// only when all are; a role with something drawn in it, an unnamed one, a run and a rendering sharing nothing are left.
func TestSharingRolesOnTheRendering(t *testing.T) {
	placed, coloured := &Geometry{X: 10, Y: 20}, &Style{}
	r := &Rendering{Kind: KindCase,
		Roots: []*Node{
			{ID: "n0", Kind: "use case def", Name: "A"},
			{ID: "n1", Kind: "actor", Name: "u", Type: "User", Inherited: true, InheritedBy: Origin{Doc: "a.sysml"}},
			{ID: "n2", Kind: "use case def", Name: "B", Children: []*Node{
				{ID: "n3", Kind: "actor", Name: "u", Type: "User", Geometry: placed, Style: coloured, InheritedBy: Origin{Doc: "b.sysml"}},
			}},
			{ID: "n4", Kind: "actor", Name: "u", Type: "User", Ports: []Port{{ID: "p0"}}},
			{ID: "n5", Kind: "actor", Type: "User"},
			{ID: "n6", Kind: "actor", Type: "User"},
			{ID: "n7", Kind: "part", Name: "u", Type: "User"},
			{ID: "n8", Kind: "part", Name: "u", Type: "User"},
		},
		Edges: []Edge{{From: "n1", To: "n0", Kind: EdgeAssociation}, {From: "n3", To: "n2", Kind: EdgeAssociation}},
		Notes: []Note{{Anchor: "n3", Text: "why"}, {EdgeFrom: "n3", EdgeTo: "n2", Text: "how"}},
	}
	if got := r.sharingRoles(RolesSeparate); got != r {
		t.Error("separate copied the rendering")
	}
	out := r.sharingRoles(RolesShared)
	if out == r || len(r.Roots[2].Children) != 1 || r.Edges[1].From != "n3" || r.Roots[1].Geometry != nil {
		t.Fatal("sharing roles changed the rendering it was asked of")
	}
	var ids []string
	for _, node := range out.Roots {
		ids = append(ids, node.ID)
	}
	if got := strings.Join(ids, ","); got != "n0,n1,n2,n4,n5,n6,n7,n8" || len(out.Roots[2].Children) != 0 {
		t.Errorf("kept %s with %d nodes in B, want only B's actor merged into n1", got, len(out.Roots[2].Children))
	}
	kept := out.Roots[1]
	if kept.Inherited || kept.InheritedBy != (Origin{}) || kept.Geometry == nil || *kept.Geometry != *placed || kept.Style == nil {
		t.Errorf("the node kept is %+v, want it declared, placed and coloured as the merged one was", *kept)
	}
	if out.Edges[1].From != "n1" || out.Edges[1].To != "n2" || out.Notes[0].Anchor != "n1" || out.Notes[1].EdgeFrom != "n1" {
		t.Errorf("edges %+v and notes %+v still end at the merged node", out.Edges, out.Notes)
	}
	run := *r
	run.Run = true
	if got := run.sharingRoles(RolesShared); got != &run {
		t.Error("a run's drawing was merged")
	}
	single := &Rendering{Kind: KindCase, Roots: r.Roots[:1]}
	if got := single.sharingRoles(RolesShared); got != single {
		t.Error("a rendering sharing no role was copied")
	}
}

// A role drawing is read by name, the empty name the default, and one there is
// not is refused naming the ones there are, by every form and by a request.
func TestRolesOption(t *testing.T) {
	if got, ok := ParseRoles(""); !ok || got != RolesSeparate {
		t.Errorf(`ParseRoles("") = %q, %v`, got, ok)
	}
	if got, ok := ParseRoles("shared"); !ok || got != RolesShared {
		t.Errorf(`ParseRoles("shared") = %q, %v`, got, ok)
	}
	const want = `unknown role drawing "merged"; the role drawings are separate, shared`
	rendering := render(t, "shared-roles.sysml", "UseCasePkg::caseView")
	for _, form := range []Form{FormDot, FormMermaid, FormPlantUML, FormD2, FormDrawio, FormText} {
		_, err := rendering.WriteWith(form, Options{Roles: "merged"})
		if !errors.Is(err, ErrUnknownRoles) || err.Error() != want {
			t.Errorf("%s: err = %v, want %s", form, err, want)
		}
	}
	if _, _, err := (Request{Roles: "merged"}).Options(); !errors.Is(err, ErrUnknownRoles) {
		t.Errorf("request err = %v", err)
	}
	_, options, err := (Request{Roles: "shared"}).Options()
	if err != nil || options.Roles != RolesShared {
		t.Errorf("request options = %+v, %v", options, err)
	}
	if (Request{Roles: "shared"}).Written() {
		t.Error("a role drawing alone asks for a written form")
	}
}

// The roles shared are those of cases in whatever kind draws them, nested in a tree or joined by an edge, the
// typing the merged roles each had drawn once; a requirement's subject and actors are its own in every kind.
func TestSharedRolesAreThoseOfCases(t *testing.T) {
	const model = `package R {
	part def Machine; part def User;
	requirement def R1 { subject machine : Machine; actor user : User; }
	requirement def R2 { subject machine : Machine; actor user : User; }
	use case def Start { subject machine : Machine; actor user : User; }
	use case def Stop { subject machine : Machine; actor user : User; }
}`
	r, idx := loadSources(t, []string{"kinds.sysml"}, [][]byte{[]byte(model)})
	exposed := []*symbols.Symbol{lookup(t, idx, "R")}
	for kind, requirementRoles := range map[Kind]int{KindTree: 2, KindMixed: 0, KindCase: 0} {
		rendering, err := r.RenderExposed(exposed, kind, "")
		if err != nil {
			t.Fatal(err)
		}
		plain, shared := rendering.DataWith(Options{}), rendering.DataWith(Options{Roles: RolesShared})
		for name, role := range map[string]string{"machine": "subject", "user": "actor"} {
			if got, want := roleCounts(plain, name)[role], requirementRoles+2; got != want {
				t.Fatalf("%s: the default draws %d %s nodes, want %d", kind, got, name, want)
			}
			if got, want := roleCounts(shared, name)[role], requirementRoles+1; got != want {
				t.Errorf("%s: shared draws %d %s nodes, want %d: one for the two cases and each requirement's own", kind, got, name, want)
			}
		}
		type ends struct {
			from, to, label string
			kind            EdgeKind
		}
		seen := map[ends]bool{}
		for _, edge := range rendering.sharingRoles(RolesShared).Edges {
			key := ends{edge.From, edge.To, edge.Label, edge.Kind}
			if seen[key] {
				t.Errorf("%s: shared draws the edge of kind %v from %s to %s twice", kind, edge.Kind, edge.From, edge.To)
			}
			seen[key] = true
		}
	}
}

// A role typed only by what it subsets has that feature's types, so same-named actors
// subsetting parts of different types stay two nodes and those subsetting one part are shared.
func TestSharedRolesTellSubsettedTypesApart(t *testing.T) {
	const model = `package P {
	part def Person; part def Robot;
	part alice : Person; part bob : Robot;
	use case def A { subject s; actor user :> alice; actor same :> alice; }
	use case def B { subject s; actor user :> bob; actor same :> alice; }
}`
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "P")}, KindCase, "")
	if err != nil {
		t.Fatal(err)
	}
	drawn := map[string]int{}
	for _, node := range rendering.DataWith(Options{Roles: RolesShared}).Nodes {
		drawn[node.Kind+" "+node.Name]++
	}
	for name, want := range map[string]int{"actor user": 2, "actor same": 1, "subject s": 1} {
		if drawn[name] != want {
			t.Errorf("shared draws %d %s nodes, want %d", drawn[name], name, want)
		}
	}
}

// A role declaring its type and one having the same type only from what it subsets or redefines
// have one type, so they are one node; declared types that differ keep them apart, whatever they subset.
func TestSharedRolesJoinDeclaredAndDerivedTypes(t *testing.T) {
	const model = `package P {
	part def User; part def Admin;
	part alice : User;
	part def Employee :> User; part erin : Employee;
	use case def A { subject s; actor w : User; actor x : Admin; actor y : User; actor z : User :> erin; }
	use case def B { subject s; actor w :> alice; actor x :> alice; actor y : User :> alice; actor z : Employee; }
	use case def C :> A { subject :>> s; actor :>> w; }
}`
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "P")}, KindCase, "")
	if err != nil {
		t.Fatal(err)
	}
	count := func(opts Options) map[string]int {
		drawn := map[string]int{}
		for _, node := range rendering.DataWith(opts).Nodes {
			drawn[node.Kind+" "+node.Name]++
		}
		return drawn
	}
	shared := count(Options{Roles: RolesShared})
	for name, want := range map[string]int{"actor w": 1, "actor x": 2, "actor y": 1, "actor z": 2, "subject s": 1} {
		if shared[name] != want {
			t.Errorf("shared draws %d %s nodes, want %d", shared[name], name, want)
		}
	}
	separate := count(Options{})
	for name, want := range map[string]int{"actor w": 3, "actor x": 3, "actor y": 3, "actor z": 3, "subject s": 3} {
		if separate[name] != want {
			t.Errorf("the default draws %d %s nodes, want %d", separate[name], name, want)
		}
	}
}

// A shared role stays a node when a tree folds members into compartment rows: folded into the
// first case's rows it would leave the other cases associated with that case in its place.
func TestSharedRolesStayNodesUnderFolding(t *testing.T) {
	rendering := render(t, "shared-roles.sysml", "UseCasePkg::caseView")
	data := rendering.DataWith(Options{Roles: RolesShared, Compartments: CompartmentsMost})
	kinds := map[string]string{}
	for _, node := range data.Nodes {
		kinds[node.ID] = node.Kind
	}
	cases := 0
	for _, edge := range data.Edges {
		from, to := kinds[edge.From], kinds[edge.To]
		if caseNodeKind(from) && caseNodeKind(to) {
			t.Errorf("edge %s -> %s joins two cases", edge.From, edge.To)
		}
		if caseNodeKind(from) && to == "subject" {
			cases++
		}
	}
	if cases != 3 {
		t.Errorf("%d cases are associated with the shared subject, want 3", cases)
	}
	for _, form := range []Form{FormText, FormDot, FormPlantUML, FormMermaid, FormD2, FormDrawio} {
		out, err := rendering.WriteWith(form, Options{Roles: RolesShared, Compartments: CompartmentsMost})
		if err != nil {
			t.Fatalf("write %s: %v", form, err)
		}
		if strings.Contains(out, "moved to their owner") {
			t.Errorf("%s: an association of a shared role moved to a case", form)
		}
	}
}

// A route stated for an association of a role placed elsewhere than the node kept is not the
// redirected edge's: its waypoints lead to where the merged role was. Other routes are kept.
func TestSharedRolesDropRoutesToAnotherPlace(t *testing.T) {
	route := []Point{{X: 5, Y: 5}}
	r := &Rendering{Kind: KindCase,
		Roots: []*Node{
			{ID: "n0", Kind: "use case def", Name: "A"},
			{ID: "n1", Kind: "actor", Name: "u", Type: "User", Geometry: &Geometry{X: 10, Y: 20}},
			{ID: "n2", Kind: "use case def", Name: "B"},
			{ID: "n3", Kind: "actor", Name: "u", Type: "User", Geometry: &Geometry{X: 300, Y: 20}},
			{ID: "n4", Kind: "use case def", Name: "C"},
			{ID: "n5", Kind: "actor", Name: "u", Type: "User"},
			{ID: "n6", Kind: "use case def", Name: "D"},
			{ID: "n7", Kind: "actor", Name: "u", Type: "User", Geometry: &Geometry{X: 10, Y: 20}},
		},
		Edges: []Edge{
			{From: "n1", To: "n0", Kind: EdgeAssociation, Route: route},
			{From: "n3", To: "n2", Kind: EdgeAssociation, Route: route},
			{From: "n5", To: "n4", Kind: EdgeAssociation, Route: route},
			{From: "n7", To: "n6", Kind: EdgeAssociation, Route: route},
		},
	}
	out := r.sharingRoles(RolesShared)
	if len(out.Edges) != 4 {
		t.Fatalf("shared draws %d edges, want 4", len(out.Edges))
	}
	for i, want := range []int{1, 0, 1, 1} {
		if got := len(out.Edges[i].Route); got != want || out.Edges[i].From != "n1" {
			t.Errorf("edge %d leaves %s with %d waypoints, want n1 with %d", i, out.Edges[i].From, got, want)
		}
	}
	if len(r.Edges[1].Route) != 1 {
		t.Error("sharing roles changed the rendering it was asked of")
	}
}

// A draw.io file records the role drawing it was exported with, and its import is read against
// that drawing whatever the import asks for: a shared export reimported unedited imports nothing.
func TestSharedRolesExportImportsAgainstItsOwnDrawing(t *testing.T) {
	const view = "UseCasePkg::caseView"
	rendering := render(t, "shared-roles.sysml", view)
	for _, exported := range []Roles{RolesShared, RolesSeparate} {
		out, err := rendering.WriteWith(FormDrawio, Options{Roles: exported})
		if err != nil {
			t.Fatal(err)
		}
		file, err := ReadDrawio([]byte(out), view)
		if err != nil {
			t.Fatal(err)
		}
		for _, asked := range []Roles{"", RolesSeparate, RolesShared} {
			imp, err := rendering.ImportDrawio(file, Options{Roles: asked})
			if err != nil {
				t.Fatal(err)
			}
			if len(imp.Edits)+len(imp.Unmatched)+len(imp.Deleted) != 0 {
				t.Errorf("%s export imported with roles %q: edits %+v unmatched %v deleted %v", exported, asked, imp.Edits, imp.Unmatched, imp.Deleted)
			}
		}
	}
}

// A role redefining the role of the case its own specializes agrees with it on kind, name and type, so the two are
// one node; the redefinition a tree draws between them would join that node to itself, and is not drawn.
func TestSharedRolesDropTheRedefinitionBetweenThem(t *testing.T) {
	const model = `package S {
	part def Machine; part def User;
	use case def A { subject m : Machine; actor u : User; }
	use case def C :> A { subject :>> m; actor :>> u; }
}`
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	for _, kind := range []Kind{KindTree, KindCase, KindMixed} {
		rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "S")}, kind, "")
		if err != nil {
			t.Fatal(err)
		}
		plain, shared := rendering.DataWith(Options{}), rendering.DataWith(Options{Roles: RolesShared})
		loops := 0
		for _, edge := range plain.Edges {
			if edge.From == edge.To {
				loops++
			}
		}
		if loops != 0 {
			t.Fatalf("%s: the default draws %d edges from a node to itself", kind, loops)
		}
		names := map[string]string{}
		drawn := map[string]int{}
		for _, node := range shared.Nodes {
			names[node.ID] = node.Name
			drawn[node.Kind]++
		}
		if drawn["subject"] != 1 || drawn["actor"] != 1 {
			t.Errorf("%s: shared draws %d subjects and %d actors, want 1 of each", kind, drawn["subject"], drawn["actor"])
		}
		cases := map[string]int{}
		for _, edge := range shared.Edges {
			if edge.From == edge.To {
				t.Errorf("%s: shared draws a %s edge from %s to itself", kind, edge.Kind, names[edge.From])
			}
			for _, pair := range [][2]string{{edge.From, edge.To}, {edge.To, edge.From}} {
				if role, of := names[pair[0]], names[pair[1]]; (role == "m" || role == "u") && (of == "A" || of == "C") {
					cases[role+" of "+of]++
				}
			}
		}
		for _, want := range []string{"m of A", "m of C", "u of A", "u of C"} {
			if cases[want] != 1 {
				t.Errorf("%s: shared draws %d associations of %s, want 1", kind, cases[want], want)
			}
		}
		if dropped := len(plain.Edges) - len(shared.Edges); kind == KindTree && dropped != 2 {
			t.Errorf("tree: shared draws %d edges fewer than the default, want only the 2 redefinitions gone", dropped)
		}
		for _, form := range []Form{FormText, FormDot, FormMermaid, FormPlantUML, FormD2} {
			if kind != KindTree && form == FormD2 {
				continue
			}
			out, err := rendering.WriteWith(form, Options{Roles: RolesShared})
			if err != nil {
				t.Fatalf("%s: write %s: %v", kind, form, err)
			}
			if strings.Contains(out, "m --||> m") || strings.Contains(out, "u --||> u") {
				t.Errorf("%s: %s draws a role redefining itself:\n%s", kind, form, out)
			}
		}
	}
}

// A note on an edge between two roles drawn as one has no edge left to sit on, and is a note on the node kept;
// one on an edge that moves stays on that edge, and the rendering asked is not changed.
func TestSharedRolesMoveANoteOnADroppedEdgeToTheNode(t *testing.T) {
	r := &Rendering{Kind: KindTree,
		Roots: []*Node{
			{ID: "n0", Kind: "use case def", Name: "A", Children: []*Node{{ID: "n1", Kind: "subject", Name: "m", Type: "Machine"}}},
			{ID: "n2", Kind: "use case def", Name: "C", Children: []*Node{{ID: "n3", Kind: "subject", Name: "m", Type: "Machine"}}},
		},
		Edges: []Edge{
			{From: "n0", To: "n1", Kind: EdgeComposition},
			{From: "n2", To: "n3", Kind: EdgeComposition},
			{From: "n3", To: "n1", Kind: EdgeRedefinition},
		},
		Notes: []Note{
			{Text: "narrowed", EdgeFrom: "n3", EdgeTo: "n1"},
			{Text: "owned", EdgeFrom: "n2", EdgeTo: "n3"},
			{Text: "the role", Anchor: "n3"},
		},
	}
	out := r.sharingRoles(RolesShared)
	if len(out.Edges) != 2 {
		t.Fatalf("shared draws %d edges, want the 2 of the cases", len(out.Edges))
	}
	want := []Note{
		{Text: "narrowed", Anchor: "n1"},
		{Text: "owned", EdgeFrom: "n2", EdgeTo: "n1"},
		{Text: "the role", Anchor: "n1"},
	}
	if !reflect.DeepEqual(out.Notes, want) {
		t.Errorf("shared notes are %+v, want %+v", out.Notes, want)
	}
	if r.Notes[0].Anchor != "" || r.Notes[0].EdgeFrom != "n3" {
		t.Error("sharing roles changed the notes of the rendering it was asked of")
	}
	// The forms that draw a tree's notes.
	for _, form := range []Form{FormDot, FormDrawio} {
		written, err := r.WriteWith(form, Options{Roles: RolesShared})
		if err != nil {
			t.Fatalf("write %s: %v", form, err)
		}
		if !strings.Contains(written, "narrowed") {
			t.Errorf("%s leaves out the note of the dropped edge:\n%s", form, written)
		}
	}
}

// A role declaring no type has the types it derives, not the ones its heading inherits, and a
// port definition and its conjugate are two types though both are drawn as the one.
func TestSharedRolesTellNarrowedAndConjugatedTypesApart(t *testing.T) {
	const model = `package P {
	part def User; part def Employee :> User; part erin : Employee;
	port def Plug;
	use case def A { subject s : Plug; actor w : User; }
	use case def B { subject s : ~Plug; actor w : User; }
	use case def C :> A { subject :>> s; actor :>> w :> erin; }
}`
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "P")}, KindCase, "")
	if err != nil {
		t.Fatal(err)
	}
	count := func(opts Options) map[string]int {
		drawn := map[string]int{}
		for _, node := range rendering.DataWith(opts).Nodes {
			drawn[node.Kind+" "+node.Name]++
		}
		return drawn
	}
	shared := count(Options{Roles: RolesShared})
	for name, want := range map[string]int{"actor w": 2, "subject s": 2} {
		if shared[name] != want {
			t.Errorf("shared draws %d %s nodes, want %d", shared[name], name, want)
		}
	}
	separate := count(Options{})
	for name, want := range map[string]int{"actor w": 3, "subject s": 3} {
		if separate[name] != want {
			t.Errorf("the default draws %d %s nodes, want %d", separate[name], name, want)
		}
	}
}

// The rule of docs/project/view-rendering-forms.md over every way a role states its type: two
// roles of one kind and name are one node exactly when their types are the same definitions.
func TestSharedRolesFollowTheTypeRule(t *testing.T) {
	const prelude = `
	part def User; part def Admin; part def Employee :> User;
	part alice : User; part ann : User; part bob : Admin; part erin : Employee;
	port def Plug; port def Socket;
	package Q { part def User; part alice : User; package N { part def User; } }
	alias Person for User; alias Jack for Plug;
	package R { part def Robot; }
	package S { public import R::*; }
	import R::*;
	part def Part; part zed : Missing;
	metadata def staff :> Metaobjects::SemanticMetadata { :>> baseType = erin meta SysML::Usage; }
	metadata def member :> Metaobjects::SemanticMetadata { :>> baseType = alice meta SysML::Usage; }
`
	for _, row := range []struct {
		name, a, b string
		want       int
	}{
		{"declared alike", "actor r : User;", "actor r : User;", 1},
		{"declared apart", "actor r : User;", "actor r : Admin;", 2},
		{"declared a general and its special", "actor r : User;", "actor r : Employee;", 2},
		{"declared one name in two packages", "actor r : User;", "actor r : Q::User;", 2},
		{"declared by two names of one definition", "actor r : User;", "actor r : P::User;", 1},
		{"an actor and a subject", "actor r : User;", "subject r : User;", 2},
		{"none and none", "actor r;", "actor r;", 1},
		{"none and declared", "actor r;", "actor r : User;", 2},
		{"subset alike", "actor r :> alice;", "actor r :> alice;", 1},
		{"subset two features of one type", "actor r :> alice;", "actor r :> ann;", 1},
		{"subset features of two types", "actor r :> alice;", "actor r :> bob;", 2},
		{"subset a general's and a special's", "actor r :> alice;", "actor r :> erin;", 2},
		{"declared and subset of that type", "actor r : User;", "actor r :> alice;", 1},
		{"declared and subset of another", "actor r : Admin;", "actor r :> alice;", 2},
		{"declared special and subset of it", "actor r : Employee;", "actor r :> erin;", 1},
		{"declared and declared with a subset alike", "actor r : User;", "actor r : User :> alice;", 1},
		{"declared and declared with a narrower subset", "actor r : User;", "actor r : User :> erin;", 1},
		{"declared general with a narrower subset and declared special", "actor r : User :> erin;", "actor r : Employee;", 2},
		{"several alike in another order", "actor r : User, Admin;", "actor r : Admin, User;", 1},
		{"several and one of them", "actor r : User, Admin;", "actor r : User;", 2},
		{"one definition named twice and once", "actor r : User, P::User;", "actor r : User;", 1},
		{"one type subset twice and once", "actor r :> alice, ann;", "actor r :> alice;", 1},
		{"several declared and several subset", "actor r : User, Admin;", "actor r :> alice, bob;", 1},
		{"several subset and one of them", "actor r :> alice, bob;", "actor r :> alice;", 2},
		{"port and port", "subject r : Plug;", "subject r : Plug;", 1},
		{"conjugate and conjugate", "subject r : ~Plug;", "subject r : ~Plug;", 1},
		{"port and its conjugate", "subject r : Plug;", "subject r : ~Plug;", 2},
		{"conjugates of two ports", "subject r : ~Plug;", "subject r : ~Socket;", 2},
		{"unresolved alike", "actor r : Missing;", "actor r : Missing;", 1},
		{"unresolved apart", "actor r : Missing;", "actor r : Absent;", 2},
		{"unresolved and declared", "actor r : Missing;", "actor r : User;", 2},
		{"unresolved and none", "actor r : Missing;", "actor r;", 2},
		{"unresolved and subset", "actor r : Missing;", "actor r :> alice;", 2},
		{"unresolved beside a declared type, and that type", "actor r : User, Missing;", "actor r : User;", 2},
		{"unresolved beside a declared type, and the unresolved one", "actor r : User, Missing;", "actor r : Missing;", 2},
		{"unresolved beside a declared type, in either order", "actor r : User, Missing;", "actor r : Missing, User;", 1},
		{"unresolved and its conjugate", "subject r : Missing;", "subject r : ~Missing;", 2},
		{"unresolved subset and none", "actor r :> nobody;", "actor r;", 1},
		{"subset of an unresolved type, and that type written", "actor r :> zed;", "actor r : Missing;", 2},
		{"subset of an unresolved type, and none", "actor r :> zed;", "actor r;", 1},
		{"alias and its definition", "actor r : Person;", "actor r : User;", 1},
		{"alias and a namesake of its definition", "actor r : Person;", "actor r : Q::User;", 2},
		{"alias beside its definition, and the definition", "actor r : User, Person;", "actor r : User;", 1},
		{"conjugates by an alias and by the definition", "subject r : ~Jack;", "subject r : ~Plug;", 1},
		{"alias of a port and the port's conjugate", "subject r : Jack;", "subject r : ~Plug;", 2},
		{"imported and qualified", "actor r : Robot;", "actor r : R::Robot;", 1},
		{"re-exported and qualified", "actor r : S::Robot;", "actor r : R::Robot;", 1},
		{"nested package by two paths", "actor r : Q::User;", "actor r : P::Q::User;", 1},
		{"namesakes one package apart", "actor r : Q::User;", "actor r : Q::N::User;", 2},
		{"shadowed by a definition of the case", "actor r : User;", "part def User; actor r : User;", 2},
		{"subset namesake features of namesake types", "actor r :> alice;", "actor r :> Q::alice;", 2},
		{"a user definition and its library namesake", "actor r : Part;", "actor r : Parts::Part;", 2},
		{"library type by two paths", "actor r : Parts::Part;", "actor r : Parts::Part;", 1},
		{"none and the library type its kind gives it", "actor r;", "actor r : Parts::Part;", 1},
		{"conjugate of a definition that has none, and the definition", "subject r : ~User;", "subject r : User;", 2},
		{"subsetting by semantic metadata, and written", "actor #staff r;", "actor r :> erin;", 1},
		{"subsetting by semantic metadata, and untyped", "actor #staff r;", "actor r;", 2},
		{"valued and untyped", "actor r = erin;", "actor r;", 1},
		{"declared twice by a typing and its conjugate", "subject r : Plug, ~Plug;", "subject r : Plug;", 2},
	} {
		t.Run(row.name, func(t *testing.T) {
			model := "package P {" + prelude + "\tuse case def A { " + row.a + " }\n\tuse case def B { " + row.b + " }\n}"
			sharedRoleCount(t, model, row.want, 2)
		})
	}
	// A role redefining the role of the case its own case specializes has that role's types
	// unless it narrows them, by a typing or by what it subsets.
	for _, row := range []struct {
		name, base, redefining string
		want                   int
	}{
		{"redefined", "actor r : User;", "actor :>> r;", 1},
		{"redefined, the redefined typed by a subset", "actor r :> alice;", "actor :>> r;", 1},
		{"redefined, the redefined untyped", "actor r;", "actor :>> r;", 1},
		{"redefined with the same typing", "actor r : User;", "actor :>> r : User;", 1},
		{"redefined with a subset of the same type", "actor r : User;", "actor :>> r :> alice;", 1},
		{"redefined and narrowed by a typing", "actor r : User;", "actor :>> r : Employee;", 2},
		{"redefined and narrowed by a subset", "actor r : User;", "actor :>> r :> erin;", 2},
		{"redefined conjugate", "subject r : ~Plug;", "subject :>> r;", 1},
		{"redefined, the redefined unresolved", "actor r : Missing;", "actor :>> r;", 1},
		{"redefined with the unresolved typing again", "actor r : Missing;", "actor :>> r : Missing;", 1},
		{"redefined by an alias of the same type", "actor r : User;", "actor :>> r : Person;", 1},
		{"redefined, the redefined typed twice", "actor r : User, Admin;", "actor :>> r;", 1},
		{"redefined and one of two types kept", "actor r : User, Admin;", "actor :>> r : User;", 2},
		{"redefined, the redefined typed by a general and its special", "actor r : User, Employee;", "actor :>> r;", 1},
		{"redefined, the redefined a conjugate of a definition that has none", "subject r : ~User;", "subject :>> r;", 1},
		{"redefined and subsetting a feature of the same type", "actor r : User, Employee;", "actor :>> r :> erin;", 2},
		{"redefined with a value of a narrower type", "actor r : User, Employee;", "actor :>> r = erin;", 1},
		{"redefined and narrowed by semantic metadata", "actor r : User;", "actor #staff :>> r;", 2},
		{"redefined with semantic metadata of the same type", "actor r : User;", "actor #member :>> r;", 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			model := "package P {" + prelude + "\tuse case def A { " + row.base + " }\n\tuse case def B :> A { " + row.redefining + " }\n}"
			sharedRoleCount(t, model, row.want, 2)
		})
	}
}

// sharedRoleCount checks how many nodes named r the model's case diagram draws shared, and by default.
func sharedRoleCount(t *testing.T, model string, shared, separate int) {
	t.Helper()
	r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
	rendering, err := r.RenderExposed([]*symbols.Symbol{lookup(t, idx, "P")}, KindCase, "")
	if err != nil {
		t.Fatal(err)
	}
	count := func(opts Options) (n int) {
		for _, node := range rendering.DataWith(opts).Nodes {
			if node.Name == "r" {
				n++
			}
		}
		return n
	}
	if got := count(Options{Roles: RolesShared}); got != shared {
		t.Errorf("shared draws %d r nodes, want %d", got, shared)
	}
	if got := count(Options{}); got != separate {
		t.Errorf("the default draws %d r nodes, want %d", got, separate)
	}
}

// A definition in an unnamed package has the qualified name of its namesake in the package around
// it, and is still another type.
func TestSharedRolesTellNamesakesOfUnnamedPackagesApart(t *testing.T) {
	const prelude = "package P {\n\tpart def User;\n\tpackage { part def User; part def Inner; use case def B { %s } }\n\tuse case def A { %s }\n}"
	for _, row := range []struct {
		name, a, b string
		want       int
	}{
		{"an outer and an inner namesake", "actor r : User;", "actor r : User;", 2},
		{"both namesakes and the outer one", "actor r : User;", "actor r : User, P::User;", 2},
		{"the outer one from both", "actor r : User;", "actor r : P::User;", 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			sharedRoleCount(t, fmt.Sprintf(prelude, row.b, row.a), row.want, 2)
		})
	}
	t.Run("namesakes of two unnamed packages", func(t *testing.T) {
		sharedRoleCount(t, "package P {\n\tpackage { part def User; use case def A { actor r : User; } }\n"+
			"\tpackage { part def User; use case def B { actor r : User; } }\n}", 2, 2)
	})
}

// What semantic metadata makes of a role's type is the model's to say: roles that write no typing are
// one node exactly when the model gives them the same types.
func TestSharedRolesAgreeWithTheModelOnSemanticMetadata(t *testing.T) {
	const prelude = `package P {
	part def User; part def Employee :> User; part alice : User; part erin : Employee;
	metadata def asUser :> Metaobjects::SemanticMetadata { :>> baseType = User meta SysML::Definition; }
	metadata def staff :> Metaobjects::SemanticMetadata { :>> baseType = erin meta SysML::Usage; }
	metadata def member :> Metaobjects::SemanticMetadata { :>> baseType = alice meta SysML::Usage; }
`
	for _, row := range []struct{ name, a, b string }{
		{"a definition for a base, and untyped", "actor #asUser r;", "actor r;"},
		{"a definition for a base, and a subset of that definition's feature", "actor #asUser r;", "actor r :> alice;"},
		{"a usage for a base, and that usage subset", "actor #staff r;", "actor r :> erin;"},
		{"a usage for a base, and untyped", "actor #staff r;", "actor r;"},
		{"usages of two types for bases", "actor #staff r;", "actor #member r;"},
		{"a usage for a base, and a subset of its general's feature", "actor #staff r;", "actor r :> alice;"},
		{"two usages for bases, and the narrower one", "actor #staff #member r;", "actor #staff r;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			model := prelude + "\tuse case def A { " + row.a + " }\n\tuse case def B { " + row.b + " }\n}"
			r, idx := loadSources(t, []string{"roles.sysml"}, [][]byte{[]byte(model)})
			a, b := r.model.FeatureTypeSet(lookup(t, idx, "P::A::r")), r.model.FeatureTypeSet(lookup(t, idx, "P::B::r"))
			alike := len(a) == len(b)
			for _, typ := range a {
				alike = alike && slices.Contains(b, typ)
			}
			want := 2
			if alike {
				want = 1
			}
			sharedRoleCount(t, model, want, 2)
		})
	}
}
