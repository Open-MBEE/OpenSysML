//go:build !sysml_re && !sysml_norewrite

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const refactorModel = "package P {\n" +
	"    part def A;\n" +
	"    part def Vehicle {\n" +
	"        part engine : A [1] {\n" +
	"            attribute mass;\n" +
	"        }\n" +
	"    }\n" +
	"}\n"

const refactorUser = "package O {\n    private import P::*;\n    part v : Vehicle;\n}\n"

// refactorFiles writes the two model files of these tests into a directory of their own.
func refactorFiles(t *testing.T, model string) (modelPath, userPath string) {
	t.Helper()
	dir := t.TempDir()
	modelPath, userPath = filepath.Join(dir, "model.sysml"), filepath.Join(dir, "user.sysml")
	for path, text := range map[string]string{modelPath: model, userPath: refactorUser} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return modelPath, userPath
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRefactoringsRewriteTheFilesInPlace(t *testing.T) {
	binary := buildCLI(t)
	modelPath, userPath := refactorFiles(t, refactorModel)
	files := []string{modelPath, userPath}

	dry := runFiles(t, binary, files, "-extract-definition", "P::Vehicle::engine", "-rename", "P::Vehicle=Car", "-dry-run")
	if dry.status != exitHolds || !strings.Contains(dry.stderr, "2 refactorings planned, nothing written") {
		t.Fatalf("dry run: status %d\n%s", dry.status, dry.output())
	}
	for _, want := range []string{"--- a/" + modelPath, "+        part def Engine :> A {", "+        part engine : Engine [1];", "--- a/" + userPath, "+    part v : Car;"} {
		if !strings.Contains(dry.stdout, want) {
			t.Errorf("the diff is missing %q:\n%s", want, dry.stdout)
		}
	}
	if readFile(t, modelPath) != refactorModel || readFile(t, userPath) != refactorUser {
		t.Fatal("the dry run changed the files")
	}

	got := runFiles(t, binary, files, "-extract-definition", "P::Vehicle::engine=Motor", "-rename", "P::Vehicle=Car")
	if got.status != exitHolds || !strings.Contains(got.stderr, modelPath+": written") || !strings.Contains(got.stderr, userPath+": written") {
		t.Fatalf("refactoring: status %d\n%s", got.status, got.output())
	}
	want := "package P {\n" +
		"    part def A;\n" +
		"    part def Car {\n" +
		"        part def Motor :> A {\n" +
		"            attribute mass;\n" +
		"        }\n" +
		"        part engine : Motor [1];\n" +
		"    }\n" +
		"}\n"
	if after := readFile(t, modelPath); after != want {
		t.Errorf("model after the refactorings:\n%s\nwant:\n%s", after, want)
	}
	if after := readFile(t, userPath); !strings.Contains(after, "part v : Car;") {
		t.Errorf("the reference in the other file was not renamed:\n%s", after)
	}

	// The model is read from its record now, and inlining restores the usage.
	back := runFiles(t, binary, files, "-inline-definition", "P::Car::Motor")
	if back.status != exitHolds {
		t.Fatalf("inlining: status %d\n%s", back.status, back.output())
	}
	if after := readFile(t, modelPath); after != strings.Replace(refactorModel, "Vehicle", "Car", 1) {
		t.Errorf("model after inlining:\n%s", after)
	}
}

func TestRefusedRefactoringWritesNothing(t *testing.T) {
	binary := buildCLI(t)
	modelPath, userPath := refactorFiles(t, refactorModel)
	got := runFiles(t, binary, []string{modelPath, userPath}, "-rename", "P::A=B", "-inline-definition", "P::Vehicle")
	if got.status != exitUnevaluable || !strings.Contains(got.stderr, "-inline-definition P::Vehicle: ") || !strings.Contains(got.stderr, "nothing was written") {
		t.Fatalf("status %d, want %d naming the refused refactoring\n%s", got.status, exitUnevaluable, got.output())
	}
	if readFile(t, modelPath) != refactorModel || readFile(t, userPath) != refactorUser {
		t.Error("a refused run changed the files")
	}
}

const fixModelSource = "package P {\n" +
	"    part def Wheel;\n" +
	"    part w : Wheeel;\n" +
	"    requirement def R {\n" +
	"        attribute x : ScalarValues::Real;\n" +
	"        require x > 0;\n" +
	"    }\n" +
	"}\n"

func TestFixAppliesTheFixesUntilNoneIsLeft(t *testing.T) {
	binary := buildCLI(t)
	modelPath, userPath := refactorFiles(t, fixModelSource)
	files := []string{modelPath, userPath}

	dry := runFiles(t, binary, files, "-fix", "-dry-run")
	if dry.status != exitHolds || !strings.Contains(dry.stdout, "+        require constraint { x > 0 }") || !strings.Contains(dry.stderr, "1 fixes planned, nothing written") {
		t.Fatalf("dry run: status %d\n%s", dry.status, dry.output())
	}
	if readFile(t, modelPath) != fixModelSource {
		t.Fatal("the dry run changed the model")
	}

	// The misspelt type is found once the file parses, in the second round.
	got := runFiles(t, binary, files, "-fix")
	if got.status != exitHolds || !strings.Contains(got.stderr, "2 fixes applied") {
		t.Fatalf("fix: status %d\n%s", got.status, got.output())
	}
	want := strings.NewReplacer("Wheeel", "Wheel", "require x > 0;", "require constraint { x > 0 }").Replace(fixModelSource)
	if after := readFile(t, modelPath); after != want {
		t.Errorf("model after -fix:\n%s\nwant:\n%s", after, want)
	}
	if readFile(t, userPath) != refactorUser {
		t.Error("-fix rewrote a file with nothing to fix")
	}

	again := runFiles(t, binary, files, "-fix")
	if again.status != exitHolds || !strings.Contains(again.stderr, "nothing to fix") {
		t.Errorf("second -fix: status %d\n%s", again.status, again.output())
	}
}

func TestRewriteFlagsRefuseWhatTheyDoNotGoWith(t *testing.T) {
	binary := buildCLI(t)
	modelPath, _ := refactorFiles(t, refactorModel)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-dry-run"}, "-dry-run shows what"},
		{[]string{"-fix", "-rename", "P::A=B"}, "ask for one per run"},
		{[]string{"-fix", "-o", "out.sysml"}, "cannot be combined with -output"},
		{[]string{"-rename", "P::A"}, "<element>=<name>"},
		{[]string{"-fix", "-dry-run", "-sync-apply", "http://127.0.0.1:1/"}, "cannot be combined with -sync-diff, -sync-apply"},
		{[]string{"-rename", "P::A=B", "-compile", "P::c"}, "cannot be combined with -sync-diff, -sync-apply, -compile"},
		{[]string{"-extract-definition", "P::Vehicle::engine", "-convert", "sysml"}, "ask for one per run"},
	} {
		got := runFiles(t, binary, []string{modelPath}, tc.args...)
		if got.status != 2 || !strings.Contains(got.stderr, tc.want) {
			t.Errorf("%v: status %d, want 2 saying %q\n%s", tc.args, got.status, tc.want, got.output())
		}
	}
	if readFile(t, modelPath) != refactorModel {
		t.Error("a refused run changed the model")
	}
}

