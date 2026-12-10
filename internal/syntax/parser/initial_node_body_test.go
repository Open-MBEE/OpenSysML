package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// initialNodeBodyOnlyAnnotations is what the diagnostic says of a member a
// one-ended `first` body does not admit.
const initialNodeBodyOnlyAnnotations = "holds only annotations"

func parseInitialNodeBody(t *testing.T, src string) []Diagnostic {
	t.Helper()
	p := New(source.New("first.sysml", []byte(src)))
	if p.ParseFile() == nil {
		t.Fatalf("nil tree for %q", src)
	}
	return p.Diagnostics
}

// A one-ended `first` ends in a RelationshipBody (SysML v2 8.2.2.17.1
// InitialNodeMember), which owns annotations alone (8.2.2.2): each other member
// is reported where it is written. The pinned pilot answers a syntax error.
func TestInitialNodeBodyRejectsNonAnnotations(t *testing.T) {
	const pre = "action def A { attribute x : ScalarValues::Integer := 0; action a; "
	tests := []struct {
		name string
		body string
		at   []string // the source text each diagnostic starts at
	}{
		{"assignment_after_named_action", "first a { assign x := 1; }", []string{"assign x"}},
		{"assignment_after_start", "first start { assign x := 1; }", []string{"assign x"}},
		{"attribute", "first start { attribute local = 1; }", []string{"attribute local"}},
		{"action", "first a { action inner; }", []string{"action inner"}},
		{"prefixed_action", "first a { #M action inner; }", []string{"#M action"}},
		{"each_member", "first a { assign x := 1; doc /* kept */ action inner; }", []string{"assign x", "action inner"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := pre + tt.body + " }"
			var got []string
			for _, d := range parseInitialNodeBody(t, src) {
				if !strings.Contains(d.Message, initialNodeBodyOnlyAnnotations) {
					t.Errorf("unexpected diagnostic: %s", d.Message)
					continue
				}
				got = append(got, src[d.Span.Offset:])
			}
			if len(got) != len(tt.at) {
				t.Fatalf("got %d diagnostics, want %d, for %q", len(got), len(tt.at), src)
			}
			for i, want := range tt.at {
				if !strings.HasPrefix(got[i], want) {
					t.Errorf("diagnostic %d starts at %q, want %q", i, got[i], want)
				}
			}
		})
	}
}

// Every annotating element is admitted, and so is an empty body.
func TestInitialNodeBodyAdmitsAnnotations(t *testing.T) {
	for name, body := range map[string]string{
		"empty":                  "first a { }",
		"documentation":          "first a { doc /* starts here */ }",
		"comment":                "first a { comment /* starts here */ }",
		"comment_about":          "first a { comment c about a /* starts here */ }",
		"textual_representation": `first a { rep language "text" /* starts here */ }`,
		"metadata_at":            "first a { @M; }",
		"metadata_at_body":       "first start { @M { p = 1; } }",
		"metadata_keyword":       "first a { metadata M; }",
		"metadata_named":         "first a { metadata m : M about a; }",
		"several":                "first a { doc /* one */ @M; comment /* two */ }",
	} {
		t.Run(name, func(t *testing.T) {
			src := "action def A { action a; " + body + " }"
			for _, d := range parseInitialNodeBody(t, src) {
				t.Errorf("unexpected diagnostic for %q: %s", src, d.Message)
			}
		})
	}
}

// The body of a two-ended `first a then b { … }` is the succession's UsageBody
// and keeps its members.
func TestTwoEndedFirstBodyKeepsItsMembers(t *testing.T) {
	src := "action def A { attribute x = 0; action a; action b; first a then b { action inner; attribute local = 1; } }"
	for _, d := range parseInitialNodeBody(t, src) {
		t.Errorf("unexpected diagnostic for %q: %s", src, d.Message)
	}
}
