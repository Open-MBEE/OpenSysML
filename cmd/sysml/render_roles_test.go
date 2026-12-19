package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRenderRoles checks -render-roles on -render, -render-all and -render-document: shared draws the roles two cases
// have alike once with each association, separate the default; an unknown drawing or one with nothing to render is refused.
func TestRenderRoles(t *testing.T) {
	binary := buildCLI(t)
	fixture := filepath.Join(t.TempDir(), "roles.sysml")
	if err := os.WriteFile(fixture, []byte(`package RolesDemo {
    private import DocumentQueries::*;
    private import OpenSysMLRenderings::*;
    part def Machine; part def User;
    use case def Start { subject machine : Machine; actor user : User; }
    use case def Stop { subject machine : Machine; actor user : User; }
    view cases { expose RolesDemo::Start; expose RolesDemo::Stop; render asCaseDiagram; }
    part def Report :> Document {
        attribute redefines title = "Roles";
        part drawing : Diagram { attribute redefines caption = "The cases"; ref redefines source = cases; }
    }
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	render := func(args ...string) string {
		t.Helper()
		got := runFiles(t, binary, []string{fixture}, append([]string{"-render", "RolesDemo::cases", "-render-form", "text"}, args...)...)
		if got.status != exitHolds {
			t.Fatalf("-render %v exit status = %d, want %d\n%s", args, got.status, exitHolds, got.output())
		}
		return got.stdout
	}
	plain := render()
	if strings.Count(plain, "actor user") != 2 || strings.Count(plain, "subject machine") != 2 {
		t.Errorf("without -render-roles each case draws its own roles:\n%s", plain)
	}
	if separate := render("-render-roles", "separate"); separate != plain {
		t.Errorf("-render-roles separate differs from the default:\n%s", separate)
	}
	shared := render("-render-roles", "shared")
	if strings.Count(shared, "actor user") != 1 || strings.Count(shared, "subject machine") != 1 {
		t.Errorf("-render-roles shared draws the shared roles more than once:\n%s", shared)
	}
	for _, want := range []string{"user -- Start", "user -- Stop", "Start -- machine: «subject»", "Stop -- machine: «subject»"} {
		if !strings.Contains(shared, want) {
			t.Errorf("-render-roles shared lacks the association %q:\n%s", want, shared)
		}
	}

	dir := t.TempDir()
	runFiles(t, binary, []string{fixture}, "-render-all", dir, "-render-form", "text", "-render-roles", "shared")
	all, err := os.ReadFile(filepath.Join(dir, "RolesDemo.cases.txt")) // #nosec G304 -- the test chose this path.
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(all), "actor user") != 1 {
		t.Errorf("-render-all under -render-roles shared:\n%s", all)
	}

	document := func(args ...string) string {
		t.Helper()
		got := runFiles(t, binary, []string{fixture}, append([]string{"-render-document", "RolesDemo::Report", "-diagram-form", "plantuml"}, args...)...)
		if got.status != exitHolds {
			t.Fatalf("-render-document %v exit status = %d\n%s", args, got.status, got.output())
		}
		return got.stdout
	}
	if separate, merged := strings.Count(document(), "**user**"), strings.Count(document("-render-roles", "shared"), "**user**"); separate != 2 || merged != 1 {
		t.Errorf("a document's diagram draws %d user actors by default and %d shared, want 2 and 1", separate, merged)
	}

	unknown := runFiles(t, binary, []string{fixture}, "-render", "RolesDemo::cases", "-render-roles", "merged")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-roles: unknown role drawing "merged"`) || !strings.Contains(unknown.stderr, "separate, shared") {
		t.Errorf("unknown drawing: status %d, stderr %q", unknown.status, unknown.stderr)
	}
	if unknown := runFiles(t, binary, []string{fixture}, "-render-document", "RolesDemo::Report", "-render-roles", "merged"); unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `unknown role drawing "merged"`) {
		t.Errorf("unknown drawing of a document: status %d, stderr %q", unknown.status, unknown.stderr)
	}
	alone := runFiles(t, binary, []string{fixture}, "-render-roles", "shared")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-roles is how the actors and subjects cases share are drawn") {
		t.Errorf("drawing alone: status %d, stderr %q", alone.status, alone.stderr)
	}
}
