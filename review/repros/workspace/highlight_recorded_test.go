//go:build review_repro

package workspace_repro

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// HighlightTokens answers a recorded document without hydrating it, unlike the
// other body readers (ReferencesTo, Views, Render, ApplyEdit). With no tree it
// drops every reference token in the body, so the same document highlights
// differently when loaded and when held as its interface record.
func TestHighlightTokensAgreeOnRecordedDocument(t *testing.T) {
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := []byte("package P { part def A; part def B :> A; part b : A; }\n")
	inputs := []model.Input{{Name: "m.sysml", Content: src, Version: 1}}

	cold := model.NewWorkspace(model.WithRecordCache(cache))
	cold.OpenAll(inputs)
	cold.DiagnosticsAll([]string{"m.sysml"})
	_, want := cold.HighlightTokens("m.sysml")

	warm := model.NewWorkspace(model.WithRecordCache(cache))
	warm.OpenAll(inputs)
	if !warm.Recorded("m.sysml") {
		t.Fatal("m.sysml was not held as its interface record; the fixture proves nothing")
	}
	_, got := warm.HighlightTokens("m.sysml")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded document highlighted %d tokens, loaded document %d token(s):\n got: %v\nwant: %v", len(got), len(want), got, want)
	}
}
