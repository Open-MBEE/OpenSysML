package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A project's .editorconfig sets the layout -convert sysml writes, the nearest
// file winning; -keep-line-breaks on the command line outranks its
// sysml_keep_line_breaks.
func TestConvertReadsEditorConfig(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	const src = "package P{part x:A{part y;}}\n"
	for path, content := range map[string]string{
		".editorconfig":      "root = true\n[*.sysml]\nindent_size = 2\n",
		"a.sysml":            src,
		"tabs/.editorconfig": "[*.sysml]\nindent_style = tab\n",
		"tabs/b.sysml":       src,
		"kept/.editorconfig": "[*.sysml]\nsysml_keep_line_breaks = true\n",
		"kept/c.sysml":       src,
	} {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		file string
		args []string
		want string
	}{
		{"a.sysml", nil, "package P {\n  part x : A {\n    part y;\n  }\n}\n"},
		{"tabs/b.sysml", nil, "package P {\n\tpart x : A {\n\t\tpart y;\n\t}\n}\n"},
		{"kept/c.sysml", nil, "package P { part x : A { part y; } }\n"},
		{"a.sysml", []string{"-keep-line-breaks"}, "package P { part x : A { part y; } }\n"},
	} {
		args := append([]string{filepath.Join(dir, filepath.FromSlash(tc.file)), "-convert", "sysml"}, tc.args...)
		if got := run(t, binary, args...); got != tc.want {
			t.Errorf("%s %v wrote %q, want %q", tc.file, tc.args, got, tc.want)
		}
	}
}

// -check names the files the conversion would change, writes none and exits 1;
// a canonical set exits 0.
func TestConvertCheckNamesNoncanonicalFiles(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	clean, dirty := filepath.Join(dir, "clean.sysml"), filepath.Join(dir, "dirty.sysml")
	const dirtySrc = "package P{part x:A;}\n"
	if err := os.WriteFile(clean, []byte("package P {\n    part x : A;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirty, []byte(dirtySrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run(t, binary, "-convert", "sysml", "-check", clean); got != "" {
		t.Errorf("-check of a canonical file printed %q", got)
	}
	out, err := exec.Command(binary, "-convert", "sysml", "-check", clean, dirty).Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("exit = %v, want status 1\n%s", err, out)
	}
	if got, want := string(out), filepath.ToSlash(dirty)+"\n"; got != want {
		t.Errorf("-check printed %q, want %q", got, want)
	}
	if after, err := os.ReadFile(dirty); err != nil || string(after) != dirtySrc {
		t.Errorf("-check changed the file: %q, %v", after, err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"without -convert", []string{dirty, "-check"}, "-check requires -convert sysml or kerml"},
		{"with -convert ttl", []string{dirty, "-convert", "ttl", "-check"}, "-check applies to -convert sysml or kerml"},
		{"with -o", []string{dirty, "-convert", "sysml", "-check", "-o", filepath.Join(dir, "o.sysml")}, "-check writes nothing"},
		{"with -import", []string{dirty, "-convert", "sysml", "-check", "-import", filepath.Join(dir, "v.csv")}, "-check compares a file with its own conversion"},
		{"no file", []string{"-convert", "sysml", "-check"}, "no model to check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := exec.Command(binary, tc.args...).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 {
				t.Fatalf("exit = %v, want status 2\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("output = %q, want it to say %q", out, tc.want)
			}
		})
	}
}
