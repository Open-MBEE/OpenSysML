package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// -rdf-profile ontology writes metaclass-qualified property IRIs, leaves the default output
// as it was, and is refused where the profile cannot be read back.
func TestConvertRDFProfile(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "p.sysml")
	const text = "package P {\n    part def A {\n        attribute mass : ScalarValues::Real = 2.0;\n    }\n    part a : A;\n    part b :> a;\n}\n"
	if err := os.WriteFile(model, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	convertTo := func(file string, args ...string) *rdf.Graph {
		t.Helper()
		cmd := exec.Command(binary, append([]string{file, "-convert", "ttl"}, args...)...)
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errs.String())
		}
		graph, err := rdf.ParseTurtle(out.Bytes())
		if err != nil {
			t.Fatalf("%v wrote Turtle that does not parse: %v", args, err)
		}
		return graph
	}
	flexo := convertTo(model)
	if named := convertTo(model, "-rdf-profile", "flexo"); !sameTriples(named, flexo) {
		t.Error("-rdf-profile flexo is not the default output")
	}
	if ontology.IsProfiled(flexo) {
		t.Fatal("the default output states a metaclass-qualified property")
	}
	profiled := convertTo(model, "-rdf-profile", "ontology")
	if profiled.Len() != flexo.Len() {
		t.Errorf("the ontology profile holds %d statements, the default %d: the profile renames, it neither adds nor drops", profiled.Len(), flexo.Len())
	}
	if violations := ontology.CheckProfile(profiled); len(violations) != 0 {
		t.Errorf("the ontology profile disagrees with the ontology: %v", violations)
	}
	var names int
	for _, triple := range profiled.Triples() {
		if triple.Predicate.Value == rdf.SysML+"Element_declaredName" {
			names++
		}
		if triple.Predicate.Value == rdf.SysML+"declaredName" {
			t.Fatalf("the ontology profile states the unqualified sysml:declaredName on %s", triple.Subject.Value)
		}
	}
	if names < 4 {
		t.Errorf("the ontology profile states sysml:Element_declaredName %d times, want one per named element", names)
	}
	// A graph in the default profile converts to the profile as the model does.
	saved := filepath.Join(dir, "p.ttl")
	if err := os.WriteFile(saved, rdf.WriteTurtle(flexo), 0o644); err != nil {
		t.Fatal(err)
	}
	if again := convertTo(saved, "-rdf-profile", "ontology"); !sameTriples(again, profiled) {
		t.Error("the default-profile Turtle converts to a different ontology-profile graph than the model does")
	}

	profiledFile := filepath.Join(dir, "profiled.ttl")
	if err := os.WriteFile(profiledFile, rdf.WriteTurtle(profiled), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"without -convert", []string{model, "-rdf-profile", "ontology"}, "-rdf-profile requires -convert ttl"},
		{"to api-json", []string{model, "-convert", "api-json", "-rdf-profile", "ontology"}, "-rdf-profile applies to -convert ttl"},
		{"the default named, to json", []string{model, "-convert", "json", "-rdf-profile", "flexo"}, "-rdf-profile applies to -convert ttl"},
		{"the default named, without -convert", []string{model, "-rdf-profile", "flexo"}, "-rdf-profile requires -convert ttl"},
		{"to the notation", []string{saved, "-convert", "sysml", "-rdf-profile", "ontology"}, "-rdf-profile applies to -convert ttl"},
		{"with implied relationships", []string{model, "-convert", "ttl", "-rdf-profile", "ontology", "-include-implied"}, "does not combine with included implied relationships"},
		{"an unknown profile", []string{model, "-convert", "ttl", "-rdf-profile", "owl"}, `unknown RDF profile "owl": expected flexo or ontology`},
		{"read back to the notation", []string{profiledFile, "-convert", "sysml"}, "the ontology profile, which is written and not read"},
		{"read back to Turtle", []string{profiledFile, "-convert", "ttl"}, "the ontology profile, which is written and not read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(binary, tc.args...)
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 {
				t.Fatalf("exit = %v, want status 2\n%s", err, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want it to say %q", stderr.String(), tc.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("a refused conversion wrote %d bytes", stdout.Len())
			}
		})
	}
}

func sameTriples(a, b *rdf.Graph) bool {
	if a.Len() != b.Len() {
		return false
	}
	for _, triple := range a.Triples() {
		if !b.Has(triple) {
			return false
		}
	}
	return true
}
