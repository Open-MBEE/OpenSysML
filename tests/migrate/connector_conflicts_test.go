package migrate_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

func TestConnectorEndpointConflicts(t *testing.T) {
	template, err := os.ReadFile("testdata/connector-conflicts/connector.xmi")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, part, path, receiver string
		verdict                    migrate.Verdict
		conflict                   bool
	}{
		{"same-original", "_a", "_a", "original.input", migrate.Mapped, false},
		{"conflict-original", "_b", "_a", "original.input", migrate.Approximated, true},
		{"conflict-alternate", "_a", "_b", "alternate.input", migrate.Approximated, true},
		{"same-alternate", "_b", "_b", "alternate.input", migrate.Mapped, false},
		{"unresolved-part", "_missing", "_b", "alternate.input", migrate.Mapped, false},
		{"unresolved-path", "_a", "_missing", "", migrate.Unmapped, false},
		{"nested-path", "_a", "_box _inner", "box.inner.input", migrate.Mapped, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.NewReplacer("PART", tc.part, "PATH", tc.path).Replace(string(template))
			r, err := migrate.Migrate("connector.xmi", []byte(input))
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, "testdata/connector-conflicts/"+tc.name+".golden.sysml", r.Notation)
			entries := entriesFor(r, "_connector")
			if len(entries) != 1 {
				t.Fatalf("connector entries = %v", entries)
			}
			entry := entries[0]
			if entry.Verdict != tc.verdict {
				t.Errorf("verdict = %s, want %s: %s", entry.Verdict, tc.verdict, entry.Note)
			}
			if got := strings.Contains(entry.Note, "conflicting connector end"); got != tc.conflict {
				t.Errorf("conflict = %v, note = %s", got, entry.Note)
			}
			if tc.conflict {
				for _, want := range []string{"_target", "partWithPort " + tc.part, "propertyPath " + tc.path, "emitted path " + tc.receiver} {
					if !strings.Contains(entry.Note, want) {
						t.Errorf("note lacks %q: %s", want, entry.Note)
					}
				}
			}
			if tc.receiver != "" {
				wantLine(t, r.Notation, "connection wire connect original.input to "+tc.receiver+";")
			}
		})
	}
}

func TestIDLessConnectorConflictAttribution(t *testing.T) {
	data, err := os.ReadFile("testdata/connector-conflicts/connector.xmi")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReplacer("PART", "_b", "PATH", "_a", ` xmi:id="_connector"`, "").Replace(string(data))
	start := strings.Index(input, "   <ownedConnector")
	end := strings.Index(input[start:], "</ownedConnector>") + start + len("</ownedConnector>")
	first := strings.NewReplacer(`name="wire"`, `name="consistent"`, `_source`, `_first_source`, `_target`, `_first_target`, `partWithPort="_b"`, `partWithPort="_a"`).Replace(input[start:end])
	input = input[:start] + first + "\n" + input[start:]
	result, err := migrate.Migrate("connectors.xmi", []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, entry := range result.Report.Entries {
		if entry.ID != "" {
			continue
		}
		if strings.HasSuffix(entry.Name, "consistent") || strings.HasSuffix(entry.Name, "wire") {
			found++
			conflict := strings.HasSuffix(entry.Name, "wire")
			if strings.Contains(entry.Note, "conflicting connector end") != conflict {
				t.Errorf("wrong attribution: %+v", entry)
			}
			if !conflict && entry.Verdict != migrate.Mapped {
				t.Errorf("consistent connector verdict: %+v", entry)
			}
			if conflict && entry.Verdict != migrate.Approximated {
				t.Errorf("verdict: %+v", entry)
			}
		}
	}
	if found != 2 {
		t.Fatalf("found %d connector entries", found)
	}
}
