package repl

import (
	"strings"
	"testing"
)

// A name that resolves nowhere is reported as it was written: `P::'a::bb'` is a
// name under P, not the path `P::a::bb`.
func TestAMissedQuotedNameIsNotReportedAsThePath(t *testing.T) {
	s := NewSession()
	s.Submit("package P { part def 'a::b' { attribute m = 1; } package a { part def b; } }")
	for typed, want := range map[string]string{
		"P::'a::bb'":    "unresolved reference: P::'a::bb'",
		"P::a::bb":      "unresolved reference: P::a::bb",
		"P::'a::b'::q":  "unresolved reference: P::'a::b'::q",
		"P::a::b::m":    "unresolved reference: P::a::b::m",
		"'P::a'::b":     "unresolved reference: 'P::a'::b",
		"P::'a::b'::mm": "unresolved reference: P::'a::b'::mm",
		"'P::a'":        "unresolved reference: 'P::a'",
	} {
		out, _, err := s.RunMeta("%print " + typed)
		text := strings.Join(out, "\n")
		if err != nil {
			text += err.Error()
		}
		if !strings.Contains(text, want) || strings.Contains(text, want+"'") || strings.Contains(text, want+":") {
			t.Errorf("%%print %s = %q, want %q", typed, text, want)
		}
	}
}

// A signal matched by name alone is one name: the path `a::b`, resolving nowhere
// from the prompt, is not the signal named `'a::b'`.
func TestSendDoesNotMatchAPathAgainstAQuotedSignalName(t *testing.T) {
	s := NewSession()
	s.Submit(`package S {
    part def M {
        attribute hits : ScalarValues::Integer := 0;
        state def Beh {
            entry; then idle;
            state idle;
            transition first idle accept 'a::b' do assign hits := hits + 1 then idle;
        }
        exhibit state beh : Beh;
    }
    part m : M;
}`)
	run(t, s, "%instantiate S::m")
	run(t, s, "%state S::m")
	out, _, err := s.RunMeta("%send a::b")
	text := strings.Join(out, "\n")
	if err != nil {
		text += err.Error()
	}
	if !strings.Contains(text, "unresolved reference: a::b") {
		t.Errorf("%%send a::b = %q, want the path unresolved", text)
	}
	wants(t, run(t, s, "%send 'a::b'"), "✓ Sent a::b", "matched by name alone")
}

// A bare name is offered the qualified names of declarations named so: `widget`
// is not the end of the name `'a::widget'`.
func TestABareNameIsNotOfferedTheEndOfAQuotedName(t *testing.T) {
	s := NewSession()
	s.Submit("package P { part def 'a::widget'; package q { part def gadget; } }")
	for typed, want := range map[string]string{
		"widget": "unresolved reference: widget",
		"gadgex": "unresolved reference: gadgex — did you mean gadget?",
	} {
		out, _, err := s.RunMeta("%print " + typed)
		text := strings.Join(out, "\n")
		if err != nil {
			text += err.Error()
		}
		if !strings.Contains(text, want) || strings.Contains(text, "a::widget") {
			t.Errorf("%%print %s = %q, want %q", typed, text, want)
		}
	}
}

// A sent signal is reported as the notation names it: the signal `'a::b'` is
// not printed as the path `a::b`.
func TestASentQuotedSignalIsReportedQuoted(t *testing.T) {
	s := NewSession()
	s.Submit(`package S {
    item def 'a::b';
    package a { item def b; }
    part def M {
        state def Beh {
            entry; then idle;
            state idle;
            transition first idle accept 'a::b' then quoted;
            transition first idle accept a::b then nested;
            state quoted;
            state nested;
        }
        exhibit state beh : Beh;
    }
    part m : M;
    part n : M;
}`)
	run(t, s, "%instantiate S::m")
	run(t, s, "%state S::m")
	wants(t, run(t, s, "%send S::'a::b'"), "✓ Sent 'a::b' to", "idle -> quoted")
	run(t, s, "%instantiate S::n")
	run(t, s, "%state S::n")
	wants(t, run(t, s, "%send S::a::b"), "✓ Sent b to", "idle -> nested")
}
