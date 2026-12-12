package semantics

import "testing"

// The same mutual subsetting, written by a library document and by a model. The library's is the
// specification's own (thisThing and sameThing of Links::SelfLink subset each other, KerML
// 9.2.3.1) and Feature::type reads through it; the model's still leaves Feature::type of the
// features on it, and of what subsets them, unanswered.
func TestModelSpecializationCycleStillRefusesFeatureTypes(t *testing.T) {
	const cycle = `part def P;
part a : P subsets b;
part b : P subsets a;
part x : P subsets a;
part c : P;`
	m, lib, user := buildOverlayModel(t, "package Lib {"+cycle+"}", "package User {"+cycle+"}")
	libraryScope := sym(t, lib, "Lib").Scope
	userScope := sym(t, user, "User").Scope

	for _, name := range []string{"a", "b"} {
		if feature := sym(t, userScope, name); !m.HasModelSpecializationCycle(feature) {
			t.Errorf("HasModelSpecializationCycle(User::%s) = false on a cycle the model wrote", name)
		}
		feature := sym(t, libraryScope, name)
		if !m.HasSpecializationCycle(feature) {
			t.Errorf("HasSpecializationCycle(Lib::%s) = false, want the library's cycle", name)
		}
		if m.HasModelSpecializationCycle(feature) {
			t.Errorf("HasModelSpecializationCycle(Lib::%s) = true on a cycle a library declares", name)
		}
	}
	for _, name := range []string{"a", "b", "x"} {
		feature := sym(t, userScope, name)
		if m.FeatureTypeInputsComplete(feature) {
			t.Errorf("FeatureTypeInputsComplete(User::%s) = true through a cycle the model wrote", name)
		}
		if types, ok := m.ReflectiveFeatureTypes(feature); ok {
			t.Errorf("ReflectiveFeatureTypes(User::%s) = %v through a cycle the model wrote", name, types)
		}
		feature = sym(t, libraryScope, name)
		if types, ok := m.ReflectiveFeatureTypes(feature); !ok || len(types) != 1 || types[0] != sym(t, libraryScope, "P") {
			t.Errorf("ReflectiveFeatureTypes(Lib::%s) = %v, %v, want Lib::P", name, types, ok)
		}
	}
	outside := sym(t, userScope, "c")
	if m.HasModelSpecializationCycle(outside) {
		t.Error("HasModelSpecializationCycle(User::c) = true outside the cycle")
	}
	if types, ok := m.ReflectiveFeatureTypes(outside); !ok || len(types) != 1 || types[0] != sym(t, userScope, "P") {
		t.Errorf("ReflectiveFeatureTypes(User::c) = %v, %v, want User::P", types, ok)
	}
}
