package grpc

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const symbolEndsModel = `package Ends {
	attribute def Sig;
	port def P;
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Module { part tank : Tank; part engine : Engine; }
	action def Steps {
		action a1;
		action a2;
		first a1 then a2;
	}
	action def Chain {
		action b1;
		then action b2;
	}
	action def Dotted {
		action d1;
		action d2 { action inner; }
		first d1 then d2.inner;
	}
	state def Machine {
		state s1;
		state s2;
		transition t first s1 accept Sig then s2;
	}
	interface def I { end port i1 : P; end port i2 : P; }
	part def Sys {
		part d1;
		part d2;
		port p1 : P;
		port p2 : P;
		part tank : Tank;
		part engine : Engine;
		part m : Module;
		connection k { end f1 ::> d1; end f2 ::> d2; }
		interface j : I { end :>> i1 ::> p1; end :>> i2 ::> p2; }
		connect d1 to d2;
		flow f of Fuel from tank.fuelOut to m.engine.fuelIn;
		message msg of Sig from tank to engine;
	}
}`

// endFacts spells the children of the symbol id that are end features: name, kind and each reference
// as declared->target, in order.
func endFacts(t *testing.T, srv *Service, hash, id string) []string {
	t.Helper()
	var out []string
	for _, child := range getSymbol(t, srv, hash, id).ChildIds {
		end := getSymbol(t, srv, hash, child)
		if end.Id != child {
			t.Errorf("GetSymbol(%s) answers %s", child, end.Id)
		}
		if end.Metadata["end"] != "true" {
			continue
		}
		var refs []string
		for _, sp := range end.Specializations {
			if sp.Kind == "references" {
				refs = append(refs, sp.Declared+"->"+sp.TargetId)
			}
		}
		out = append(out, fmt.Sprintf("%s %s %s", end.Name, end.Kind, strings.Join(refs, ",")))
	}
	return out
}

// unnamedChild is the id of the one unnamed child of id whose kind is kind.
func unnamedChild(t *testing.T, srv *Service, hash, id, kind string) string {
	t.Helper()
	var found []string
	for _, child := range getSymbol(t, srv, hash, id).ChildIds {
		if sym := getSymbol(t, srv, hash, child); sym.Name == "" && sym.Kind == kind {
			found = append(found, child)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s lists %d unnamed %s children, want 1: %v", id, len(found), kind, found)
	}
	return found[0]
}

func wantEnds(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: ends = %q, want %q", what, got, want)
	}
}

// A succession written without the `succession` keyword lists the two ends it owns, each referencing
// the feature it relates; a source the notation leaves to the member before it is declared by no text.
func TestSuccessionListsItsEndsAndWhatTheyReference(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, symbolEndsModel)
	wantEnds(t, "first a1 then a2", endFacts(t, srv, hash, unnamedChild(t, srv, hash, "Ends::Steps", "successionAsUsage")),
		"earlierOccurrence connectorEnd a1->Ends::Steps::a1", "laterOccurrence connectorEnd a2->Ends::Steps::a2")
	wantEnds(t, "then action b2", endFacts(t, srv, hash, unnamedChild(t, srv, hash, "Ends::Chain", "successionAsUsage")),
		"earlierOccurrence connectorEnd ->Ends::Chain::b1", "laterOccurrence connectorEnd ->Ends::Chain::b2")
	wantEnds(t, "first d1 then d2.inner", endFacts(t, srv, hash, unnamedChild(t, srv, hash, "Ends::Dotted", "successionAsUsage")),
		"earlierOccurrence connectorEnd d1->Ends::Dotted::d1",
		"laterOccurrence connectorEnd d2.inner->Ends::Dotted::d2,d2.inner->Ends::Dotted::d2::inner")
}

// A transition lists the members it owns without declaring them, its succession among them, whose
// source end references the transition's source (checkTransitionUsageSuccessionSourceSpecialization).
func TestTransitionListsItsSuccessionAndEnds(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, symbolEndsModel)
	succession := unnamedChild(t, srv, hash, "Ends::Machine::t", "successionAsUsage")
	wantEnds(t, "transition t", endFacts(t, srv, hash, succession),
		"earlierOccurrence connectorEnd ->Ends::Machine::s1", "laterOccurrence connectorEnd s2->Ends::Machine::s2")
	accept := unnamedChild(t, srv, hash, "Ends::Machine::t", "actionUsage")
	payload := getSymbol(t, srv, hash, getSymbol(t, srv, hash, accept).ChildIds[0])
	if len(payload.Specializations) != 1 || payload.Specializations[0].TargetId != "Ends::Sig" {
		t.Errorf("trigger payload specializations = %v, want its typing by Ends::Sig", payload.Specializations)
	}
}

