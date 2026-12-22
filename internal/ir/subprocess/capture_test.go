package subprocess

import (
	"io"
	"testing"
)

func TestTail(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  int
		chunks []string
		want   string
		over   bool
	}{
		{"empty", 5, nil, "", false},
		{"zero limit", 0, []string{"abc"}, "", true},
		{"no overflow", 5, []string{"ab", "cde"}, "abcde", false},
		{"overflow within a chunk", 5, []string{"ab", "cdef"}, "bcdef", true},
		{"chunk larger than limit", 5, []string{"ab", "cdefghi", "j"}, "fghij", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewTail(tc.limit)
			for _, chunk := range tc.chunks {
				if n, err := io.WriteString(b, chunk); n != len(chunk) || err != nil {
					t.Fatalf("write %q: %d, %v", chunk, n, err)
				}
			}
			if b.String() != tc.want || b.Over() != tc.over {
				t.Fatalf("got %q (overflow %t), want %q (overflow %t)", b.String(), b.Over(), tc.want, tc.over)
			}
		})
	}
}
