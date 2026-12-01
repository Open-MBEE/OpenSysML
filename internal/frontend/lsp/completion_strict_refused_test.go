package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The label each cursor document is named for is not offered: strict conformance refuses the redefinition,
// by design where the pilot's recorded verdict accepts it. The four messages are refused at their header too.
func TestCompletionOffersNoRedefinitionStrictValidationRefuses(t *testing.T) {
	const dir = "testdata/strict_refused_redefinitions"
	files, err := filepath.Glob(filepath.Join(dir, "*.cursor.txt"))
	if err != nil || len(files) != 14 {
		t.Fatalf("%d cursor documents (%v), want 14", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".cursor.txt")
		t.Run(name, func(t *testing.T) {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			pilot, err := os.ReadFile(filepath.Join(dir, name+".pilot.txt"))
			if err != nil {
				t.Fatal(err)
			}
			before, after, ok := strings.Cut(string(content), "|")
			if !ok {
				t.Fatal("no cursor")
			}
			label := name[strings.LastIndex(name, "-")+1:]
			labels := completionAt(t, before+after, before)
			if len(labels) == 0 {
				t.Fatal("nothing is offered")
			}
			if _, offered := labels[label]; offered {
				t.Errorf("%s is offered", label)
			}
			errs := strings.Join(strictErrors(before+label+after), "; ")
			if !strings.Contains(errs, "redefinition-resolves-to-nothing: member "+label+" ") {
				t.Errorf("strict conformance reports %q, want the redefinition refused", errs)
			}
			message := strings.Contains(name, "-message-")
			if refused := strings.Contains(string(pilot), ": error: Cannot have more than two ends"); refused != message ||
				!message && !strings.Contains(string(pilot), "exit=0") {
				t.Errorf("the pilot's verdict is not the one expected of the form:\n%s", pilot)
			}
			if header := strings.Contains(errs, "connector-ends: f has 4 ends"); header != message {
				t.Errorf("strict conformance reports %q, header refusal = %t, want %t", errs, header, message)
			}
		})
	}
}
