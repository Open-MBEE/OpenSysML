package migrate_test

import (
	"bytes"
	"os"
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
	if strings.Contains(string(r.Notation), `"_v3"`) {
		t.Errorf("the node's variable is identified:\n%s", r.Notation)
	}
	if es := entriesFor(r, "_v3"); len(es) != 1 || !strings.Contains(es[0].Note, "its xmi:id is not written as its identity: it is private to 'inner'") {
		t.Errorf("entries for _v3 = %+v", es)
	}
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Rover::drive::speed", "_v", "p")
	wantIdentity(t, table, idx, "Model::Mode::unnamed", "_un", "p")
}
