package migrate_test

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// identityTable analyzes migrated notation and computes its identity table.
func identityTable(t *testing.T, notation []byte) (*identity.Table, *symbols.Index) {
	t.Helper()
	p := parser.New(source.New("<t>", notation))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := libs.NewModelIndex()
	idx.AddDocument("<t>", root)
	idx.ExpandWildcardImports()
	res := resolve.New(idx)
	model := semantics.NewModel(res)
	res.SetModel(model)
	return identity.Build(model, res, idx.DocumentRoot("<t>")), idx
}

// wantIdentity fails unless the declaration fqn names carries id in project.
func wantIdentity(t *testing.T, table *identity.Table, idx *symbols.Index, fqn, id, project string) {
	t.Helper()
	matches := idx.LookupQualified(fqn)
	if len(matches) == 0 {
		t.Errorf("%s: no symbol", fqn)
		return
	}
	info, ok := table.Info(matches[0])
	if !ok {
		t.Errorf("%s: no identity info", fqn)
		return
	}
	if info.DeclaredID != id || info.EffectiveID != id {
		t.Errorf("%s: declared %q effective %q, want %q", fqn, info.DeclaredID, info.EffectiveID, id)
	}
	if info.Scope == nil || info.Scope.ProjectID != project {
		t.Errorf("%s: scope %+v, want project %q", fqn, info.Scope, project)
	}
}

