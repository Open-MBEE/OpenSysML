package hygiene

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A command's default.pgo sits in its own directory because that is the only
// place `go build` and `go install` find one unasked, so the one merged profile
// is committed once per command. The copies are the profile scripts/pgo-profile.sh
// wrote: each command it names has one, no other command does, and all are the same bytes.
func TestCommandPGOProfilesAreOneProfile(t *testing.T) {
	script, err := os.ReadFile("../../scripts/pgo-profile.sh")
	if err != nil {
		t.Fatal(err)
	}
	loop := regexp.MustCompile(`(?m)^for dir in (.+); do$`).FindSubmatch(script)
	if loop == nil {
		t.Fatal("scripts/pgo-profile.sh no longer names the commands it copies the profile into")
	}
	var want []string
	for _, dir := range strings.Fields(string(loop[1])) {
		want = append(want, filepath.Join("../..", dir, "default.pgo"))
	}
	got, err := filepath.Glob("../../cmd/*/default.pgo")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("committed profiles %v, scripts/pgo-profile.sh writes %v", got, want)
	}
	if len(got) == 0 {
		t.Fatal("no command has a default.pgo")
	}
	first, err := os.ReadFile(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 {
		t.Fatalf("%s is empty", got[0])
	}
	for _, path := range got[1:] {
		other, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, other) {
			t.Errorf("%s differs from %s: regenerate them together with `make pgo-profile`", path, got[0])
		}
	}
}
