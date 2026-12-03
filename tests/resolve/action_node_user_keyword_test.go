package resolve_test

import (
	"strings"
	"testing"
)

// A user keyword before an action node names a metadata definition as before any member
// (SysML.xtext ActionNodePrefix): one that names nothing is reported, one that does resolves.
// The pilot (0.63.1) reports each unknown row "Couldn't resolve reference" and accepts each known one.
func TestActionNodeUserKeywordResolves(t *testing.T) {
	const model = "package R { metadata def M; part x; action def A { attribute v = 0; %s } }"
	for _, node := range []string{
		"fork f;", "join j;", "merge m;", "decide d;", "send x;", "assign v := 1;",
		"terminate;", "if true { }", "while true { }", "for i in (1, 2) { }", "loop { }",
	} {
		t.Run(node, func(t *testing.T) {
			wantUnresolved(t, strings.Replace(model, "%s", "#Nope "+node, 1), "Nope")
			wantUnresolved(t, strings.Replace(model, "%s", "#M "+node, 1))
		})
	}
}

// The body a succession's target carries reads a prefixed action node as it reads the bare one:
// the keyword is kept, so one that names nothing is reported. The pilot (0.63.1) agrees on the
// `then action c { }` rows and refuses a body on a referenced target, bare node or prefixed.
func TestActionNodeUserKeywordResolvesInASuccessionBody(t *testing.T) {
	const model = "package R { metadata def M; part x; action def A { attribute v = 0; action a; action b; %s } }"
	for _, body := range []string{"first a; then action c { %s }", "first a then b { %s }", "first a; then b { %s }"} {
		for _, node := range []string{
			"send x;", "assign v := 1;", "terminate;", "if true { }", "while true { }", "for i in (1, 2) { }", "loop { }",
		} {
			t.Run(strings.Replace(body, "%s", node, 1), func(t *testing.T) {
				unknown := strings.Replace(body, "%s", "#Nope "+node, 1)
				wantUnresolved(t, strings.Replace(model, "%s", unknown, 1), "Nope")
				known := strings.Replace(body, "%s", "#M "+node, 1)
				wantUnresolved(t, strings.Replace(model, "%s", known, 1))
			})
		}
	}
}
