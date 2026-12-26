package model_test

import "testing"

// A loop body or branch written as an action is a member another document names, so the record
// of its document keeps it and what it declares.
func TestInterfaceRecordKeepsBodiesWrittenAsActions(t *testing.T) {
	t.Parallel()
	docs := map[string][]byte{
		"decl.sysml": []byte(`package Decl {
	action def A {
		attribute ended;
		action iterate loop action cycle { action test; } until ended;
		action each for x in (1, 2) action fb { action t; }
		action choose if ended action yes { action t; } else action no { action u; }
	}
}
`),
		"use.sysml": []byte(`package Use {
	alias body for Decl::A::iterate::cycle;
	alias member for Decl::A::iterate::cycle::test;
	alias forBody for Decl::A::each::fb::t;
	alias thenBranch for Decl::A::choose::yes::t;
	alias elseBranch for Decl::A::choose::no::u;
	alias wrong for Decl::A::iterate::other;
	action a : Decl::A { first iterate.cycle then choose.no; }
}
`),
	}
	if recorded := recordDifferential(t, docs); recorded != len(docs) {
		t.Fatalf("%d of %d documents recorded, want every one", recorded, len(docs))
	}
}
