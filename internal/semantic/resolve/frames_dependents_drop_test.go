package resolve

import "testing"

// A long-lived workspace sees many documents come and go: the reverse
// dependency table must not keep an entry for one nothing depends on any more.
func TestDroppedFrameLeavesNoEmptyDependentsEntry(t *testing.T) {
	w := newTrackedIndex(t, map[string]string{
		"lib.sysml":  "package Lib { part def Base; }",
		"user.sysml": "package User { part def Derived :> Lib::Base; }",
	})
	w.analyzeAll()
	if _, ok := w.r.dependents["lib.sysml"]; !ok {
		t.Fatal("lib.sysml has no dependents entry, want user.sysml recorded")
	}
	w.put("user.sysml", "package User { part def Alone; }")
	if back, ok := w.r.dependents["lib.sysml"]; ok {
		t.Fatalf("dependents still holds lib.sysml (%v) after its only dependent was dropped", back)
	}
	w.analyzeAll()
	w.put("user.sysml", "package User { part def Derived :> Lib::Base; }")
	w.analyzeAll()
	if got := w.r.Dependents("lib.sysml"); len(got) != 1 || got[0] != "user.sysml" {
		t.Fatalf("dependents of lib.sysml = %v, want [user.sysml] once it is read again", got)
	}
}
