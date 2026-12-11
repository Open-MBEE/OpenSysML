package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestCommittedReservedWordsAreCurrent(t *testing.T) {
	want, err := RenderReservedWords()
	if err != nil {
		t.Fatalf("RenderReservedWords() err = %v", err)
	}
	path := filepath.Join("..", "..", ReservedWordsFile)
	got, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is stale; regenerate it with `make vscode-grammar`", path)
	}
}

func TestReservedWordsAreEachLanguagesOwn(t *testing.T) {
	words := reservedWords()
	for _, word := range source.Keywords() {
		if got, want := slices.Contains(words.SysML, word), source.IsKeywordIn(word, source.KindSysML); got != want {
			t.Errorf("%q listed for SysML = %v, reserved there = %v", word, got, want)
		}
		if got, want := slices.Contains(words.KerML, word), source.IsKeywordIn(word, source.KindKerML); got != want {
			t.Errorf("%q listed for KerML = %v, reserved there = %v", word, got, want)
		}
	}
	if !slices.Contains(words.SysML, "part") || slices.Contains(words.KerML, "part") {
		t.Errorf("part is reserved in SysML alone; listed sysml=%v kerml=%v", slices.Contains(words.SysML, "part"), slices.Contains(words.KerML, "part"))
	}
}
