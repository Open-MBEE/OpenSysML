package semantics

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// impliedRowDifferences are the declarations of the fixtures under
// testdata/implied_specializations whose implied Specializations differ from the pilot's, with what is answered instead.
var impliedRowDifferences = map[string]struct {
	generals []string
	reason   string
}{
	"R::ReOwner::sr": {[]string{"Views::Rendering::subrenderings"},
		"one feature of the owner is derived per usage: checkPartUsageSubpartSpecialization is not added beside the rendering's"},
	"K::bd": {[]string{"Links::selfLinks"},
		"checkBindingConnectorSpecialization names Links::selfLinks; the pilot implies Links::links for a binding connector with no ends"},
	"K::su": {[]string{"Occurrences::happensBeforeLinks"},
		"checkSuccessionSpecialization names Occurrences::happensBeforeLinks; the pilot implies Links::links for a succession with no ends"},
	"K::I": {[]string{"Links::Link", "Performances::Performance"},
		"an interaction is a behavior too (checkBehaviorSpecialization) and a Link is not a Performance; the pilot implies Links::Link alone"},
	"K::Owner::os": {[]string{"Objects::objects", "Occurrences::Occurrence::suboccurrences"},
		"checkFeatureSuboccurrenceSpecialization holds of a composite feature typed by a structure in a class; the pilot implies nothing for it"},
	"K::BOwner::bex": {[]string{"Performances::evaluations"},
		"one feature of the owner is derived per usage: checkStepEnclosedPerformanceSpecialization is not added beside the expression's base"},
}

// Every named declaration of the fixtures owns the implied Specializations the pilot's including
// export states for it (rows.*.pilot.txt: owner, tab, general), but for the listed differences.
func TestImpliedSpecializationsAgreeWithThePilotPerRow(t *testing.T) {
	declared := map[string]bool{}
	for name, kind := range map[string]source.Kind{"rows.sysml": source.KindSysML, "rows.kerml": source.KindKerML} {
		dir := filepath.Join("testdata", "implied_specializations")
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		oracle, err := os.ReadFile(filepath.Join(dir, name+".pilot.txt"))
		if err != nil {
			t.Fatal(err)
		}
		pilot := map[string][]string{}
		for _, line := range strings.Split(strings.TrimSpace(string(oracle)), "\n") {
			owner, general, ok := strings.Cut(line, "\t")
			if !ok {
				t.Fatalf("%s.pilot.txt: malformed row %q", name, line)
			}
			pilot[owner] = append(pilot[owner], general)
		}
		m, root := buildModelWithLibraryNamedKind(t, name, kind, string(src))
		idx := m.resolver.Index()
		root.WalkDeclarations(func(sym *symbols.Symbol) {
			if sym.Name == "" || sym.Kind == symbols.SymbolPackage {
				return
			}
			owner := idx.GetFQN(sym)
			declared[owner] = true
			var got []string
			for _, general := range m.ImpliedSpecializations(sym) {
				got = append(got, idx.GetFQN(general))
				if !slices.Contains(m.DirectSupertypes(sym), general) && !slices.Contains(m.ImplicitSubsettings(sym), general) {
					t.Errorf("%s: %s is read by neither inheritance nor ImplicitSubsettings", owner, idx.GetFQN(general))
				}
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(pilot[owner]))
			diff, differs := impliedRowDifferences[owner]
			switch {
			case !differs && !slices.Equal(got, want):
				t.Errorf("%s: implied generals %v, the pilot's %v", owner, got, want)
			case differs && slices.Equal(got, want):
				t.Errorf("%s: agrees with the pilot now; drop it from impliedRowDifferences", owner)
			case differs && !slices.Equal(got, diff.generals):
				t.Errorf("%s: implied generals %v, want %v (%s)", owner, got, diff.generals, diff.reason)
			}
		})
		for owner := range pilot {
			if !declared[owner] {
				t.Errorf("%s.pilot.txt names %s, which the fixture does not declare", name, owner)
			}
		}
	}
	for owner := range impliedRowDifferences {
		if !declared[owner] {
			t.Errorf("impliedRowDifferences names %s, which no fixture declares", owner)
		}
	}
}

