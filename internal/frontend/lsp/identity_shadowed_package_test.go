package lsp

import (
	"runtime"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// shadowedHead opens a package bound to a project, up to an owner whose member
// hides the library's IdentityMetadata package.
const shadowedHead = "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"p\"; }\n    part def A;\n    part def B {\n"

const shadowedTail = "        package IdentityMetadata { part def Z; }\n    }\n}\n"

func TestIdentityActionAboutWhereIdentityPackageIsHidden(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_shadowed_about.sysml"
	const decl = "        private part hidden : A;\n"
	const src = shadowedHead + decl + shadowedTail
	act := mintAction(t, file, src, cursorAt(t, src, "hidden"))
	id := mintedID(t, act, file)
	got := applyAll(t, src, act, file)
	want := shadowedHead + "        metadata : $::IdentityMetadata::ElementId about hidden { id = \"" + id + "\"; }\n" + decl + shadowedTail
	if got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
	if info := identityAfter(t, file, got, "P::B::hidden"); !info.Declared || info.EffectiveID != id {
		t.Errorf("identity after = %+v, want %s declared", info, id)
	}
}

func TestIdentityActionInlineWhereIdentityPackageIsHidden(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_shadowed_inline.sysml"
	// A constraint body would read the `@$::` spelling as a condition.
	for _, header := range []string{"part hidden : A", "constraint hidden"} {
		t.Run(header, func(t *testing.T) {
			src := shadowedHead + "        " + header + " { }\n" + shadowedTail
			act := mintAction(t, file, src, cursorAt(t, src, "hidden"))
			id := mintedID(t, act, file)
			got := applyAll(t, src, act, file)
			want := shadowedHead + "        " + header + " { metadata $::IdentityMetadata::ElementId { id = \"" + id + "\"; } }\n" + shadowedTail
			if got != want {
				t.Errorf("applied =\n%s\nwant\n%s", got, want)
			}
			if info := identityAfter(t, file, got, "P::B::hidden"); !info.Declared || info.EffectiveID != id {
				t.Errorf("identity after = %+v, want %s declared", info, id)
			}
		})
	}
}

func TestIdentityActionProjectRefWhereIdentityPackageIsHidden(t *testing.T) {
	t.Parallel()
	const file = "/tmp/identity_shadowed_project.sysml"
	const pkg = "package IdentityMetadata { part def Z; }\n"
	for _, tc := range []struct{ name, src, cursor, fqn, want string }{
		{
			"inline", "package P {\n    " + pkg + "}\n", "package P", "P",
			"package P {\n    metadata $::IdentityMetadata::ProjectRef { projectId = \"<projectId>\"; }\n    " + pkg + "}\n",
		},
		{
			"about", "part def X;\n" + pkg, "X;", "X",
			"part def X;\n" + pkg + "metadata : $::IdentityMetadata::ProjectRef about X { projectId = \"<projectId>\"; }\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acts := identityActionsFor(t, file, tc.src, cursorAt(t, tc.src, tc.cursor))
			if len(acts) != 2 {
				t.Fatalf("identity actions = %+v, want binding and minting", acts)
			}
			got := applyAll(t, tc.src, acts[0], file)
			if got != tc.want {
				t.Errorf("applied =\n%s\nwant\n%s", got, tc.want)
			}
			if info := identityAfter(t, file, got, tc.fqn); info.Scope == nil || info.Scope.ProjectID != placeholderProjectID {
				t.Errorf("identity after = %+v, want a project scope", info)
			}
		})
	}
}

// An editor asks for actions at every cursor move, so asking again about an
// unchanged document keeps nothing. Not parallel: it reads the heap's size.
func TestIdentityActionsKeepNothingPerRequest(t *testing.T) {
	const file = "/tmp/identity_requests.sysml"
	const src = "package P {\n    part def A;\n    part hidden : A;\n}\n"
	ws := model.NewWorkspace()
	s := NewServer(ws)
	ws.Open(file, []byte(src), 1)
	doc := ws.Document(file)
	at := source.Span{Offset: strings.Index(src, "hidden")}
	heapAfter := func(requests int) uint64 {
		for range requests {
			if acts, err := s.identityActions(file, doc, at); err != nil || len(acts) != 1 {
				t.Fatalf("identity actions = %+v, %v, want one", acts, err)
			}
		}
		runtime.GC()
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	warm := heapAfter(10)
	const requests, limit = 1000, 256 << 10
	if grown := int64(heapAfter(requests)) - int64(warm); grown > limit {
		t.Errorf("%d more requests keep %d bytes, want at most %d", requests, grown, limit)
	}
	runtime.KeepAlive(s)
}
