package main

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestActionRejectsWriteThroughNestedFeaturing(t *testing.T) {
	const model = `package Demo {
    private import ScalarValues::*;
    part def P;
    part def Host { attribute level : Integer default 7; }
    part host : Host;
    part p : P featured by Host;
    part probe featured by p {
        action run {
            first start;
            then action fill {
                inout result : Integer = probe::level;
                out seen : Integer;
                assign seen := result;
                assign result := 5;
            }
            then done;
        }
    }
}`
	binary := buildCLI(t)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"detached", []string{"-json", "-action", "Demo::probe::run"}},
		{"performed", []string{"-json", "-instantiate", "Demo::host", "-action", "Demo::probe::run Demo::host"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runStreams(t, binary, model, tc.args...)
			var report checkReport
			if err := json.Unmarshal([]byte(got.stdout), &report); err != nil {
				t.Fatalf("expected a JSON report: %v\n%s", err, got.output())
			}
			unresolved := slices.ContainsFunc(report.Diagnostics, func(d diagnostic) bool {
				return d.Severity == "error" && d.Code == "unresolved" && d.Message == "unresolved reference: probe::level"
			})
			if got.status != exitUnevaluable || report.Status != "unresolved" || !unresolved {
				t.Errorf("want unresolved probe::level before execution; exit %d:\n%s", got.status, got.output())
			}
			if len(report.Checks) != 0 {
				t.Errorf("action ran despite an invalid write target:\n%s", got.stdout)
			}
		})
	}
}
