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

// Missing fails a required gate or announces why an optional gate could not run.
func Missing(t interface {
	Helper()
	Name() string
	Fatalf(string, ...any)
	Skip(...any)
}, requireEnv, reason string) {
	t.Helper()
	if value := Value(requireEnv); value != "" {
		t.Fatalf("%s=%s but %s", requireEnv, value, reason)
	}
	fmt.Fprintf(os.Stderr, "\n!!! GATE NOT RUN: %s SKIPPED - %s\n"+
		"!!! Set %s=1 to require this gate.\n\n", t.Name(), reason, requireEnv)
	t.Skip(reason)
}
