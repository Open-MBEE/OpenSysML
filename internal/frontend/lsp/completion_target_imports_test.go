//go:build !sysml_lsp_core

package lsp

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// TestCompletionAtAUsagesTargetOffersImportedFeatures: a feature a namespace around a usage or a
// payload imports is offered as its target exactly where naming it validates, however it is imported.
func TestCompletionAtAUsagesTargetOffersImportedFeatures(t *testing.T) {
	t.Parallel()
	const lib = "package L {\n item def Fuel;\n item ext : Fuel;\n item spare : Fuel;\n}\n"
	// Each form is what the user namespace writes, vis standing for its visibility, and what precedes it.
	forms := []struct{ name, mid, imports string }{
		{"star", "", " vis import L::*;\n"},
		{"recursive", "", " vis import L::**;\n"},
		{"single", "", " vis import L::ext;\n vis import L::spare;\n"},
		{"alias", "", " vis alias ext for L::ext;\n vis alias spare for L::spare;\n"},
		{"re-exported star", "package Mid { public import L::*; }\n", " vis import Mid::*;\n"},
		{"re-exported single", "package Mid { public import L::ext; public import L::spare; }\n", " vis import Mid::*;\n"},
		{"re-exported recursive", "package Mid { public import L::**; }\n", " vis import Mid::*;\n"},
		{"privately imported", "package Mid { private import L::*; }\n", " vis import Mid::*;\n"},
	}
	wheres := []struct{ name, before, between, after string }{
		{"package", "package User {\n", " part def P {\n  ", ";\n }\n}\n"},
		{"package, usage beside", "package User {\n", " ", ";\n}\n"},
		{"definition", "package User {\n part def P {\n", "  ", ";\n }\n}\n"},
	}
	ops := []string{":>", "subsets", ":>>", "redefines", "references", "::>"}
	for _, form := range forms {
		for _, where := range wheres {
			for _, vis := range []string{"private", "public"} {
				accepted := 0
				for _, usage := range []string{"item x ", "flow f of q "} {
					for _, op := range ops {
						decl := usage + op + " "
						src := form.mid + where.before + strings.ReplaceAll(form.imports, "vis", vis) + where.between + decl + where.after
						at := strings.Index(src, decl) + len(decl)
						s := NewServer(model.NewWorkspace())
						s.ws.Open("/tmp/l.sysml", []byte(lib), 1)
						s.ws.Open("/tmp/user.sysml", []byte(src), 1)
						labels := completionLabelsIn(t, s, "/tmp/user.sysml", src, decl, len(decl))
						for _, name := range []string{"ext", "spare"} {
							ws := model.NewWorkspace(model.WithConformanceMode(diag.ConformanceStrict))
							ws.Open("/tmp/l.sysml", []byte(lib), 1)
							ws.Open("/tmp/user.sysml", []byte(src[:at]+name+src[at:]), 1)
							var errs []string
							for _, d := range ws.Diagnostics("/tmp/user.sysml") {
								if d.Severity == diag.SeverityError {
									errs = append(errs, d.Code+": "+d.Message)
								}
							}
							if len(errs) == 0 {
								accepted++
							}
							if offered := containsLabel(labels, name); offered != (len(errs) == 0) {
								t.Errorf("%s, %s %s, %s|: %s offered = %v, accepted: %v", form.name, vis, where.name, decl, name, offered, errs)
							}
						}
					}
				}
				if (form.name != "privately imported") != (accepted > 0) {
					t.Errorf("%s, %s %s: %d targets validate", form.name, vis, where.name, accepted)
				}
			}
		}
	}
}

// TestCompletionAtAUsagesTargetQualifiesWhatItsOwnNameHides: the usage's name finds the usage, a
// cycle, so the feature of that name further out is offered by the qualified name that finds it.
func TestCompletionAtAUsagesTargetQualifiesWhatItsOwnNameHides(t *testing.T) {
	t.Parallel()
	for _, op := range []string{":>", "subsets"} {
		t.Run(op, func(t *testing.T) {
			decl := "item x " + op + " "
			src := "package Probe { item def Fuel; item base : Fuel; item x : Fuel; part def P { " + decl + "; } }\n"
			s := NewServer(model.NewWorkspace())
			s.ws.Open("/tmp/probe.sysml", []byte(src), 1)
			labels := completionLabelsIn(t, s, "/tmp/probe.sysml", src, decl, len(decl))
			if containsLabel(labels, "x") || !containsLabel(labels, "Probe::x") || !containsLabel(labels, "base") {
				t.Fatalf("offers hold x = %v, Probe::x = %v, base = %v; want only the last two",
					containsLabel(labels, "x"), containsLabel(labels, "Probe::x"), containsLabel(labels, "base"))
			}
			at := strings.Index(src, decl) + len(decl)
			// After the qualifier the name is the segment left to write.
			qualified := src[:at] + "Probe::" + src[at:]
			s.ws.Open("/tmp/probe.sysml", []byte(qualified), 2)
			labels = completionLabelsIn(t, s, "/tmp/probe.sysml", qualified, decl+"Probe::", len(decl+"Probe::"))
			if !containsLabel(labels, "x") || containsLabel(labels, "Probe::x") || !containsLabel(labels, "base") {
				t.Fatalf("after Probe:: offers hold x = %v, Probe::x = %v, base = %v; want x and base",
					containsLabel(labels, "x"), containsLabel(labels, "Probe::x"), containsLabel(labels, "base"))
			}
			ws := model.NewWorkspace(model.WithConformanceMode(diag.ConformanceStrict))
			ws.Open("/tmp/probe.sysml", []byte(src[:at]+"Probe::x"+src[at:]), 1)
			for _, d := range ws.Diagnostics("/tmp/probe.sysml") {
				if d.Severity == diag.SeverityError {
					t.Errorf("Probe::x is refused: %s: %s", d.Code, d.Message)
				}
			}
		})
	}
}
