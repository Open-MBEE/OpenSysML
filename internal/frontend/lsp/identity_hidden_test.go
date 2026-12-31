package lsp

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
)

// A private or protected member is not named from outside its owner, so its
// about-form annotation is written in the body it resolves in.
func TestIdentityActionAnnotatesHiddenBodilessMembers(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_hidden.sysml"
	const head = "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"p\"; }\n    part def A;\n"
	for _, tc := range []struct {
		name, decl, marker, fqn, want string
	}{
		{
			"private",
			"    part def B {\n        private part hidden : A;\n    }\n", "hidden", "P::B::hidden",
			"    part def B {\n        ABOUT hidden { id = \"ID\"; }\n        private part hidden : A;\n    }\n",
		},
		{
			"protected",
			"    part def B {\n        protected part hidden : A;\n    }\n", "hidden", "P::B::hidden",
			"    part def B {\n        ABOUT hidden { id = \"ID\"; }\n        protected part hidden : A;\n    }\n",
		},
		{
			"one-line owner",
			"    part def B { private part hidden : A; }\n", "hidden", "P::B::hidden",
			"    part def B { ABOUT hidden { id = \"ID\"; } private part hidden : A; }\n",
		},
		{
			"quoted name",
			"    part def B {\n        private part 'the hidden' : A;\n    }\n", "'the hidden'", "P::B::the hidden",
			"    part def B {\n        ABOUT 'the hidden' { id = \"ID\"; }\n        private part 'the hidden' : A;\n    }\n",
		},
		{
			"below a private member",
			"    part def B {\n        private part shell : A {\n            part inner : A;\n        }\n    }\n", "inner", "P::B::shell::inner",
			"    part def B {\n        ABOUT shell::inner { id = \"ID\"; }\n        private part shell : A {\n            part inner : A;\n        }\n    }\n",
		},
		{
			"private below a private member",
			"    part def B {\n        private part shell : A {\n            private part inner : A;\n        }\n    }\n", "inner", "P::B::shell::inner",
			"    part def B {\n        private part shell : A {\n            ABOUT inner { id = \"ID\"; }\n            private part inner : A;\n        }\n    }\n",
		},
		{
			"private action of an action",
			"    action def Go {\n        private action move;\n        first start then move;\n    }\n", "move;", "P::Go::move",
			"    action def Go {\n        ABOUT move { id = \"ID\"; }\n        private action move;\n        first start then move;\n    }\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := head + tc.decl + "}\n"
			act := mintAction(t, file, src, cursorAt(t, src, tc.marker))
			id := mintedID(t, act, file)
			got := applyAll(t, src, act, file)
			want := head + strings.NewReplacer("ABOUT", "metadata : "+identity.ElementIdFQN+" about", "ID", id).Replace(tc.want) + "}\n"
			if got != want {
				t.Errorf("applied =\n%s\nwant\n%s", got, want)
			}
			if info := identityAfter(t, file, got, tc.fqn); !info.Declared || info.EffectiveID != id {
				t.Errorf("identity after = %+v, want %s declared in\n%s", info, id, got)
			}
		})
	}
}

// No qualified name crosses an unnamed owner, so a public member of one is
// annotated in its body too, after which it is no longer offered an id.
func TestIdentityActionAnnotatesBelowUnnamedMember(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_unnamed.sysml"
	const head = "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"p\"; }\n    part def A;\n    part : A {\n"
	const src = head + "        part inner : A;\n    }\n}\n"
	act := mintAction(t, file, src, cursorAt(t, src, "inner"))
	got := applyAll(t, src, act, file)
	about := "        " + identity.ElementIdAbout("inner", mintedID(t, act, file)) + "\n"
	if want := head + about + strings.TrimPrefix(src, head); got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
	if acts := identityActionsFor(t, file, got, cursorAt(t, got, "inner : A")); len(acts) != 0 {
		t.Errorf("actions on the annotated member = %+v, want none", acts)
	}
}

// The binding of an unbound root and the annotation of its private member
// share the root's body.
func TestIdentityActionBindsRootAroundHiddenMember(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_hidden_unscoped.sysml"
	const src = "package P {\n    private part def A;\n}\n"
	act := mintAction(t, file, src, cursorAt(t, src, "A;"))
	id := mintedID(t, act, file)
	got := applyAll(t, src, act, file)
	want := "package P {\n    " + identity.ProjectRefInline(placeholderProjectID) + "\n    " + identity.ElementIdAbout("A", id) + "\n    private part def A;\n}\n"
	if got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
	if info := identityAfter(t, file, got, "P::A"); info.EffectiveID != id || info.Scope == nil {
		t.Errorf("identity after = %+v, want %s in a project scope", info, id)
	}
}

// A root's own visibility hides nothing from its file.
func TestIdentityActionAppendsForHiddenRoot(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_hidden_root.sysml"
	const src = "private part def X;\n"
	act := mintAction(t, file, src, cursorAt(t, src, "X"))
	id := mintedID(t, act, file)
	got := applyAll(t, src, act, file)
	if want := src + identity.ProjectRefAbout("X", placeholderProjectID) + "\n" + identity.ElementIdAbout("X", id) + "\n"; got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
	if info := identityAfter(t, file, got, "X"); info.EffectiveID != id {
		t.Errorf("identity after = %+v, want %s", info, id)
	}
}

// In the owner's body a name two members share means the first, so no
// annotation there reaches the second and none is offered on it.
func TestIdentityActionNotOfferedOnShadowedHiddenMember(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_shadowed.sysml"
	const src = "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"p\"; }\n    part def B {\n        private attribute x; // first\n        private attribute x; // second\n    }\n}\n"
	if acts := identityActionsFor(t, file, src, cursorAt(t, src, "x; // second")); len(acts) != 0 {
		t.Errorf("actions on the second x = %+v, want none", acts)
	}
	act := mintAction(t, file, src, cursorAt(t, src, "x; // first"))
	if got := applyAll(t, src, act, file); !strings.Contains(got, "about x {") {
		t.Errorf("applied =\n%s\nwant x annotated in its owner's body", got)
	}
}