func vehicleXMI(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/xmi/vehicle.xmi")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func migrateProject(t *testing.T, data []byte, project string) *migrate.Result {
	t.Helper()
	r, err := migrate.MigrateOptions("vehicle.xmi", data, migrate.Options{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A project id makes each xmi:id the identity of the declaration written for its
// element, a private member's included, and the notation still analyses.
func TestProjectIDWritesEachXMIIDAsItsDeclarationsIdentity(t *testing.T) {
	r := migrateProject(t, vehicleXMI(t), "proj-1")
	wantClean(t, "vehicle.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model":                          "_model",
		"Model::Vehicle Design::Vehicle": "_blk_vehicle",
		"Model::Vehicle Design::Value Types::Mass":       "_vt_mass",
		"Model::Vehicle Design::Vehicle::sharedCharger":  "_prop_charger",
		"Model::Vehicle Design::Value Types::Color::red": "_lit_red",
	} {
		wantIdentity(t, table, idx, fqn, id, "proj-1")
	}
}

// Without a project id nothing about identity is written, and -strict writes none either.
func TestIdentityIsWrittenOnlyForAProjectOutsideStrict(t *testing.T) {
	data := vehicleXMI(t)
	plain, err := migrate.MigrateOptions("vehicle.xmi", data, migrate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	strict, err := migrate.MigrateOptions("vehicle.xmi", data, migrate.Options{Strict: true, ProjectID: "proj-1"})
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]*migrate.Result{"no project": plain, "strict": strict} {
		if bytes.Contains(r.Notation, []byte("IdentityMetadata")) {
			t.Errorf("%s: the notation states identity", name)
		}
	}
}

// Migrating the same model twice writes the same bytes, and a v1 rename moves the
// identity with the element: the id that named Vehicle names Car.
func TestIdentityIsStableAcrossMigrationsAndFollowsARename(t *testing.T) {
	data := vehicleXMI(t)
	first := migrateProject(t, data, "proj-1")
	second := migrateProject(t, data, "proj-1")
	if !bytes.Equal(first.Notation, second.Notation) {
		t.Fatal("two migrations of one model differ")
	}
	renamed := bytes.Replace(data, []byte(`xmi:id="_blk_vehicle" name="Vehicle"`), []byte(`xmi:id="_blk_vehicle" name="Car"`), 1)
	if bytes.Equal(renamed, data) {
		t.Fatal("the fixture no longer declares _blk_vehicle as Vehicle")
	}
	r := migrateProject(t, renamed, "proj-1")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Vehicle Design::Car", "_blk_vehicle", "proj-1")
	wantIdentity(t, table, idx, "Model::Vehicle Design::Car::sharedCharger", "_prop_charger", "proj-1")
}

// An xmi:id an element id cannot hold, and a declaration written without a name, lose
// their identity with a note saying so; an unnamed literal is declared under a name.
func TestIdentityThatCannotBeWrittenIsNoted(t *testing.T) {
	r := migrateDocumentOptions(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="bad.id" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_wheel" name="wheel" visibility="private" type="_w"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_w" name="Wheel"/>
    <packagedElement xmi:type="uml:Enumeration" xmi:id="_e" name="Mode">
      <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_blank"/>
      <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_on" name="On"/>
    </packagedElement>`, "", migrate.Options{ProjectID: "proj-1"})
	wantClean(t, "t.sysml", r)
	notes := ""
	for _, e := range entriesFor(r, "bad.id") {
		notes += e.Note
	}
	if !strings.Contains(notes, "its xmi:id is not written as its identity: an element id holds only letters, digits, _ and -") {
		t.Errorf("bad.id notes = %q", notes)
	}
	if bytes.Contains(r.Notation, []byte(`"bad.id"`)) {
		t.Errorf("the unusable id is written:\n%s", r.Notation)
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rover::wheel", "_wheel", "proj-1")
	wantIdentity(t, table, idx, "Model::Mode::unnamed", "_blank", "proj-1")
	wantIdentity(t, table, idx, "Model::Mode::On", "_on", "proj-1")
}

// A private activity variable is identified inside its activity, a structured node's is
// noted, and a default naming an unnamed literal names it as it is declared.
func TestIdentityReachesPrivateVariablesAndUnnamedLiterals(t *testing.T) {
	r := migrateDocumentOptions(t, `
    <packagedElement xmi:type="uml:Enumeration" xmi:id="_e" name="Mode">
      <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_on" name="on"/>
      <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_un"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="mode" type="_e">
        <defaultValue xmi:type="uml:InstanceValue" xmi:id="_pv" instance="_un"/>
      </ownedAttribute>
      <ownedBehavior xmi:type="uml:Activity" xmi:id="_a" name="drive">
        <variable xmi:type="uml:Variable" xmi:id="_v" name="speed" type="_e"/>
        <node xmi:type="uml:StructuredActivityNode" xmi:id="_sn" name="inner">
          <variable xmi:type="uml:Variable" xmi:id="_v3" name="depth" type="_e"/>
        </node>
      </ownedBehavior>
    </packagedElement>`, `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`, migrate.Options{ProjectID: "p"})
	wantClean(t, "variables.sysml", r)
	wantLine(t, r.Notation, "attribute mode : Mode default = Mode::unnamed;")
	wantLine(t, r.Notation, `metadata : IdentityMetadata::ElementId about speed { id = "_v"; }`)
	wantLine(t, r.Notation, `metadata : IdentityMetadata::ElementId about depth { id = "_v3"; }`)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rover::drive::speed", "_v", "p")
	wantIdentity(t, table, idx, "Model::Mode::unnamed", "_un", "p")
	wantIdentity(t, table, idx, "Model::Rover::drive::inner::depth", "_v3", "p")
}

// A loop's variables are private to the loop action, where their identities are written.
func TestIdentityReachesTheVariablesOfALoop(t *testing.T) {
	data, err := os.ReadFile("testdata/xmi/loops.xmi")
	if err != nil {
		t.Fatal(err)
	}
	r := migrateProject(t, data, "p")
	wantClean(t, "loops.sysml", r)
	wantLine(t, r.Notation, `metadata : IdentityMetadata::ElementId about i { id = "_lvI"; }`)
	// A node of a loop's part is written where no qualified name leads.
	if es := entriesFor(r, "_zero"); len(es) != 1 || !strings.Contains(es[0].Note, "its xmi:id is not written as its identity: no name written at its annotation reaches") {
		t.Errorf("entries for the setup node = %+v", es)
	}
}

// An unnamed enumeration literal a default names is referred to as it is declared, project or none.
func TestUnnamedLiteralIsReferredToAsDeclaredWithoutAProject(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Enumeration" xmi:id="_e" name="Mode">
      <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_un"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_p" name="mode" type="_e">
        <defaultValue xmi:type="uml:InstanceValue" xmi:id="_pv" instance="_un"/>
      </ownedAttribute>
    </packagedElement>`, `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`)
	wantClean(t, "literal.sysml", r)
	wantLine(t, r.Notation, "attribute mode : Mode default = Mode::unnamed;")
}

// A view written for a diagram carries no identity, and its report entry says so.
func TestDiagramViewSaysItCarriesNoIdentity(t *testing.T) {
	data, err := os.ReadFile("testdata/xmi/adjunct_layout.xmi")
	if err != nil {
		t.Fatal(err)
	}
	r := migrateProject(t, data, "p")
	wantClean(t, "adjunct_layout.sysml", r)
	noted := 0
	for _, e := range r.Report.Entries {
		if e.Kind != "Diagram" || e.Target == "" {
			continue
		}
		noted++
		if !strings.Contains(e.Note, "its id is not written as an identity: a renamed diagram reads as one removed and one added") {
			t.Errorf("diagram %s: note %q", e.Name, e.Note)
		}
		if strings.Contains(string(r.Notation), `id = "`+e.ID+`"`) {
			t.Errorf("diagram %s is identified", e.Name)
		}
	}
	if noted == 0 {
		t.Fatal("no diagram is written as a view")
	}
}

// An xmi:id that is the id derived for another element, or for a membership, is not written.
func TestIdentityThatMeetsADerivedIDIsTakenBack(t *testing.T) {
	r := migrateDocumentOptions(t, `
    <packagedElement xmi:type="uml:Class" name="Alpha"/>
    <packagedElement xmi:type="uml:Class" xmi:id="Model__Alpha" name="Beta"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_c" name="Gamma"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_c_om" name="Delta"/>
    <packagedElement xmi:type="uml:Class" xmi:id="Model__Epsilon" name="Epsilon"/>`, "", migrate.Options{ProjectID: "p"})
	wantClean(t, "clash.sysml", r)
	for id, why := range map[string]string{
		"Model__Alpha": "its xmi:id is not written as its identity: it is the id of Model::Alpha as well",
		"_c_om":        "its xmi:id is not written as its identity: it is the owning-membership id of Model::Gamma",
	} {
		if strings.Contains(string(r.Notation), `"`+id+`"`) {
			t.Errorf("%s is written as an identity:\n%s", id, r.Notation)
		}
		if es := entriesFor(r, id); len(es) != 1 || !strings.Contains(es[0].Note, why) {
			t.Errorf("entries for %s = %+v", id, es)
		}
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Gamma", "_c", "p")
	// An id that is the one derived for its own element meets nothing.
	wantIdentity(t, table, idx, "Model::Epsilon", "Model__Epsilon", "p")
}

// A project id that names no project fails the migration.
func TestProjectIDThatNamesNoProjectIsRefused(t *testing.T) {
	for _, id := range []string{" ", "\t", "a\nb", "a\x00b", "a\u0085b", "\xff"} {
		if _, err := migrate.MigrateOptions("vehicle.xmi", vehicleXMI(t), migrate.Options{ProjectID: id}); err == nil || !strings.Contains(err.Error(), "no control character") {
			t.Errorf("project id %q: err = %v", id, err)
		}
	}
	for _, id := range []string{"proj-1", "My Project", "projet-é", `a"b`} {
		if err := migrate.CheckProjectID(id); err != nil {
			t.Errorf("project id %q: %v", id, err)
		}
	}
}

// migrateRoots migrates a document of the given root elements under project "p".
func migrateRoots(t *testing.T, roots, applications string) *migrate.Result {
	t.Helper()
	r, err := migrate.MigrateOptions("t.xmi", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.5.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
         xmlns:uml="http://www.omg.org/spec/UML/20161101"
         xmlns:sysml="http://www.omg.org/spec/SysML/20181001/SysML">`+roots+applications+`
</xmi:XMI>`), migrate.Options{ProjectID: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A root whose only identities are stated inside its bodies is bound to the project too.
func TestRootWithOnlyHiddenIdentitiesIsBoundToTheProject(t *testing.T) {
	for name, tc := range map[string]struct{ members, fqn, id string }{
		"activity variable": {`
      <ownedBehavior xmi:type="uml:Activity" name="drive">
        <variable xmi:type="uml:Variable" xmi:id="_v" name="speed"/>
      </ownedBehavior>`, "Model::Rover::drive::speed", "_v"},
		"structured node variable": {`
      <ownedBehavior xmi:type="uml:Activity" name="drive">
        <node xmi:type="uml:StructuredActivityNode" name="inner">
          <variable xmi:type="uml:Variable" xmi:id="_v3" name="depth"/>
        </node>
      </ownedBehavior>`, "Model::Rover::drive::inner::depth", "_v3"},
		"private property": {`
      <ownedAttribute xmi:type="uml:Property" xmi:id="_pp" name="secret" visibility="private"/>`,
			"Model::Rover::secret", "_pp"},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateRoots(t, `
  <uml:Model xmi:type="uml:Model" name="Model">
    <packagedElement xmi:type="uml:Class" name="Rover">`+tc.members+`
    </packagedElement>
  </uml:Model>`, "")
			wantClean(t, "hidden.sysml", r)
			wantLine(t, r.Notation, `metadata : IdentityMetadata::ProjectRef about Model { projectId = "p"; }`)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, tc.fqn, tc.id, "p")
		})
	}
}

// An id meets only the ids of its own project: a root bound to none is a space apart.
func TestIdentityMeetsNoIDOfARootOutsideItsProject(t *testing.T) {
	r := migrateRoots(t, `
  <uml:Model xmi:type="uml:Model" name="Unbound">
    <packagedElement xmi:type="uml:Class" name="Foo"/>
  </uml:Model>
  <uml:Model xmi:type="uml:Model" xmi:id="_bound" name="Bound">
    <packagedElement xmi:type="uml:Class" xmi:id="Unbound__Foo" name="Bar"/>
  </uml:Model>`, "")
	wantClean(t, "scopes.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Bound::Bar", "Unbound__Foo", "p")
	if es := entriesFor(r, "Unbound__Foo"); len(es) != 1 || strings.Contains(es[0].Note, "identity") {
		t.Errorf("entries for Unbound__Foo = %+v", es)
	}
}

// A root whose only identity is taken back loses its binding, so the ids derived in it
// take back no identity of the project.
func TestRootLeftWithNoIdentityIsNotBoundToTheProject(t *testing.T) {
	for name, only := range map[string]string{
		"in a body": `
    <packagedElement xmi:type="uml:Class" name="Box">
      <ownedAttribute xmi:type="uml:Property" xmi:id="R1__Box" name="secret" visibility="private"/>
    </packagedElement>`,
		"at the top level": `
    <packagedElement xmi:type="uml:Class" name="Box"/>
    <packagedElement xmi:type="uml:Class" xmi:id="R1__Box" name="Temp"/>`,
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateRoots(t, `
  <uml:Model xmi:type="uml:Model" name="R1">`+only+`
  </uml:Model>
  <uml:Model xmi:type="uml:Model" xmi:id="_r2" name="R2">
    <packagedElement xmi:type="uml:Class" xmi:id="R1" name="Other"/>
  </uml:Model>`, "")
			wantClean(t, "unbound.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "R2::Other", "R1", "p")
			if strings.Contains(string(r.Notation), "ProjectRef about R1 ") || strings.Contains(string(r.Notation), `"R1__Box"`) {
				t.Errorf("R1 keeps a binding or an identity:\n%s", r.Notation)
			}
			if es := entriesFor(r, "R1"); len(es) != 1 || strings.Contains(es[0].Note, "identity") {
				t.Errorf("entries for R1 = %+v", es)
			}
			if es := entriesFor(r, "R1__Box"); len(es) != 1 || !strings.Contains(es[0].Note, "it is the id of R1::Box as well") {
				t.Errorf("entries for R1__Box = %+v", es)
			}
		})
	}
}

// An identity that meets only one taken back stands once that one is gone.
func TestIdentityThatMeetsOnlyOneTakenBackIsKept(t *testing.T) {
	r := migrateDocumentOptions(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_a" name="Alpha"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_a_om" name="Beta"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_a_om_om" name="Gamma"/>`, "", migrate.Options{ProjectID: "p"})
	wantClean(t, "chain.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Alpha", "_a", "p")
	wantIdentity(t, table, idx, "Model::Gamma", "_a_om_om", "p")
	if strings.Contains(string(r.Notation), `"_a_om"`) {
		t.Errorf("_a_om is written as an identity:\n%s", r.Notation)
	}
	if es := entriesFor(r, "_a_om"); len(es) != 1 || !strings.Contains(es[0].Note, "it is the owning-membership id of Model::Alpha") {
		t.Errorf("entries for _a_om = %+v", es)
	}
	if es := entriesFor(r, "_a_om_om"); len(es) != 1 || strings.Contains(es[0].Note, "identity") {
		t.Errorf("entries for _a_om_om = %+v", es)
	}
}

// Identities that meet in a circle of roots are taken back with the roots' bindings, and one
// that only meets an id derived in such a root is kept, in whichever order the roots come.
func TestIdentityThatOnlyWaitsOnACircleOfRootsIsKept(t *testing.T) {
	root := func(name, id, class, classID string) string {
		if id != "" {
			id = ` xmi:id="` + id + `"`
		}
		return `
  <uml:Model xmi:type="uml:Model"` + id + ` name="` + name + `">
    <packagedElement xmi:type="uml:Class" xmi:id="` + classID + `" name="` + class + `"/>
  </uml:Model>`
	}
	for name, c := range map[string]struct {
		circle []string
		kept   string
	}{
		"two roots":   {[]string{root("A", "", "X", "B"), root("B", "", "Y", "A")}, root("C", "_c", "Z", "A_om")},
		"three roots": {[]string{root("A", "", "X", "B"), root("B", "", "Y", "C"), root("C", "", "V", "A")}, root("D", "_d", "W", "A_om")},
	} {
		keptAt := "C::Z"
		if len(c.circle) == 3 {
			keptAt = "D::W"
		}
		forward := append(slices.Clone(c.circle), c.kept)
		backward := slices.Clone(forward)
		slices.Reverse(backward)
		for order, roots := range map[string][]string{"forward": forward, "backward": backward} {
			t.Run(name+" "+order, func(t *testing.T) {
				r := migrateRoots(t, strings.Join(roots, ""), "")
				wantClean(t, "circle.sysml", r)
				table, idx := identityTable(t, r.Notation)
				wantIdentity(t, table, idx, keptAt, "A_om", "p")
				for i := range c.circle {
					bound := string(rune('A' + i))
					if strings.Contains(string(r.Notation), "ProjectRef about "+bound+" ") {
						t.Errorf("%s keeps its binding:\n%s", bound, r.Notation)
					}
					if es := entriesFor(r, bound); len(es) != 1 || !strings.Contains(es[0].Note, "its xmi:id is not written as its identity") {
						t.Errorf("entries for %s = %+v", bound, es)
					}
				}
			})
		}
	}
}

// declaredIdentities reads every identity written in migrated notation: the id each
// annotated declaration carries, by that declaration's qualified name.
func declaredIdentities(t *testing.T, table *identity.Table) map[string]string {
	t.Helper()
	byID := map[string]string{}
	for _, sym := range table.Symbols() {
		info, ok := table.Info(sym)
		if !ok || info.DeclaredID == "" {
			continue
		}
		if other, met := byID[info.DeclaredID]; met && other != info.FQN {
			t.Errorf("id %q is declared by %s and %s", info.DeclaredID, other, info.FQN)
		}
		byID[info.DeclaredID] = info.FQN
	}
	return byID
}

// The identities a migration writes hold through an edit of the v2 text: a declaration
// renamed there, with the annotation that names it, keeps its xmi:id; a declaration added
// there meets no written id and declares none; and every other identity stays where it was.
// What is pinned is the migrated text edited in place: folding a later migration of the v1
// model into an edited v2 model is not something the migrator does.
func TestIdentityHoldsThroughAnEditOfTheMigratedText(t *testing.T) {
	r := migrateProject(t, vehicleXMI(t), "proj-1")
	before, _ := identityTable(t, r.Notation)
	written := declaredIdentities(t, before)
	if written["_blk_chassis"] != "Model::Vehicle Design::Vehicle::Chassis" {
		t.Fatalf("_blk_chassis is written about %q", written["_blk_chassis"])
	}

	edited := r.Notation
	for _, edit := range [][2]string{
		{"part def Chassis {", "part def Frame {\n                attribute stiffness : ScalarValues::Real;"},
		{"Vehicle::Chassis {", "Vehicle::Frame {"},
		{"Vehicle::Chassis::mass {", "Vehicle::Frame::mass {"},
		{"    package 'Vehicle Design' {", "    part def Trailer;\n    package 'Vehicle Design' {"},
	} {
		next := bytes.Replace(edited, []byte(edit[0]), []byte(edit[1]), 1)
		if bytes.Equal(next, edited) {
			t.Fatalf("the migrated text no longer holds %q", edit[0])
		}
		edited = next
	}
	wantClean(t, "edited.sysml", &migrate.Result{Notation: edited})

	table, idx := identityTable(t, edited)
	wantIdentity(t, table, idx, "Model::Vehicle Design::Vehicle::Frame", "_blk_chassis", "proj-1")
	wantIdentity(t, table, idx, "Model::Vehicle Design::Vehicle::Frame::mass", "_prop_chassis_mass", "proj-1")
	after := declaredIdentities(t, table)
	if len(after) != len(written) {
		t.Errorf("the edited text declares %d identities, the migrated text %d", len(after), len(written))
	}
	for id, fqn := range written {
		want := strings.Replace(fqn, "Vehicle::Chassis", "Vehicle::Frame", 1)
		if after[id] != want {
			t.Errorf("id %q is declared by %q after the edit, want %q", id, after[id], want)
		}
	}
	for _, fqn := range []string{"Model::Trailer", "Model::Vehicle Design::Vehicle::Frame::stiffness"} {
		matches := idx.LookupQualified(fqn)
		if len(matches) == 0 {
			t.Errorf("%s: no symbol", fqn)
			continue
		}
		info, ok := table.Info(matches[0])
		if !ok {
			t.Errorf("%s: no identity info", fqn)
			continue
		}
		if info.DeclaredID != "" || info.Scope == nil || info.Scope.ProjectID != "proj-1" {
			t.Errorf("%s: declared %q in scope %+v, want no declared id in project proj-1", fqn, info.DeclaredID, info.Scope)
		}
		if _, met := written[info.EffectiveID]; met {
			t.Errorf("%s: its id %q is one the migration wrote", fqn, info.EffectiveID)
		}
	}
}

// A rule's usage, its definition and the context parameter, and a port's payload, are
// named declarations of their own: each takes an identity that comes of the v1 xmi:id.
func TestIdentityReachesTheDeclarationsWrittenBesideARuleAndAPort(t *testing.T) {
	r := migrateProject(t, vehicleXMI(t), "proj-1")
	wantClean(t, "vehicle.sysml", r)
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Vehicle Design::Vehicle::positive mass":          "_rule_positive",
		"Model::Vehicle Design::Vehicle::Positive mass":          "_rule_positive-def",
		"Model::Vehicle Design::Vehicle::Positive mass::context": "_rule_positive-context",
		"Model::Vehicle Design::Vehicle::speedOut":               "_port_speedOut",
		"Model::Vehicle Design::Vehicle::speedOut::speedOut":     "_port_speedOut-payload",
	} {
		wantIdentity(t, table, idx, fqn, id, "proj-1")
	}
	again := migrateProject(t, vehicleXMI(t), "proj-1")
	if !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration writes other bytes")
	}
	renamed := migrateProject(t, bytes.ReplaceAll(vehicleXMI(t), []byte(`name="positive mass"`), []byte(`name="mass above zero"`)), "proj-1")
	wantClean(t, "vehicle.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Vehicle Design::Vehicle::mass above zero", "_rule_positive", "proj-1")
	wantIdentity(t, table, idx, "Model::Vehicle Design::Vehicle::Mass above zero", "_rule_positive-def", "proj-1")
}

// An identity that comes of a rule's xmi:id and is another element's own is left to that element, with a note.
func TestIdentityOfARulesDefinitionThatIsAnotherElementsIsNotWritten(t *testing.T) {
	r := migrateDocumentOptions(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_mass" name="mass"/>
      <ownedRule xmi:type="uml:Constraint" xmi:id="_r" name="heavy" constrainedElement="_b">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="_r_spec">
          <language>SysML</language>
          <body>mass > 0</body>
        </specification>
      </ownedRule>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_r-def" name="Other"/>`, `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>`, migrate.Options{ProjectID: "p"})
	wantClean(t, "t.sysml", r)
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Other", "_r-def", "p")
	wantIdentity(t, table, idx, "Model::Rover::heavy", "_r", "p")
	wantIdentity(t, table, idx, "Model::Rover::Heavy::context", "_r-context", "p")
	if n := bytes.Count(r.Notation, []byte(`id = "_r-def"`)); n != 1 {
		t.Errorf("_r-def identifies %d declarations:\n%s", n, r.Notation)
	}
	notes := ""
	for _, e := range entriesFor(r, "_r") {
		notes += e.Note
	}
	if !strings.Contains(notes, "no identity is written for Model::Rover::Heavy: _r-def is the xmi:id of another element") {
		t.Errorf("_r notes = %q", notes)
	}
}

// A made id gives way to every xmi:id the document writes and to one that would be an id
// derived under it; where the conversion takes one back, the note names the made id.
func TestIdentityMadeOfAnXMIIDGivesWayToEveryIDOfTheDocument(t *testing.T) {
	rover := func(rule, spec string) string {
		return `
    <packagedElement xmi:type="uml:Class" xmi:id="_b" name="Rover">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_mass" name="mass"/>
      <ownedAttribute xmi:type="uml:Port" xmi:id="_p" name="feed" type="_speed" aggregation="composite"/>
      <ownedRule xmi:type="uml:Constraint" xmi:id="` + rule + `" name="heavy" constrainedElement="_b">
        <specification xmi:type="uml:OpaqueExpression" xmi:id="` + spec + `">
          <language>SysML</language>
          <body>mass > 0</body>
        </specification>
      </ownedRule>
    </packagedElement>
    <packagedElement xmi:type="uml:DataType" xmi:id="_speed" name="Speed"/>`
	}
	other := func(id string) string {
		return `
    <packagedElement xmi:type="uml:Class" xmi:id="` + id + `" name="Other"/>`
	}
	diagram := func(id string) string {
		return `
    <xmi:Extension extender="Example UML Tool 1.0">
      <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="` + id + `" name="Rover BDD" ownerOfDiagram="_b">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject xmlns:diagram="http://www.example.com/tool/diagram" type="SysML Block Definition Diagram" umlType="Class Diagram">
                <diagramContents><usedElements>_b</usedElements></diagramContents>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
      </modelExtension>
    </xmi:Extension>`
	}
	const applied = `
  <sysml:Block xmi:id="_sb" base_Class="_b"/>
  <sysml:FlowPort xmi:id="_fp" base_Port="_p" direction="out"/>`
	const heavy, payload = "Model::Rover::Heavy", "Model::Rover::feed::feed"
	derived := func(name, id, made string) string {
		return "no identity is written for " + name + ": the xmi:id " + id + " of another element is an id derived of " + made
	}
	written := func(name, made string) string {
		return "no identity is written for " + name + ": " + made + " is the xmi:id of another element"
	}
	for _, c := range []struct {
		name, members, applications string
		// made is the id that gives way, of is the element it is made of, kept the Other that keeps its own.
		made, of, note, kept string
	}{
		{name: "an owning-membership id under a definition's", members: rover("_r", "_r_spec") + other("_r-def_om"), applications: applied,
			made: "_r-def", of: "_r", note: derived(heavy, "_r-def_om", "_r-def"), kept: "_r-def_om"},
		{name: "an expression-node id under a definition's", members: rover("_r", "_r_spec") + other("_r-def_p0"), applications: applied,
			made: "_r-def", of: "_r", note: derived(heavy, "_r-def_p0", "_r-def"), kept: "_r-def_p0"},
		{name: "an owning-membership id under a context parameter's", members: rover("_r", "_r_spec") + other("_r-context_om"), applications: applied,
			made: "_r-context", of: "_r", note: derived(heavy+"::context", "_r-context_om", "_r-context"), kept: "_r-context_om"},
		{name: "an owning-membership id under a payload's", members: rover("_r", "_r_spec") + other("_p-payload_om"), applications: applied,
			made: "_p-payload", of: "_p", note: derived(payload, "_p-payload_om", "_p-payload"), kept: "_p-payload_om"},
		{name: "an element's", members: rover("_r", "_r_spec") + other("_p-payload"), applications: applied,
			made: "", of: "_p", note: written(payload, "_p-payload"), kept: "_p-payload"},
		{name: "a child's that is not reported", members: rover("_r", "_r-def"), applications: applied,
			made: "_r-def", of: "_r", note: written(heavy, "_r-def")},
		{name: "a diagram's", members: rover("_r", "_r_spec") + diagram("_r-def"), applications: applied,
			made: "_r-def", of: "_r", note: written(heavy, "_r-def")},
		{name: "a stereotype application's", members: rover("_r", "_r_spec"), applications: applied + `
  <sysml:Block xmi:id="_r-context" base_Class="_speed"/>`,
			made: "_r-context", of: "_r", note: written(heavy+"::context", "_r-context")},
		{name: "a table's", members: rover("_r", "_r_spec") + diagram("_d"), applications: applied + `
  <MagicDraw_Profile:DiagramTable xmlns:MagicDraw_Profile="http://www.omg.org/spec/UML/20131001/MagicDrawProfile" xmi:id="_r-def" base_Diagram="_d" scope="_b"/>`,
			made: "_r-def", of: "_r", note: written(heavy, "_r-def")},
		{name: "one the conversion takes back", members: rover("_b_p", "_r_spec"), applications: applied,
			made: "_b_p-def", of: "_b_p", note: "the identity _b_p-def made of its xmi:id is not written: it is an expression-node id of Model::Rover"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := migrateDocumentOptions(t, c.members, c.applications, migrate.Options{ProjectID: "p"})
			wantClean(t, "t.sysml", r)
			if c.made != "" && bytes.Contains(r.Notation, []byte(`id = "`+c.made+`"`)) {
				t.Errorf("%s is written as an identity:\n%s", c.made, r.Notation)
			}
			table, idx := identityTable(t, r.Notation)
			if c.kept != "" {
				wantIdentity(t, table, idx, "Model::Other", c.kept, "p")
			}
			wantIdentity(t, table, idx, "Model::Rover", "_b", "p")
			notes := ""
			for _, e := range entriesFor(r, c.of) {
				notes += e.Note
			}
			if !strings.Contains(notes, c.note) {
				t.Errorf("%s notes = %q, want %q", c.of, notes, c.note)
			}
			if strings.Contains(notes, "its xmi:id is not written as its identity") {
				t.Errorf("%s notes = %q: its own xmi:id is written", c.of, notes)
			}
			wantIdentity(t, table, idx, map[string]string{"_r": "Model::Rover::heavy", "_p": "Model::Rover::feed", "_b_p": "Model::Rover::heavy"}[c.of], c.of, "p")
		})
	}
}

func fixtureXMI(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/xmi/" + name + ".xmi")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A pin, the result of an action, the payload of an accept, a reception and the context
// parameter of a behavior are each declared in v2 and take an identity of their own.
func TestIdentityReachesTheDeclarationsOfABehavior(t *testing.T) {
	for fixture, want := range map[string]map[string]string{
		"object_flows": {
			"Model::Pipeline::gate::produce::y": "_gpy",
			"Model::Pipeline::gate::consume::v": "_gcv",
			"Model::Pipeline::Stream::context":  "_stream-context",
		},
		"stub_actions": {
			"Model::Rig::sampling::gain::result":  "_gainOut",
			"Model::Rig::record::set last::value": "_rSetVal",
		},
		"accept_payload_name": {
			"Model::AccProbe::Wait::wait::s3": "_payload",
		},
		"heater_receptions": {
			"Model::Heater::setLevel": "_rcvSet",
			"Model::Heater::reset":    "_rcvReset",
			"Model::Heater::Reset":    "_rcvReset-def",
		},
	} {
		r := migrateProject(t, fixtureXMI(t, fixture), "proj-1")
		table, idx := identityTable(t, r.Notation)
		for fqn, id := range want {
			wantIdentity(t, table, idx, fqn, id, "proj-1")
		}
		if again := migrateProject(t, fixtureXMI(t, fixture), "proj-1"); !bytes.Equal(r.Notation, again.Notation) {
			t.Errorf("%s: a second migration writes other bytes", fixture)
		}
		seen := map[string]bool{}
		for _, line := range strings.Split(string(r.Notation), "\n") {
			if strings.Contains(line, "ElementId about ") {
				if seen[line] {
					t.Errorf("%s: identified twice: %s", fixture, strings.TrimSpace(line))
				}
				seen[line] = true
			}
		}
	}
}

// A pin's identity follows it through a rename, and an identity made of a reception's
// xmi:id gives way to the element whose own xmi:id it is.
func TestIdentityOfABehaviorsDeclarationsFollowsARenameAndGivesWay(t *testing.T) {
	renamed := migrateProject(t, bytes.ReplaceAll(fixtureXMI(t, "object_flows"),
		[]byte(`xmi:id="_gpy" name="y"`), []byte(`xmi:id="_gpy" name="made"`)), "proj-1")
	table, idx := identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Pipeline::gate::produce::made", "_gpy", "proj-1")

	taken := migrateProject(t, bytes.ReplaceAll(fixtureXMI(t, "heater_receptions"),
		[]byte(`"_bpnAmount"`), []byte(`"_rcvReset-def"`)), "proj-1")
	table, idx = identityTable(t, taken.Notation)
	wantIdentity(t, table, idx, "Model::Heater::reset", "_rcvReset", "proj-1")
	if got := declaredIdentities(t, table)["_rcvReset-def"]; got == "Model::Heater::Reset" {
		t.Error("Model::Heater::Reset is identified by _rcvReset-def, the xmi:id of another element")
	}
	notes := ""
	for _, e := range entriesFor(taken, "_rcvReset") {
		notes += e.Note
	}
	if !strings.Contains(notes, "no identity is written for Model::Heater::Reset: _rcvReset-def is the xmi:id of another element") {
		t.Errorf("_rcvReset notes = %q", notes)
	}
}

// interfaceTarget calls an operation of an interface on the object a parameter holds.
const interfaceTarget = `
    <packagedElement xmi:type="uml:Interface" xmi:id="_motor" name="Motor">
      <ownedOperation xmi:type="uml:Operation" xmi:id="_spin" name="Spin"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Activity" xmi:id="_turn" name="Turn">
      <ownedParameter xmi:type="uml:Parameter" xmi:id="_turnMotor" name="motor" direction="in" type="_motor"/>
      <node xmi:type="uml:ActivityParameterNode" xmi:id="_turnMotorN" name="motor" parameter="_turnMotor"/>
      <node xmi:type="uml:InitialNode" xmi:id="_ti"/>
      <node xmi:type="uml:CallOperationAction" xmi:id="_call" name="spin" operation="_spin">
        <target xmi:type="uml:InputPin" xmi:id="_callTgt" name="target"/>
      </node>
      <node xmi:type="uml:ActivityFinalNode" xmi:id="_tf"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_te1" source="_ti" target="_call"/>
      <edge xmi:type="uml:ObjectFlow" xmi:id="_tof" source="_turnMotorN" target="_callTgt"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_te2" source="_call" target="_tf"/>
    </packagedElement>`

// The parameter a call declares for its target pin takes the pin's xmi:id, whether the
// call performs the operation's usage on the object or is typed by the operation's def.
func TestIdentityReachesTheTargetPinOfACall(t *testing.T) {
	r := migrateDocumentOptions(t, motorNetwork, motorNetworkApplications, migrate.Options{ProjectID: "proj-1"})
	wantLine(t, r.Notation, "in target : Motor[1];")
	wantLine(t, r.Notation, "perform action 'spin on target' ::> target.spin;")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Net::Turn::spin::target", "_callTgt", "proj-1")

	r = migrateDocumentOptions(t, interfaceTarget, "", migrate.Options{ProjectID: "proj-1"})
	wantLine(t, r.Notation, "action spin : Motor::Spin {")
	wantLine(t, r.Notation, "in target : Motor[1];")
	table, idx = identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Turn::spin::target", "_callTgt", "proj-1")
}

// An accept that is not written keeps its place as an action declaring its pin: the pin
// is identified under the name it is declared by, and no payload is, none being written.
func TestIdentityOfAnAcceptThatIsNotWrittenIsItsPins(t *testing.T) {
	data := bytes.ReplaceAll(fixtureXMI(t, "accept_payload_name"),
		[]byte(`<packagedElement xmi:type="uml:SignalEvent" xmi:id="_event" signal="_signal"/>`),
		[]byte(`<packagedElement xmi:type="uml:AnyReceiveEvent" xmi:id="_event"/>`))
	data = bytes.ReplaceAll(data, []byte(`xmi:id="_payload" name="s3"`), []byte(`xmi:id="_payload"`))
	r := migrateProject(t, data, "proj-1")
	wantLine(t, r.Notation, "out 'out'[1];")
	if strings.Contains(string(r.Notation), "Wait::wait::result") {
		t.Errorf("an identity is written for a payload that is not declared:\n%s", r.Notation)
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::AccProbe::Wait::wait::out", "_payload", "proj-1")
}

// An accept of a time or of a change binds no payload, so its result pin is not declared
// and no identity is written for it, nor a note that one was withdrawn.
func TestIdentityOfAnAcceptOfATimeOrAChangeHasNoPayload(t *testing.T) {
	for name, event := range map[string]string{
		"time":   `<packagedElement xmi:type="uml:TimeEvent" xmi:id="_event" isRelative="true"><when xmi:type="uml:TimeExpression" xmi:id="_w"><expr xmi:type="uml:Duration" xmi:id="_d"><expr xmi:type="uml:LiteralString" xmi:id="_l" value="5 s"/></expr></when></packagedElement>`,
		"change": `<packagedElement xmi:type="uml:ChangeEvent" xmi:id="_event"><changeExpression xmi:type="uml:OpaqueExpression" xmi:id="_cx"><body>1 > 0</body></changeExpression></packagedElement>`,
	} {
		for _, pin := range []string{`xmi:id="_payload" name="got"`, `xmi:id="_payload"`} {
			t.Run(name, func(t *testing.T) {
				data := bytes.ReplaceAll(fixtureXMI(t, "accept_payload_name"),
					[]byte(`<packagedElement xmi:type="uml:SignalEvent" xmi:id="_event" signal="_signal"/>`), []byte(event))
				data = bytes.ReplaceAll(data, []byte(`xmi:id="_payload" name="s3"`), []byte(pin))
				r := migrateProject(t, data, "proj-1")
				if !strings.Contains(string(r.Notation), "action wait accept ") {
					t.Fatalf("the accept is not written:\n%s", r.Notation)
				}
				if strings.Contains(string(r.Notation), `"_payload"`) {
					t.Errorf("an identity is written for a payload that is not declared:\n%s", r.Notation)
				}
				for _, e := range entriesFor(r, "_payload") {
					if strings.Contains(e.Note, "identity") {
						t.Errorf("_payload note = %q", e.Note)
					}
				}
				identityTable(t, r.Notation)
			})
		}
	}
}
