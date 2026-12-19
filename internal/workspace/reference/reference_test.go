package reference

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// memorySource is a library held in memory; a nil text makes the read fail.
type memorySource map[string][]byte

func (m memorySource) List() []string {
	var names []string
	for name := range m {
		names = append(names, name)
	}
	return names
}

func (m memorySource) Read(name string) ([]byte, error) {
	if m[name] == nil {
		return nil, fmt.Errorf("unreadable")
	}
	return m[name], nil
}

func testSet(library libs.Source) *Set {
	release := Release{ID: "2099-01", Metamodel: "20990101", Repository: PilotRepository}
	classes := []ontology.Class{
		{Name: "Element", Abstract: true},
		{Name: "Left", Parents: []string{"Element"}},
		{Name: "Right", Parents: []string{"Element"}},
		{Name: "Both", Parents: []string{"Left", "Right"}},
	}
	properties := []ontology.Property{
		{Name: "name", DefiningClass: "Element", Range: "http://www.w3.org/2001/XMLSchema#string", IRI: "x#Element_name"},
		{Name: "side", DefiningClass: "Right", Range: "x#Element", Upper: -1, Many: true, Derived: true},
		{Name: "side", DefiningClass: "Left", Range: "x#Element", Lower: 1},
		{Name: "own", DefiningClass: "Both", Range: "x#Kind", HasDefault: true, Default: "a"},
	}
	enums := []ontology.Enumeration{{Name: "Kind", Literals: []string{"a", "b"}}}
	return NewSet(release, classes, properties, enums, library)
}

func TestBundledReleaseIsTheGeneratedPin(t *testing.T) {
	r := Bundled().Release()
	want := Release{
		ID: ontology.SourceTag, Metamodel: ontology.Version, MetamodelURI: "https://www.omg.org/spec/SysML/" + ontology.Version,
		Repository: PilotRepository, Commit: ontology.SourceCommit, Bundled: true,
	}
	if r != want {
		t.Errorf("release = %+v, want %+v", r, want)
	}
}

func TestMetaclassListsOwnThenInheritedProperties(t *testing.T) {
	m, ok := testSet(nil).Metaclass("Both")
	if !ok {
		t.Fatal("Both not found")
	}
	if !reflect.DeepEqual(m.Ancestors, []string{"Element", "Left", "Right"}) || !reflect.DeepEqual(m.Parents, []string{"Left", "Right"}) {
		t.Errorf("parents %v ancestors %v", m.Parents, m.Ancestors)
	}
	var got []string
	for _, p := range m.Properties {
		got = append(got, p.DefiningClass+"::"+p.Name+" "+p.Type+" "+p.Multiplicity)
	}
	want := []string{"Both::own Kind 0..1", "Element::name string 0..1", "Left::side Element 1..1", "Right::side Element 0..*"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("properties = %v, want %v", got, want)
	}
	if d := m.Properties[0].Default; d == nil || *d != "a" {
		t.Errorf("default = %v", d)
	}
	if m.Source.URL != PilotRepository+"/blob/2099-01/org.omg.sysml/model/SysML.ecore" {
		t.Errorf("source = %+v", m.Source)
	}
}

func TestPropertyIsTheNearestDeclaration(t *testing.T) {
	s := testSet(nil)
	for _, tc := range []struct{ class, name, defining string }{
		{"Both", "own", "Both"},
		{"Both", "name", "Element"},
		{"Both", "side", "Left"},
		{"Right", "side", "Right"},
	} {
		p, ok := s.Property(tc.class, tc.name)
		if !ok || p.DefiningClass != tc.defining {
			t.Errorf("%s::%s defined by %q (found %v), want %s", tc.class, tc.name, p.DefiningClass, ok, tc.defining)
		}
	}
	if _, ok := s.Property("Left", "own"); ok {
		t.Error("Left has no property own")
	}
	if _, ok := s.Property("Missing", "name"); ok {
		t.Error("a class the metamodel lacks has no properties")
	}
}

