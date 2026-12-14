package symbols

import (
	"slices"
	"strings"
	"testing"
)

// The names a unique lookup chooses among are read off the names sharing the
// key's last segment; they are the ones a scan of every registered name finds,
// in the same order, root-level names and re-exports included.
func TestFQNsEndingInKeyMatchesAScanOfEveryName(t *testing.T) {
	idx := buildIndex(t, map[string]string{
		"a.sysml": `package A { part def Wheel; package Inner { part def Wheel; part def Axle; } }`,
		"b.sysml": `package B { public import A::*; part def Axle; package A { part def Wheel; } }`,
		"c.sysml": `package Wheel { part def Hub; } part def Axle;`,
		// Names whose registered boundaries are not the ones the key's text shows.
		"d.sysml": `package '' { part def Wheel; part def Rim; } package P { part def ':Wheel'; part def ':'; }`,
	})
	scan := func(key string) []string {
		var out []string
		for _, fqn := range idx.FQNs() {
			if fqn == key || strings.HasSuffix(fqn, fqnSeparator+key) {
				out = append(out, fqn)
			}
		}
		return out
	}
	keys := []string{"Wheel", "Axle", "Hub", "A", "B", "Inner", "A::Wheel", "Inner::Wheel", "A::Inner::Axle",
		"B::A::Wheel", "Lib", "Widget", "Lib::Widget", "kg", "Kilogram", "Absent", "A::Absent", "",
		"Rim", "::Rim", "::Wheel", ":Wheel", "P:::Wheel", ":", "P:::", "P"}
	found := 0
	for _, key := range keys {
		want, got := scan(key), idx.fqnsEndingInKey(key)
		if !slices.Equal(got, want) {
			t.Errorf("fqnsEndingInKey(%q) = %v, a scan of every name finds %v", key, got, want)
		}
		found += len(want)
	}
	for key, least := range map[string]int{"Wheel": 6, "Rim": 1, ":Wheel": 1, ":": 1} {
		if got := len(scan(key)); got < least {
			t.Fatalf("the scan found %d names ending in %q, want at least %d: the fixture lost a case", got, key, least)
		}
	}
	if found < len(keys) {
		t.Fatalf("the scan found %d names over %d keys: the fixture exercises too little", found, len(keys))
	}
}
