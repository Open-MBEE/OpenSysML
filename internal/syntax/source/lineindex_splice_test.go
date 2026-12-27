package source

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestSpliceMatchesARebuiltIndex edits a text at random and holds the spliced
// index to the one built from the edited text.
func TestSpliceMatchesARebuiltIndex(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	pieces := []string{"", "\n", "a", "ab\n", "\n\n", "x\ny\nz", "é\n", "\r", "\r\n", "p\rq", "\r\r", "\n\r"}
	content := []byte("first\nsecond\n\nfourth\rfifth\r\nsixth")
	index := NewLineIndex(content)
	for step := range 2000 {
		start := rng.IntN(len(content) + 1)
		end := start + rng.IntN(len(content)-start+1)
		text := pieces[rng.IntN(len(pieces))]
		content = slices.Concat(content[:start], []byte(text), content[end:])
		index.Splice(content, start, end, len(text))
		if want := NewLineIndex(content); !slices.Equal(index.lineStarts, want.lineStarts) {
			t.Fatalf("step %d: replacing [%d,%d) by %q gives line starts %v, want %v", step, start, end, text, index.lineStarts, want.lineStarts)
		}
		if got := index.PosAt(len(content)); got != NewLineIndex(content).PosAt(len(content)) {
			t.Fatalf("step %d: end position %v", step, got)
		}
	}
}

// Each of `\r\n`, `\r` and `\n` ends a line (KerML 1.1 §8.2.2.1), a `\r\n` only once.
func TestLineIndexCountsEveryLineTerminator(t *testing.T) {
	for _, tc := range []struct {
		content string
		starts  []int
	}{
		{"a\rb\rc", []int{0, 2, 4}},
		{"a\r\nb\nc\rd", []int{0, 3, 5, 7}},
		{"\r\r\n\r", []int{0, 1, 3, 4}},
		{"a\r", []int{0, 2}},
		{"\n\r", []int{0, 1, 2}},
	} {
		index := NewLineIndex([]byte(tc.content))
		if !slices.Equal(index.lineStarts, tc.starts) {
			t.Errorf("NewLineIndex(%q) line starts = %v, want %v", tc.content, index.lineStarts, tc.starts)
		}
	}
	index := NewLineIndex([]byte("package P {\r    part def A;\r}\r"))
	if got, want := index.PosAt(16), (Pos{Line: 2, Col: 5}); got != want {
		t.Errorf("PosAt(16) = %v, want %v", got, want)
	}
	if got := index.OffsetAt(Pos{Line: 3, Col: 1}); got != 28 {
		t.Errorf("OffsetAt(3:1) = %d, want 28", got)
	}
	// A column past a line's terminator is outside the line, not in the next one.
	if got := index.OffsetAt(Pos{Line: 1, Col: 13}); got != -1 {
		t.Errorf("OffsetAt(1:13) = %d, want -1", got)
	}
}
