package migrate_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

func TestStrictMetadataLossReporting(t *testing.T) {
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := os.ReadFile("testdata/strict-metadata/notation-sha256.json")
	if err != nil {
		t.Fatal(err)
	}
	var hashes map[string]string
	if err := json.Unmarshal(recorded, &hashes); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		opts migrate.Options
	}{
		{"default", migrate.Options{}},
		{"portable", migrate.Options{Portable: true}},
		{"strict", migrate.Options{Strict: true}},
		{"strict-portable", migrate.Options{Strict: true, Portable: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := migrate.MigrateOptions("vehicle.xmi", data, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			formatted, err := convert.Convert("vehicle.sysml", r.Notation, convert.FormatSysML, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256(formatted)); got != hashes[tc.name] {
				t.Errorf("notation differs from pre-change baseline: got %s, want %s", got, hashes[tc.name])
			}
			for _, check := range []struct {
				id    string
				notes []string
			}{
				{"_dep_trace", []string{"structured AppliedStereotype metadata for «Trace»", "stereotype annotation omitted entirely"}},
				{"_blk_engine", []string{"structured AppliedStereotype metadata for «Critical»", "stereotype name retained as comment text", "tag text retained in comment: level = high", "profile URI omitted: http://example.com/profiles/Safety"}},
			} {
				entries := entriesFor(r, check.id)
				if len(entries) != 1 {
					t.Fatalf("%s entries = %v", check.id, entries)
				}
				if tc.opts.Strict {
					if entries[0].Verdict != migrate.Approximated {
						t.Errorf("%s verdict = %s", check.id, entries[0].Verdict)
					}
					for _, want := range check.notes {
						if !strings.Contains(entries[0].Note, want) {
							t.Errorf("%s note lacks %q: %s", check.id, want, entries[0].Note)
						}
					}
				} else if strings.Contains(entries[0].Note, "strict mode") {
					t.Errorf("unexpected loss finding: %s", entries[0].Note)
				}
			}
			wantLine(t, r.Notation, "dependency 'Speed Requirement traces Engine' from 'Speed Requirement' to 'Vehicle Design'::Engine"+map[bool]string{true: ";", false: " {"}[tc.opts.Strict])
			if tc.opts.Strict {
				wantLine(t, r.Notation, "// applied stereotype «Critical»: level = high")
			} else {
				wantLine(t, r.Notation, "stereotype = \"Critical\";")
				wantLine(t, r.Notation, "profile = \"http://example.com/profiles/Safety\";")
			}
		})
	}
}

func TestStrictSimulationConfigMetadataLoss(t *testing.T) {
	r := migrateDocumentOptions(t, runConfigurations, `
 <sysml:Block xmi:id="_s1" base_Class="_chooser"/>
 <sysml:Block xmi:id="_s2" base_Class="_sure"/>
 <sysml:Block xmi:id="_s3" base_Class="_other"/>
 <SimulationProfile:SimulationConfig `+simulationProfile+` xmi:id="_c0" base_Class="_g0"
 executionTarget="_o0" durationSimulationMode="fastest"/>`, migrate.Options{Strict: true})
	entries := entriesFor(r, "_g0")
	if len(entries) != 1 {
		t.Fatalf("configuration entries = %v", entries)
	}
	for _, want := range []string{"structured AppliedStereotype metadata for «SimulationConfig»", "tag text retained in comment: durationSimulationMode = fastest"} {
		if !strings.Contains(entries[0].Note, want) {
			t.Errorf("note lacks %q: %s", want, entries[0].Note)
		}
	}
	wantLine(t, r.Notation, "// applied stereotype «SimulationConfig»: durationSimulationMode = fastest")
}

func TestStrictCallCommentHasConsistentFinding(t *testing.T) {
	result := migrateDocumentOptions(t, `<packagedElement xmi:type="uml:Class" xmi:id="_a" name="Controller"/><packagedElement xmi:type="uml:Class" xmi:id="_b" name="Engine"/><packagedElement xmi:type="uml:Usage" xmi:id="_call" client="_a" supplier="_b"/>`, `<standard:Call xmlns:standard="http://www.omg.org/spec/UML/20161101/StandardProfile" xmi:id="_s" base_Usage="_call"/>`, migrate.Options{Strict: true})
	wantLine(t, result.Notation, "// applied stereotype «Call»")
	entries := entriesFor(result, "_call")
	if len(entries) != 1 {
		t.Fatalf("entries: %v", entries)
	}
	if !strings.Contains(entries[0].Note, "stereotype name retained as comment text") || strings.Contains(entries[0].Note, "omitted entirely") {
		t.Fatalf("contradictory finding: %s", entries[0].Note)
	}
}

func TestStrictForeignNameDoesNotMaskInheritedKindLoss(t *testing.T) {
	data, err := os.ReadFile("testdata/xmi/profile_inheritance.xmi")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Replace(string(data), "</xmi:XMI>", `<Vendor:Trace xmlns:Vendor="https://example.com/vendor" xmi:id="_vendor_trace" base_Abstraction="_trace"/></xmi:XMI>`, 1)
	result, err := migrate.MigrateOptions("collision.xmi", []byte(input), migrate.Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFor(result, "_trace")
	if len(entries) != 1 {
		t.Fatalf("entries: %v", entries)
	}
	for _, want := range []string{"stereotype name retained as comment text", "profile URI omitted: https://example.com/vendor", "stereotype annotation omitted entirely", "omitted annotation represents the standard dependency kind «Trace»"} {
		if !strings.Contains(entries[0].Note, want) {
			t.Errorf("missing %q: %s", want, entries[0].Note)
		}
	}
	wantLine(t, result.Notation, "// applied stereotype «Trace»")
}