// A flow's end references what precedes the feature that flows (FlowEndSubsetting), one entry per
// chaining feature; an end declared in a connector's body keeps its kind and is marked an end.
func TestConnectorEndsAreMarkedAndReferenced(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, symbolEndsModel)
	wantEnds(t, "flow f", endFacts(t, srv, hash, "Ends::Sys::f"),
		"source connectorEnd tank->Ends::Sys::tank",
		"target connectorEnd m.engine->Ends::Sys::m,m.engine->Ends::Module::engine")
	wantEnds(t, "connection k", endFacts(t, srv, hash, "Ends::Sys::k"),
		"f1 referenceUsage d1->Ends::Sys::d1", "f2 referenceUsage d2->Ends::Sys::d2")
	wantEnds(t, "interface j", endFacts(t, srv, hash, "Ends::Sys::j"),
		"i1 portUsage p1->Ends::Sys::p1", "i2 portUsage p2->Ends::Sys::p2")
	wantEnds(t, "connect d1 to d2", endFacts(t, srv, hash, unnamedChild(t, srv, hash, "Ends::Sys", "connectionUsage")),
		"source connectorEnd d1->Ends::Sys::d1", "target connectorEnd d2->Ends::Sys::d2")
	wantEnds(t, "interface def I", endFacts(t, srv, hash, "Ends::I"), "i1 portUsage ", "i2 portUsage ")
	// A message's `from` and `to` are event parameters (MessageEventMember), not ends.
	wantEnds(t, "message msg", endFacts(t, srv, hash, "Ends::Sys::msg"))
}

const pseudostateEndsModel = `package Pseudo {
	state def Router {
		entry; then ready;
		state ready;
		#junction state route;
		state high;
		transition first ready then route;
		transition first route then high;
	}
}`

// Reading an end of a transition's succession leaves the state it references typed as it is read first.
func TestReadingATransitionEndKeepsTheTypeOfWhatItReferences(t *testing.T) {
	t.Parallel()
	fresh := mustNewService(t, 10)
	freshHash := mustParse(t, fresh, pseudostateEndsModel)
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, pseudostateEndsModel)
	ends, typed := 0, false
	for _, transition := range []string{"Pseudo::Router::@5", "Pseudo::Router::@6"} {
		succession := unnamedChild(t, srv, hash, transition, "successionAsUsage")
		for _, end := range getSymbol(t, srv, hash, succession).ChildIds {
			for _, sp := range getSymbol(t, srv, hash, end).Specializations {
				if sp.Kind != "references" {
					continue
				}
				ends++
				want := typeIDs(getSymbol(t, fresh, freshHash, sp.TargetId).TypeInfo)
				typed = typed || want != ""
				if got := typeIDs(getSymbol(t, srv, hash, sp.TargetId).TypeInfo); got != want {
					t.Errorf("after GetSymbol(%s), types of %s = %q, want %q", end, sp.TargetId, got, want)
				}
			}
		}
	}
	if ends != 4 || !typed {
		t.Errorf("read %d referencing transition ends (one typed: %v), want 4 with a typed state among them", ends, typed)
	}
}

// A flow or message stating its payload owns that payload feature beside its ends, so it is a child
// under an id GetSymbol resolves back to it, named by the payload it redefines and listed where it is
// declared, ahead of the ends (SysML v2 §8.4.12.2).
func TestFlowListsItsPayloadAmongItsChildren(t *testing.T) {
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, symbolEndsModel)
	for id, want := range map[string][]string{
		"Ends::Sys::f":   {"payload", "source", "target"},
		"Ends::Sys::msg": {"payload", "sourceEvent", "targetEvent"},
	} {
		var names []string
		for _, child := range getSymbol(t, srv, hash, id).ChildIds {
			sym := getSymbol(t, srv, hash, child)
			if sym.Id != child {
				t.Errorf("GetSymbol(%s) answers %s", child, sym.Id)
			}
			names = append(names, sym.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s children = %q, want %q", id, names, want)
		}
	}
}
