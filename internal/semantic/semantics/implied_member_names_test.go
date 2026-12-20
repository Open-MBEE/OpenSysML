package semantics

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const impliedMemberNamesSrc = `package P {
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
		flow bare from tank.fuelOut to engine.fuelIn;
		message m of Fuel from tank to engine;
		ref p :> f.payload;
		ref s :> f.source;
		ref g :> f.target;
	}
	attribute def Go;
	state def Drive {
		state idle;
		transition t first idle accept Go then moving;
		state moving;
		ref link :> t.transitionLink;
		ref before :> t.transitionLinkSource;
	}
}`

// A feature a flow's or a transition's notation implies takes the name of the library feature it
// redefines (KerML 8.3.3.3.4 effectiveName), so it is the member of that name and the library
// feature is not inherited (8.3.3.1.10 removeRedefinedFeatures; 8.3.4.9.5 for the payload). A flow
// stating no payload owns none and inherits the library's.
func TestImpliedFeatureIsTheMemberOfItsDerivedName(t *testing.T) {
	for _, build := range []struct {
		name  string
		model func(*testing.T, string) (*Model, *symbols.Scope)
	}{{"walked", buildModelWithStdlib}, {"on demand", buildModelWithStdlibUnwalked}} {
		t.Run(build.name, func(t *testing.T) {
			m, root := build.model(t, impliedMemberNamesSrc)
			for _, tc := range []struct{ owner, name, masked string }{
				{"P::Vehicle::f", "payload", "Flows::Message::payload"},
				{"P::Vehicle::f", "source", "Flows::flows::source"},
				{"P::Vehicle::f", "target", "Flows::flows::target"},
				{"P::Vehicle::m", "payload", "Flows::Message::payload"},
				{"P::Drive::t", "transitionLink", "TransitionPerformances::TransitionPerformance::transitionLink"},
				{"P::Drive::t", "transitionLinkSource", "Actions::TransitionAction::transitionLinkSource"},
			} {
				owner := nestedSym(t, root, tc.owner)
				member, ok := m.LookupMember(owner, tc.name)
				if !ok || m.ownerOf(member) != owner {
					t.Errorf("%s::%s is %s, want the feature %s implies", tc.owner, tc.name, m.fqnOf(member), tc.owner)
					continue
				}
				if got := m.EffectiveNameOf(member); got != tc.name {
					t.Errorf("%s::%s is named %q", tc.owner, tc.name, got)
				}
				library := m.libraryTypeByFQN(tc.masked)
				if library == nil {
					t.Fatalf("no library feature %s", tc.masked)
				}
				if !m.InheritanceMasked(owner, library) {
					t.Errorf("%s inherits %s, which %s redefines", tc.owner, tc.masked, tc.name)
				}
				listed := 0
				for _, other := range m.Members(owner) {
					if m.EffectiveNameOf(other.Symbol) != tc.name {
						continue
					}
					listed++
					if other.Symbol != member || other.Inherited {
						t.Errorf("%s lists %s as %s (inherited %v)", tc.owner, tc.name, m.fqnOf(other.Symbol), other.Inherited)
					}
				}
				if listed != 1 {
					t.Errorf("%s lists %d members named %s, want 1", tc.owner, listed, tc.name)
				}
			}
			bare := nestedSym(t, root, "P::Vehicle::bare")
			if member, _ := m.LookupMember(bare, "payload"); m.fqnOf(member) != "Flows::Message::payload" {
				t.Errorf("bare::payload is %s, want the library's", m.fqnOf(member))
			}
		})
	}
}

// A feature chain reads the implied feature as its qualified name does.
func TestFeatureChainReadsTheImpliedFeature(t *testing.T) {
	m, root := buildModelWithStdlibUnwalked(t, impliedMemberNamesSrc)
	for _, tc := range []struct{ feature, owner, name string }{
		{"P::Vehicle::p", "P::Vehicle::f", "payload"},
		{"P::Vehicle::s", "P::Vehicle::f", "source"},
		{"P::Vehicle::g", "P::Vehicle::f", "target"},
		{"P::Drive::link", "P::Drive::t", "transitionLink"},
		{"P::Drive::before", "P::Drive::t", "transitionLinkSource"},
	} {
		sym, owner := nestedSym(t, root, tc.feature), nestedSym(t, root, tc.owner)
		want, _ := m.LookupMember(owner, tc.name)
		rels := RelationshipsOf(sym)
		if len(rels) != 1 {
			t.Fatalf("%s states %d relationships", tc.feature, len(rels))
		}
		path := m.ChainTargetPath(sym, rels[0].Kind, rels[0].Target)
		if !slices.Equal(path, []*symbols.Symbol{owner, want}) {
			t.Errorf("%s subsets %s, want %s.%s", tc.feature, fqnsOf(m, path), tc.owner, tc.name)
		}
		if supers := m.DirectSupertypes(sym); !slices.Contains(supers, want) {
			t.Errorf("%s specializes %s, want the %s of %s", tc.feature, fqnsOf(m, supers), tc.name, tc.owner)
		}
	}
}

