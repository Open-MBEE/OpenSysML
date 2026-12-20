package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A ttl or api-json input including implied relationships is read against the record beside it: silently
// where the record vouches for it, with a warning and the differences where it does not, and refused on request.
func TestConvertChecksAnIncludedInputAgainstItsRecord(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "p.sysml")
	const text = "package P {\n    part def A;\n    part a : A;\n}\n"
	if err := os.WriteFile(model, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(stdin []byte, args ...string) (stdout, stderr string, err error) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		var out, errs bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &out, &errs
		err = cmd.Run()
		return out.String(), errs.String(), err
	}
	const unverified = "includes implied relationships that are not verified"
	for _, form := range []struct{ format, ext string }{{"ttl", "ttl"}, {"api-json", "json"}} {
		t.Run(form.format, func(t *testing.T) {
			included := filepath.Join(dir, "included."+form.ext)
			if _, stderr, err := run(nil, model, "-convert", form.format, "-include-implied", "-o", included); err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			record := included + export.InclusionRecordSuffix
			for _, refuse := range [][]string{nil, {"-refuse-unverified-implied"}} {
				stdout, stderr, err := run(nil, append([]string{included, "-convert", "sysml"}, refuse...)...)
				if err != nil || stdout != text || strings.Contains(stderr, unverified) {
					t.Errorf("%v: an input its record vouches for: %v\n%s\n%s", refuse, err, stdout, stderr)
				}
			}

			// The same export elsewhere has no record beside it.
			data, err := os.ReadFile(included)
			if err != nil {
				t.Fatal(err)
			}
			alone := filepath.Join(dir, "alone."+form.ext)
			if err := os.WriteFile(alone, data, 0o644); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, err := run(nil, alone, "-convert", form.format)
			want := "warning: " + alone + " " + unverified + ": no inclusion record came with it; analyzed again, the model implies the same ones\n"
			if err != nil || !strings.Contains(stderr, want) || stdout == "" {
				t.Errorf("an input without a record: %v\n%s", err, stderr)
			}
			_, stderr, err = run(data, "-", "-from", form.format, "-convert", form.format)
			if err != nil || !strings.Contains(stderr, "warning: standard input "+unverified) {
				t.Errorf("an input on stdin: %v\n%s", err, stderr)
			}
			out := filepath.Join(dir, "refused."+form.ext)
			stdout, stderr, err = run(nil, alone, "-convert", form.format, "-refuse-unverified-implied", "-o", out)
			if err == nil || stdout != "" || !strings.Contains(stderr, "sysml: "+alone+" "+unverified+": no inclusion record came with it") {
				t.Errorf("refusing an input without a record: %v\n%s\n%s", err, stdout, stderr)
			}
			if _, err := os.Stat(out); err == nil {
				t.Error("a refused input wrote its output")
			}

			// A record of another model is stale, and what the model implies is compared with what the input states.
			if err := os.WriteFile(model+".other", []byte(strings.Replace(text, "part a : A;", "part a : A;\n    part b : A;", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			other := filepath.Join(dir, "other."+form.ext)
			if _, stderr, err := run(nil, model+".other", "-from", "sysml", "-convert", form.format, "-include-implied", "-o", other); err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			stale, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other+export.InclusionRecordSuffix, stale, 0o644); err != nil {
				t.Fatal(err)
			}
			_, stderr, err = run(nil, other, "-convert", form.format)
			if err != nil || !strings.Contains(stderr, "the digest of the written model is sha256:") || !strings.Contains(stderr, "the model implies the same ones") {
				t.Errorf("an input beside another's record: %v\n%s", err, stderr)
			}
			_, stderr, err = run(nil, other, "-convert", form.format, "-refuse-unverified-implied")
			if err == nil || !strings.Contains(stderr, "the inclusion record does not describe this export") {
				t.Errorf("refusing an input beside another's record: %v\n%s", err, stderr)
			}
		})
	}

	t.Run("differences", func(t *testing.T) {
		included := filepath.Join(dir, "changed.ttl")
		if _, stderr, err := run(nil, model, "-convert", "ttl", "-include-implied", "-o", included); err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
		data, err := os.ReadFile(included)
		if err != nil {
			t.Fatal(err)
		}
		const dropped = "elmt:P__a_impliedsubsetting0"
		var kept []string
		for _, block := range strings.Split(string(data), "\n\n") {
			if !strings.HasPrefix(block, dropped+"\n") {
				kept = append(kept, block)
			}
		}
		changed := strings.Join(kept, "\n\n")
		if changed == string(data) {
			t.Fatalf("the export states no %s", dropped)
		}
		if err := os.WriteFile(included, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, err := run(nil, included, "-convert", "ttl")
		if err != nil || stdout != changed {
			t.Fatalf("a changed input is not converted as it states: %v\n%s", err, stderr)
		}
		for _, want := range []string{
			"the output keeps what the input states; elements that differ: 2\n",
			"  <urn:sysmlv2:element:P__a>: the input states it differently from what the model implies\n",
			"  <urn:sysmlv2:element:P__a_impliedsubsetting0>: the model implies statements of it and the input makes none of them\n",
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("the warning lacks %q:\n%s", want, stderr)
			}
		}
	})

	t.Run("through a link", func(t *testing.T) {
		target := filepath.Join(dir, "target.ttl")
		link := filepath.Join(dir, "link.ttl")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		if _, stderr, err := run(nil, model, "-convert", "ttl", "-include-implied", "-o", link); err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
		if _, err := os.Stat(target + export.InclusionRecordSuffix); err != nil {
			t.Fatalf("the record is not beside the file the link leads to: %v", err)
		}
		for _, input := range []string{link, target} {
			stdout, stderr, err := run(nil, input, "-convert", "sysml", "-refuse-unverified-implied")
			if err != nil || stdout != text {
				t.Errorf("%s, read where its record was written: %v\n%s", input, err, stderr)
			}
		}
	})

	t.Run("a record that does not read", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("every file reads for root")
		}
		for name, include := range map[string]bool{"plain": false, "included": true} {
			file := filepath.Join(dir, "unread-"+name+".ttl")
			args := []string{model, "-convert", "ttl", "-o", file}
			if include {
				args = append(args, "-include-implied")
			}
			if _, stderr, err := run(nil, args...); err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			if err := os.WriteFile(file+export.InclusionRecordSuffix, []byte("unreadable"), 0o000); err != nil && !include {
				t.Fatal(err)
			}
			if err := os.Chmod(file+export.InclusionRecordSuffix, 0o000); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, err := run(nil, file, "-convert", "sysml")
			if err != nil || stdout != text || strings.Contains(stderr, unverified) != include {
				t.Errorf("%s input beside a record that does not read: %v\n%s", name, err, stderr)
			}
			if include && !strings.Contains(stderr, "its inclusion record does not read") {
				t.Errorf("the warning does not say the record does not read:\n%s", stderr)
			}
			_, stderr, err = run(nil, file, "-convert", "sysml", "-refuse-unverified-implied")
			if (err != nil) != include {
				t.Errorf("%s input beside a record that does not read, refusing: %v\n%s", name, err, stderr)
			}
		}
	})

	t.Run("misuse", func(t *testing.T) {
		plain := filepath.Join(dir, "plain.ttl")
		if _, stderr, err := run(nil, model, "-convert", "ttl", "-o", plain); err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
		if stdout, stderr, err := run(nil, plain, "-convert", "sysml", "-refuse-unverified-implied"); err != nil || stdout != text {
			t.Errorf("an input including no implied relationship is refused: %v\n%s", err, stderr)
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{model, "-refuse-unverified-implied"}, "-refuse-unverified-implied requires -convert"},
			{[]string{model, "-convert", "ttl", "-refuse-unverified-implied"}, "-refuse-unverified-implied applies to a ttl or api-json input"},
		} {
			if _, stderr, err := run(nil, tc.args...); err == nil || !strings.Contains(stderr, tc.want) {
				t.Errorf("%v: %v\n%s", tc.args, err, stderr)
			}
		}
	})
}
