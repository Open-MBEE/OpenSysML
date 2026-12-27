package testgate

import (
	"fmt"
	"os"
	"strings"
)

// Value returns the trimmed require value, or empty for an unset or explicitly disabled gate.
func Value(name string) string {
	value := strings.TrimSpace(os.Getenv(name))
	switch strings.ToLower(value) {
	case "", "0", "false", "no":
		return ""
	default:
		return value
	}
}

func Required(name string) bool { return Value(name) != "" }

// TB is the part of testing.TB a gate that cannot run needs.
type TB interface {
	Helper()
	Name() string
	Fatalf(string, ...any)
	Skip(...any)
}

// Missing fails a required gate or announces why an optional gate could not run and skips it.
func Missing(t TB, requireEnv, reason string) {
	t.Helper()
	announce(t, requireEnv, "SKIPPED - "+reason)
	t.Skip(reason)
}

// Partial is Missing for a gate that still runs over what is present.
func Partial(t TB, requireEnv, reason string) {
	t.Helper()
	announce(t, requireEnv, "IN FULL - "+reason)
}

func announce(t TB, requireEnv, outcome string) {
	t.Helper()
	if value := Value(requireEnv); value != "" {
		_, reason, _ := strings.Cut(outcome, " - ")
		t.Fatalf("%s=%s but %s", requireEnv, value, reason)
	}
	fmt.Fprintf(os.Stderr, "\n!!! GATE NOT RUN: %s %s\n"+
		"!!! Set %s=1 to require this gate.\n\n", t.Name(), outcome, requireEnv)
}
