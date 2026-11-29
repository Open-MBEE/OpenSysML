package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A succession's source end written without a reference (`then`, a transition's `first`) refers to the feature
// before it through an implied ReferenceSubsetting: an owned one once implied relationships are included, as the
// pilot holds it, and none before (SysML.xtext EmptySourceEndMember, checkConnectorEndReferenceSubsetting).
func TestSuccessionFirstEndReferenceIsImplied(t *testing.T) {
	const src = `package P {
		attribute def Sig;
		action def Unnamed { action a1; action a2; first a1 then a2; }
		action def Shorthand { action a1; action a2; first a1; then a2; }
		action def Declared { action a1; then action a2; }
		action def NodeEnds { action a1; first a1; then accept Sig; then action a3; }
		action def Guarded { action a1; decide d; succession g first d if true then a1; }
		state def Machine { state s1; state s2; transition t first s1 accept Sig then s2; }
		state def M { state s1; then s2; state s2; }
	}`
	// Per owner, each succession's first end: the feature it references and whether the subsetting is implied.
	type first struct {
		target  string
		implied bool
	}
	want := map[string][]first{
		"Unnamed":   {{"a1", false}},
		"Shorthand": {{"a1", true}},
		"Declared":  {{"a1", true}},
		"NodeEnds":  {{"a1", true}, {"", true}},
		"Guarded":   {{"d", true}},
		"Machine":   {{"s1", true}},
		"M":         {{"s1", true}},
	}
	for _, included := range []bool{false, true} {
		m, root := buildModelWithLibraryNamedKind(t, "first-end.sysml", source.KindSysML, src)
		if included {
			m.IncludeImpliedRelationships()
		}
		for owner, firsts := range want {
			var successions []*symbols.Symbol
			walkWithHeld(m, root, func(sym *symbols.Symbol) {
				if mc := m.MetaclassOf(sym); mc == nil || mc.Name != "SuccessionAsUsage" {
					return
				}
				for at := sym; at != nil; at = m.ownerOf(at) {
					if at.Name == owner {
						successions = append(successions, sym)
						return
					}
				}
			})
			if len(successions) != len(firsts) {
				t.Errorf("included=%v %s: %d successions, want %d", included, owner, len(successions), len(firsts))
				continue
			}
			for i, succession := range successions {
				ends := elementsOf(m, succession, "connectorEnd")
				if len(ends) != 2 {
					t.Errorf("included=%v %s succession %d: %d ends, want 2", included, owner, i, len(ends))
					continue
				}
				subsettings := elementsOf(m, ends[0], "ownedReferenceSubsetting")
				if firsts[i].implied && !included {
					if len(subsettings) != 0 {
						t.Errorf("%s succession %d: the first end owns a ReferenceSubsetting with implied relationships left out", owner, i)
					}
				} else if len(subsettings) != 1 {
					t.Errorf("included=%v %s succession %d: the first end owns %d ReferenceSubsettings, want 1", included, owner, i, len(subsettings))
				} else {
					implied, _ := m.ReflectiveFeatureValue(subsettings[0], "isImplied")
					var name string
					for _, target := range elementsOf(m, subsettings[0], "referencedFeature") {
						name = target.Name
					}
					if name != firsts[i].target || implied.Bool != firsts[i].implied {
						t.Errorf("included=%v %s succession %d: the first end references %q (implied %v), want %q (implied %v)",
							included, owner, i, name, implied.Bool, firsts[i].target, firsts[i].implied)
					}
				}
				// relatedFeature is derived from the ends' references either way.
				related := elementsOf(m, succession, "relatedFeature")
				if len(related) != 2 || related[0].Name != firsts[i].target {
					t.Errorf("included=%v %s succession %d: relatedFeature = %v, want its two ends' features", included, owner, i, related)
				}
			}
		}
	}
}