// A file loaded only because a named one refers to it, and a file in a graph format, are not rewritten.
func TestRefactoringRewritesOnlyNotationFilesTheRunNamed(t *testing.T) {
	binary := buildCLI(t)
	modelPath, userPath := refactorFiles(t, refactorModel)
	got := runFiles(t, binary, []string{userPath}, "-rename", "P::Vehicle=Car")
	if got.status != exitUnevaluable || !strings.Contains(got.stderr, "name it as well to rewrite it") {
		t.Fatalf("renaming through a file the run did not name: status %d\n%s", got.status, got.output())
	}
	graph := filepath.Join(filepath.Dir(modelPath), "model.ttl")
	if converted := runFiles(t, binary, []string{modelPath}, "-convert", "ttl", "-o", graph); converted.status != exitHolds {
		t.Fatalf("converting: status %d\n%s", converted.status, converted.output())
	}
	before := readFile(t, graph)
	for _, args := range [][]string{{"-rename", "P::Vehicle=Car"}, {"-rename", "P::Vehicle=Car", "-dry-run"}} {
		got = runFiles(t, binary, []string{graph}, args...)
		if got.status != exitUnevaluable || !strings.Contains(got.stderr, "cannot be rewritten in place") {
			t.Errorf("%v on a Turtle file: status %d\n%s", args, got.status, got.output())
		}
	}
	if readFile(t, graph) != before || readFile(t, modelPath) != refactorModel || readFile(t, userPath) != refactorUser {
		t.Error("a refused run changed a file")
	}
}

// A model piped in is previewed under -dry-run and, having no file, is not rewritten without it.
func TestRefactoringPreviewsAModelFromStandardInput(t *testing.T) {
	binary := buildCLI(t)
	run := func(args ...string) (int, string) {
		cmd := exec.Command(binary, append([]string{"-"}, args...)...)
		cmd.Stdin = strings.NewReader(refactorModel)
		cmd.Dir = t.TempDir()
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}
	if status, out := run("-rename", "P::Vehicle=Car", "-dry-run"); status != exitHolds || !strings.Contains(out, "+++ b/<stdin>") {
		t.Errorf("previewing a piped model: status %d\n%s", status, out)
	}
	if status, out := run("-rename", "P::Vehicle=Car"); status != exitUnevaluable || !strings.Contains(out, "preview the rewrite with -dry-run") {
		t.Errorf("rewriting a piped model: status %d\n%s", status, out)
	}
}
