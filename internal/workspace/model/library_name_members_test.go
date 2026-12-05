package model

import "testing"

// Listing the members of a model package that bears a library package's name reads each of
// the library's names below it, and a repeated request keeps nothing more in the resolver.
func TestMembersOfAModelPackageOfALibraryNameKeepNothingPerRequest(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///model.sysml", []byte(`
		package Other { part def Real; }
		package ScalarValues { public import Other::Real; }
		package Client { }
	`), 1)
	doc := ws.Document("file:///model.sysml")
	if doc == nil || doc.Scope == nil {
		t.Fatal("the document has no scope")
	}
	members := func() int { return len(ws.MembersOnPath(doc.Scope, []string{"ScalarValues"}, false)) }
	kept := func() int {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		resolver, _ := ws.semanticsLocked()
		return resolver.MemoSize()
	}
	offered := members()
	if offered == 0 {
		t.Fatal("ScalarValues has no members to offer")
	}
	warm := kept()
	for range 20 {
		if got := members(); got != offered {
			t.Fatalf("a repeated request offers %d members, the first %d", got, offered)
		}
	}
	if got := kept(); got != warm {
		t.Errorf("20 more requests keep %d more entries in the resolver, want none", got-warm)
	}
}
