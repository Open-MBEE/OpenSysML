package model

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

var (
	memberChainBase = []byte("package Lib { classifier A { feature f { feature g; } member feature h chains f.g; } }")
	memberChainUser = []byte("package Use { classifier B { feature viaChain = Lib::A::h; } }")
)

// A member chain held as a record is featured through its first chaining feature exactly as one
// loaded: a reference to it from an unrelated type is reported either way.
func TestMemberChainFeaturingTypeReadsARecordedChain(t *testing.T) {
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inputs := []Input{
		{Name: "base.kerml", Content: memberChainBase, Version: 1},
		{Name: "user.kerml", Content: memberChainUser, Version: 1},
	}
	cold := NewWorkspace(WithRecordCache(cache))
	cold.OpenAll(inputs)
	all := cold.DiagnosticsAll([]string{"base.kerml", "user.kerml"})
	want := messagesOf(all[1])
	if len(want) != 1 {
		t.Fatalf("loaded user.kerml reports %v, want the one reference to Lib::A::h", want)
	}

	ws := NewWorkspace(WithRecordCache(cache))
	ws.OpenAll(inputs)
	if !ws.Recorded("base.kerml") {
		t.Fatal("base.kerml is not recorded from a warm cache")
	}
	ws.Update("user.kerml", append(append([]byte{}, memberChainUser...), " // edited"...), 2)
	if !ws.Recorded("base.kerml") {
		t.Fatal("editing user.kerml hydrated base.kerml, so the recorded path is not exercised")
	}
	if got := messagesOf(ws.Diagnostics("user.kerml")); !reflect.DeepEqual(got, want) {
		t.Fatalf("user.kerml over recorded base.kerml reports %v, loaded %v", got, want)
	}
}
