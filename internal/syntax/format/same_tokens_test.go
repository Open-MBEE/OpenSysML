package format

import "testing"

// The safety net accepts only a rewrite of whitespace and of line endings outside literals.
func TestSameTokens(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after string
		want          bool
	}{
		{"whitespace only", "part  def A ;", "part def A;", true},
		{"line ending of a block comment", "/* a\r\nb */ part x;", "/* a\nb */ part x;", true},
		{"line comment gains its terminator", "part x; // n", "part x; // n\n", true},
		{"line comment terminator changes", "// n\r\npart x;", "// n\npart x;", true},
		{"line ending inside a string", "attribute a = \"one\r\ntwo\";", "attribute a = \"one\ntwo\";", false},
		{"line ending inside an unrestricted name", "part def 'x\r\ny';", "part def 'x\ny';", false},
		{"comment text changes", "/* a\r\nb */", "/* a\nc */", false},
		{"token text changes", "part def A;", "part def B;", false},
		{"token kind changes", "part def A;", "part def 'A';", false},
		{"token dropped", "part def A;", "part def A", false},
		{"token added", "part def A", "part def A;", false},
		{"tokens joined", "a - b", "a-b", true},
		{"tokens merged", "a . . b", "a .. b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := []byte(tc.before), []byte(tc.after)
			got := sameTokens(before, tokenize("t.sysml", before), after, tokenize("t.sysml", after))
			if got != tc.want {
				t.Errorf("sameTokens(%q, %q) = %v, want %v", tc.before, tc.after, got, tc.want)
			}
		})
	}
}