// Namespace::member is a set: an implied feature that is a member under its derived name is read
// once by reflection, which also places a flow's ends and a transition's parts among the members.
func TestImpliedFeatureIsAReflectiveMemberOnce(t *testing.T) {
	m, root := buildModelWithStdlib(t, impliedMemberNamesSrc)
	flow := nestedSym(t, root, "P::Vehicle::f")
	owners := []*symbols.Symbol{flow, nestedSym(t, root, "P::Vehicle::m"), nestedSym(t, root, "P::Drive::t")}
	for _, end := range []string{"source", "target"} {
		sym, ok := m.LookupMember(flow, end)
		if !ok {
			t.Fatalf("f::%s is no member", end)
		}
		owners = append(owners, sym)
	}
	for _, sym := range owners {
		owner := m.EffectiveNameOf(sym)
		for _, feature := range []string{"member", "feature", "ownedMember"} {
			elements, _ := m.ReflectiveElements(sym, feature)
			seen := make(map[*symbols.Symbol]bool, len(elements))
			for _, element := range elements {
				if seen[element] {
					t.Errorf("%s.%s holds %q twice", owner, feature, m.EffectiveNameOf(element))
				}
				seen[element] = true
			}
		}
	}
}

// A flow's end declares no body and owns the feature it names, which is a member of the end.
func TestFlowEndFeatureIsAMemberOfItsEnd(t *testing.T) {
	m, root := buildModelWithStdlib(t, impliedMemberNamesSrc)
	flow := nestedSym(t, root, "P::Vehicle::f")
	for end, name := range map[string]string{"source": "fuelOut", "target": "fuelIn"} {
		sym, ok := m.LookupMember(flow, end)
		if !ok {
			t.Fatalf("f::%s is no member", end)
		}
		feature := m.FlowEndFeatureMember(sym)
		if feature == nil || !slices.Contains(m.MembersOf(sym), feature) || m.EffectiveNameOf(feature) != name {
			t.Errorf("f::%s has no member %s among MembersOf", end, name)
		}
	}
}

// Inside the body of a flow or message, the name of the library feature an implied feature redefines
// reads that feature, the library's being masked there (KerML 8.3.3.1.10), whatever relationship names it.
func TestBodyOfAFlowReadsItsImpliedFeatureByName(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn { ref r :> payload; ref s :> source; }
		succession flow g of Fuel from tank.fuelOut to engine.fuelIn { ref r :> payload; }
		message m of Fuel from tank to engine { ref r :> payload; }
		flow bare from tank.fuelOut to engine.fuelIn { ref r :> payload; }
	}
}`)
	for _, tc := range []struct{ feature, owner, name string }{
		{"P::Vehicle::f::r", "P::Vehicle::f", "payload"},
		{"P::Vehicle::f::s", "P::Vehicle::f", "source"},
		{"P::Vehicle::g::r", "P::Vehicle::g", "payload"},
		{"P::Vehicle::m::r", "P::Vehicle::m", "payload"},
	} {
		sym, owner := nestedSym(t, root, tc.feature), nestedSym(t, root, tc.owner)
		want, ok := m.LookupMember(owner, tc.name)
		if !ok || m.ownerOf(want) != owner {
			t.Fatalf("%s::%s is no feature %s implies", tc.owner, tc.name, tc.owner)
		}
		if supers := m.DirectSupertypes(sym); !slices.Contains(supers, want) {
			t.Errorf("%s specializes %s, want the %s of %s", tc.feature, fqnsOf(m, supers), tc.name, tc.owner)
		}
	}
	// A flow stating no payload implies none, so the name still reads the library's.
	bare := nestedSym(t, root, "P::Vehicle::bare::r")
	library := m.libraryTypeByFQN("Flows::Message::payload")
	if supers := m.DirectSupertypes(bare); library == nil || !slices.Contains(supers, library) {
		t.Errorf("bare::r specializes %s, want Flows::Message::payload", fqnsOf(m, supers))
	}
}