func TestLookupReadsMetamodelAndLibraryNames(t *testing.T) {
	s := testSet(memorySource{
		"Systems Library/Lib.sysml":     []byte("package Lib {\n\tpart def Left;\n\tpackage Inner {\n\t\tattribute <k> 'a b' : Left;\n\t}\n}\n"),
		"OpenSysML Libraries/Ext.sysml": []byte("package Ext { part def E; }\n"),
		"NOTICE":                        []byte("not a model"),
	})
	a, err := s.Lookup(" SysML::Left ")
	if err != nil || a.Metaclass == nil || a.Metaclass.Name != "Left" || len(a.Declarations) != 0 {
		t.Fatalf("SysML::Left = %+v, %v", a, err)
	}
	a, err = s.Lookup("Kind")
	if err != nil || a.Enumeration == nil || !reflect.DeepEqual(a.Enumeration.Literals, []string{"a", "b"}) {
		t.Fatalf("Kind = %+v, %v", a, err)
	}
	a, err = s.Lookup("KerML::Both::side")
	if err != nil || a.Property == nil || a.Property.DefiningClass != "Left" {
		t.Fatalf("KerML::Both::side = %+v, %v", a, err)
	}
	a, err = s.Lookup("Lib::Left")
	if err != nil || len(a.Declarations) != 1 {
		t.Fatalf("Lib::Left = %+v, %v", a, err)
	}
	d := a.Declarations[0]
	wantURL := PilotRepository + "/blob/2099-01/sysml.library/Systems%20Library/Lib.sysml#L2"
	if d.Line != 2 || d.Column != 2 || d.Text != "part def Left;" || d.Kind != "partDef" || !d.Normative ||
		d.Library != "Systems Library" || d.Source.URL != wantURL || d.Source.Release != "2099-01" {
		t.Errorf("declaration = %+v", d)
	}
	byName, err1 := s.Lookup("Lib::Inner::'a b'")
	byShort, err2 := s.Lookup("Lib::Inner::k")
	if err1 != nil || err2 != nil || !reflect.DeepEqual(byName.Declarations, byShort.Declarations) || byName.Declarations[0].Line != 4 {
		t.Errorf("name %+v (%v), short name %+v (%v)", byName.Declarations, err1, byShort.Declarations, err2)
	}
	a, err = s.Lookup("Ext::E")
	if err != nil || a.Declarations[0].Normative || a.Declarations[0].Source.Release != "" ||
		a.Declarations[0].Source.Path != "libraries/Ext.sysml" ||
		a.Declarations[0].Source.URL != "https://github.com/Open-MBEE/OpenSysML-Extensions-Library/blob/"+ExtensionCommit+"/libraries/Ext.sysml#L1" {
		t.Errorf("Ext::E = %+v, %v", a.Declarations, err)
	}
	var notFound *NotFoundError
	if _, err = s.Lookup("Lib::Missing"); !errors.As(err, &notFound) || notFound.Release != "2099-01" {
		t.Errorf("Lib::Missing: %v", err)
	}
	if _, err = s.Lookup("  "); err == nil {
		t.Error("an empty name is refused")
	}
}

func TestUnreadLibraryFilesAreReported(t *testing.T) {
	s := testSet(memorySource{"Systems Library/Gone.sysml": nil, "Systems Library/Lib.sysml": []byte("package Lib;")})
	a, err := s.Lookup("Lib")
	if err != nil || len(a.Unread) != 1 || !strings.HasPrefix(a.Unread[0], "Systems Library/Gone.sysml: ") {
		t.Errorf("unread = %v, %v", a.Unread, err)
	}
	// With no library at all the metamodel still answers, saying what it lacks.
	a, err = testSet(nil).Lookup("Left")
	if err != nil || a.Metaclass == nil || len(a.Unread) != 1 {
		t.Errorf("Left without a library = %+v, %v", a, err)
	}
	if _, err = testSet(nil).Lookup("Lib::Left"); err == nil {
		t.Error("a library name without a library is an error")
	}
}

// ExtensionCommit is the commit go.mod requires the module at; a tagged or
// replaced requirement names none, and the sync script's --check resolves a tag.
func TestExtensionCommitIsTheRequiredOne(t *testing.T) {
	const module = "github.com/Open-MBEE/OpenSysML-Extensions-Library"
	content, err := os.ReadFile("../../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	mod := string(content)
	if regexp.MustCompile(`(?m)^(replace\s+)?\s*` + regexp.QuoteMeta(module) + `(\s+v\S+)?\s+=>`).MatchString(mod) {
		t.Skip("go.mod replaces the module with a local tree")
	}
	required := regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(module) + `\s+(v\S+)`).FindStringSubmatch(mod)
	if required == nil {
		t.Fatalf("go.mod does not require %s", module)
	}
	commit := regexp.MustCompile(`[.-]\d{14}-([0-9a-f]{12})$`).FindStringSubmatch(required[1])
	if commit == nil {
		t.Skipf("go.mod requires the tagged %s", required[1])
	}
	if !strings.HasPrefix(ExtensionCommit, commit[1]) {
		t.Errorf("ExtensionCommit %s is not the commit go.mod requires (%s)", ExtensionCommit, required[1])
	}
}

func TestAReflectivePackageQualifiesOnlyWhatItHolds(t *testing.T) {
	s := testSet(memorySource{
		"Kernel Libraries/KerML.kerml": []byte("package KerML { package Root { metaclass Element; metaclass Left; } }"),
		"Systems Library/SysML.sysml":  []byte("package SysML { package Systems { metadata def Both; } }"),
	})
	for name, metaclass := range map[string]bool{"KerML::Left": true, "SysML::Left": true, "SysML::Both": true, "Both": true, "KerML::Both": false} {
		a, err := s.Lookup(name)
		if got := err == nil && a.Metaclass != nil; got != metaclass {
			t.Errorf("%s names a metaclass = %v, want %v (%v)", name, got, metaclass, err)
		}
	}
	if a, err := s.Lookup("SysML::Both::own"); err != nil || a.Property == nil {
		t.Errorf("SysML::Both::own = %+v, %v", a, err)
	}
	if a, err := s.Lookup("KerML::Both::own"); err == nil {
		t.Errorf("KerML::Both::own = %+v, want it to name nothing", a)
	}
}

