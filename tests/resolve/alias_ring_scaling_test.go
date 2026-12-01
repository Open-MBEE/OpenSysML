package resolve_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What is known of an alias answers for the chain behind it, so a ring is not
// walked again from each of its aliases: its cost stays linear in its length.
func TestAliasRingResolvesInLinearTime(t *testing.T) {
	const ring = 4096
	var src strings.Builder
	src.WriteString("package R { package X { part def EX; } }\npackage P {\n\tprivate import R::X;\n")
	for i := range ring {
		fmt.Fprintf(&src, "\tprivate alias A%d for A%d;\n", i, (i+1)%ring)
	}
	src.WriteString("\tpublic import A0::*;\n\tpart p : EX;\n}")
	done := make(chan []string, 1)
	go func() {
		r, _, _ := resolvedDoc(t, src.String())
		var messages []string
		for _, d := range r.Diagnostics {
			messages = append(messages, d.Message)
		}
		done <- messages
	}()
	select {
	case messages := <-done:
		if len(messages) != 1 || !strings.Contains(messages[0], "unresolved reference: EX") {
			t.Fatalf("diagnostics = %q, want only EX unresolved: the ring names no namespace", messages)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("a ring of %d aliases was not resolved in 10s", ring)
	}
}