// KerML §8.4.2: an implied Specialization is left out when another one, owned or implied, has
// the same general or a subtype of it, and members of a specialization cycle each keep their base.
func TestImpliedSpecializationsRedundancyRules(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "redundancy.sysml", source.KindSysML, `package P {
		part def A; part def B :> A; part def C :> Parts::Part;
		part def X :> Y; part def Y :> X;
		part top; part typed : A; part sub :> top;
		part def O { part nested; part stated :> Items::Item::subparts; part viaSibling :> nested; part viaChain :> viaSibling; }
		action def Act { action x; action y :> x; }
		individual part def I; individual occurrence def J;
		metadata def tagged :> Metaobjects::SemanticMetadata { :>> baseType = A meta SysML::PartDefinition; }
		#tagged individual part def TI; #tagged part def TN; #tagged part def TW :> A; #tagged part def TB :> B;
		action act; part fam { variation action choice { variant act; } }
		variation part def VD { variant top; }
		occurrence def Occ { snapshot occurrence shot; }
		part bs : A[*] :> Parts::parts;
		metadata def marked :> Metaobjects::SemanticMetadata { :>> baseType = bs meta SysML::Usage; }
		#marked part m1 : A; part def Host { #marked part m2 : A; }
		ref generic ::> top; part viaReferences ::> generic;
		requirement def RD; requirement rq : RD; constraint cc { true }
		requirement grp { require rq; requirement refd ::> rq; }
		analysis def An { objective obj { require rq; } }
	}`)
	idx := m.resolver.Index()
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"P::A", []string{"Parts::Part"}},
		{"P::B", nil},
		{"P::C", nil},
		{"P::X", []string{"Parts::Part"}},
		{"P::Y", []string{"Parts::Part"}},
		{"P::top", []string{"Parts::parts"}},
		{"P::typed", []string{"Parts::parts"}},
		{"P::sub", nil},
		{"P::O::nested", []string{"Items::Item::subparts"}},
		{"P::O::stated", nil},
		{"P::O::viaSibling", nil},
		{"P::O::viaChain", nil},
		{"P::Act::y", nil},
		// checkMetadataFeatureSemanticSpecialization: the baseType of the keyword is an implied general.
		{"P::TI", []string{"Occurrences::Life", "P::A"}},
		{"P::TN", []string{"P::A"}},
		// A base the declaration writes, or a subtype of it, is not implied a second time.
		{"P::TW", nil},
		{"P::TB", nil},
		{"P::I", []string{"Parts::Part", "Occurrences::Life"}},
		// A bare `variant x;` is a ReferenceUsage of no kind, and its ReferenceSubsetting an ownedSpecialization.
		{"P::fam::choice::act", []string{"P::fam::choice"}},
		{"P::VD::top", []string{"P::VD"}},
		// A composite portion is a suboccurrence too (SysML checkOccurrenceUsageSuboccurrenceSpecialization).
		{"P::Occ::shot", []string{"Occurrences::Occurrence::snapshots", "Occurrences::Occurrence::suboccurrences"}},
		// The baseType of semantic metadata is an implied general (KerML checkMetadataFeatureSemanticSpecialization).
		{"P::m1", []string{"P::bs"}},
		{"P::Host::m2", []string{"P::bs", "Items::Item::subparts"}},
		{"P::J", []string{"Occurrences::Life"}},
		// A referenced feature reaches the kind's base through the feature it references in turn.
		{"P::viaReferences", nil},
		// The referenced requirement reaches the kind's base, not the collection its referrer is required in.
		{"P::grp::rq", []string{"Requirements::RequirementCheck::constraints"}},
		{"P::grp::refd", []string{"Requirements::RequirementCheck::subrequirements"}},
		{"P::An::obj::rq", []string{"Requirements::RequirementCheck::constraints"}},
	} {
		sym := auditLibraryBases(t, root, tc.path)
		var got []string
		for _, general := range m.ImpliedSpecializations(sym) {
			got = append(got, idx.GetFQN(general))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: implied generals %v, want %v", tc.path, got, tc.want)
		}
		// What is left out is still reached, so inheritance loses nothing by the rules.
		for _, general := range m.ImplicitGenerals(sym) {
			if !slices.Contains(m.ImpliedSpecializations(sym), general) && !slices.ContainsFunc(m.DirectSupertypes(sym), func(other *symbols.Symbol) bool {
				return other != general && m.Conforms(other, general)
			}) && !slices.ContainsFunc(m.ImpliedSpecializations(sym), func(other *symbols.Symbol) bool { return m.Conforms(other, general) }) &&
				!m.specializesByReference(m.ReferencedFeature(sym), general, map[*symbols.Symbol]bool{}) {
				t.Errorf("%s: %s is left out and no other general reaches it", tc.path, idx.GetFQN(general))
			}
		}
	}
}

// TestAssertedReferenceRoleBase: `assert c;` and `assert not c;` take the assert role's base, as the
// `assert constraint` form does (SysML checkAssertConstraintUsageSpecialization).
func TestAssertedReferenceRoleBase(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "a.sysml", source.KindSysML, `package P {
		constraint cc { true }
		part host { assert cc; assert not cc; }
	}`)
	idx := m.resolver.Index()
	var got [][]string
	for _, child := range nestedSym(t, root, "P::host").Scope.AnonymousMembers() {
		var generals []string
		for _, general := range m.ImpliedSpecializations(child) {
			generals = append(generals, idx.GetFQN(general))
		}
		got = append(got, generals)
	}
	want := [][]string{
		{"Constraints::assertedConstraintChecks", "Items::Item::checkedConstraints"},
		{"Constraints::negatedConstraintChecks", "Items::Item::checkedConstraints"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("implied generals %v, want %v", got, want)
	}
}