func TestSearchMatchesAQualifiedName(t *testing.T) {
	s := testSet(memorySource{
		"Systems Library/Lib.sysml": []byte("package Lib { part def Left; part def Leftover; }\npackage Glib { part def Left; }"),
	})
	res, err := s.Search("lib::left", 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range res.Hits {
		got = append(got, h.QualifiedName)
	}
	if want := []string{"Lib::Left", "Lib::Leftover", "Glib::Left"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hits = %v, want %v", got, want)
	}
}

func TestSearchMatchesTheQualifiedNamesLookupAccepts(t *testing.T) {
	s := testSet(memorySource{
		"Kernel Libraries/KerML.kerml": []byte("package KerML { package Root { metaclass Element; metaclass Left; } }"),
		"Systems Library/SysML.sysml":  []byte("package SysML { package Systems { metadata def Both; } }"),
		"Systems Library/Views.sysml":  []byte("package Views { view def <gv> GeneralView; }"),
	})
	for query, want := range map[string][]string{
		"SysML::Both":  {"Both"},
		"KerML::Both":  nil,
		"KerML::Left":  {"Left"},
		"KerML::Root":  {"KerML::Root", "KerML::Root::Element", "KerML::Root::Left"},
		"sysml::lef":   {"Left"},
		"Views::gv":    {"Views::GeneralView"},
		"Views::g":     {"Views::GeneralView"},
		"Views::other": nil,
	} {
		res, err := s.Search(query, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, h := range res.Hits {
			got = append(got, h.QualifiedName)
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Search(%q) = %v, want %v", query, got, want)
		}
	}
}

func TestSearchRanksExactThenPrefixThenSubstring(t *testing.T) {
	s := testSet(memorySource{
		"Systems Library/Lib.sysml": []byte("package Lib { part def left; part def Leftover; part def cleft; attribute <LEFT> other; }"),
	})
	res, err := s.Search("LeFt", 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range res.Hits {
		got = append(got, h.Kind+" "+h.QualifiedName)
	}
	want := []string{"metaclass Left", "declaration Lib::left", "declaration Lib::other", "declaration Lib::Leftover", "declaration Lib::cleft"}
	if !reflect.DeepEqual(got, want) || res.Total != 5 {
		t.Errorf("hits = %v (total %d), want %v", got, res.Total, want)
	}
	res, err = s.Search("left", 2)
	if err != nil || len(res.Hits) != 2 || res.Total != 5 {
		t.Errorf("limited: %d hits of %d, %v", len(res.Hits), res.Total, err)
	}
	if res, err = s.Search("zzz", 0); err != nil || res.Total != 0 || res.Hits == nil {
		t.Errorf("no match: %+v, %v", res, err)
	}
	if _, err = s.Search(" ", 0); err == nil {
		t.Error("an empty query is refused")
	}
}

func TestBundledLibraryIsIndexedAsPublished(t *testing.T) {
	s := Bundled()
	a, err := s.Lookup("ScalarValues::Real")
	if err != nil || len(a.Declarations) != 1 {
		t.Fatalf("ScalarValues::Real = %+v, %v", a, err)
	}
	d := a.Declarations[0]
	if d.File != "Kernel Libraries/Kernel Data Type Library/ScalarValues.kerml" || d.Line == 0 || !strings.Contains(d.Text, "Real") ||
		!strings.HasSuffix(d.Source.URL, fmt.Sprintf("/ScalarValues.kerml#L%d", d.Line)) || len(a.Unread) != 0 {
		t.Errorf("declaration = %+v, unread %v", d, a.Unread)
	}
	a, err = s.Lookup("PartUsage")
	if err != nil || a.Metaclass == nil {
		t.Fatalf("PartUsage = %+v, %v", a, err)
	}
	if p, ok := s.Property("PartUsage", "partDefinition"); !ok || p.Type != "PartDefinition" || !p.Derived {
		t.Errorf("PartUsage::partDefinition = %+v, %v", p, ok)
	}
	if p, ok := s.Property("PartUsage", "declaredName"); !ok || p.DefiningClass != "Element" {
		t.Errorf("PartUsage::declaredName = %+v, %v", p, ok)
	}
}

func TestCatalogRefusesAReleaseItDoesNotCarry(t *testing.T) {
	c := NewCatalog(nil)
	for _, id := range []string{"", c.Bundled().ID} {
		if set, err := c.Set(t.Context(), id); err != nil || set != Bundled() {
			t.Errorf("Set(%q) = %v, %v", id, set, err)
		}
	}
	var unavailable *UnavailableReleaseError
	if _, err := c.Set(t.Context(), "1999-01"); !errors.As(err, &unavailable) || unavailable.Bundled != c.Bundled().ID {
		t.Errorf("Set(1999-01): %v", err)
	}
}
