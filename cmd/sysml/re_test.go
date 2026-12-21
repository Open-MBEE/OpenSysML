//go:build sysml_re

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() { cliBuildFlags = []string{"-tags", "sysml_re"} }

// TestREBuild checks the RE binary (sysml_re) refuses the flags of the groups it
// leaves out and keeps them out of -help. The REPL keeps %print, %save and
// %query and -query stays a core flag; only %features ... json is left out.
func TestREBuild(t *testing.T) {
	binary := buildCLI(t)
	model := write(t, filepath.Join(t.TempDir(), "m.sysml"), "package P { part def A; }\n")

	t.Run("excluded flags", func(t *testing.T) {
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"-migrate", "sysml"}, "sysml: -migrate is not available in this build (built without v1)"},
			{[]string{"-compile", "P::A"}, "sysml: -compile is not available in this build (built without codegen)"},
			{[]string{"-sync-diff", "repo.ttl"}, "sysml: -sync-diff is not available in this build (built without sync)"},
			{[]string{"-cpuprofile", "cpu.out"}, "sysml: -cpuprofile is not available in this build (built without profile)"},
			{[]string{"-fix"}, "sysml: -fix is not available in this build (built without rewrite)"},
			{[]string{"-extract-definition", "P::a"}, "sysml: -extract-definition is not available in this build (built without rewrite)"},
			{[]string{"-validate-all"}, "sysml: -validate-all is not available in this build (built without validateall)"},
			{[]string{"-validate-all=P"}, "sysml: -validate-all is not available in this build (built without validateall)"},
			{[]string{"-reference-lookup", "PartUsage"}, "sysml: -reference-lookup is not available in this build (built without reference)"},
		} {
			got := runFiles(t, binary, []string{model}, tc.args...)
			if got.status != 2 || strings.TrimSpace(got.stderr) != tc.want {
				t.Errorf("sysml %v: status %d, stderr %q; want 2, %q", tc.args, got.status, got.stderr, tc.want)
			}
		}
	})

	t.Run("import", func(t *testing.T) {
		dir := t.TempDir()
		target := write(t, filepath.Join(dir, "v.sysml"), "package P { private import ScalarValues::*; part p { attribute n : Integer = 1; } }\n")
		data := write(t, filepath.Join(dir, "d.csv"), "element,n\nP::p,2\n")
		out := filepath.Join(dir, "out.sysml")
		got := runFiles(t, binary, []string{target}, "-import", data, "-convert", "sysml", "-o", out)
		written, _ := os.ReadFile(out)
		if got.status != 0 || !strings.Contains(string(written), "attribute n : Integer = 2;") {
			t.Errorf("-import: status %d, stderr %q, wrote %q", got.status, got.stderr, written)
		}
	})

	t.Run("help", func(t *testing.T) {
		short := runBinary(t, binary, "", []string{"-help"})
		for _, word := range []string{"-migrate ", "compile ", "sync ", "reference "} {
			if short.status != 0 || strings.Contains(short.stdout, "\n  "+word) {
				t.Errorf("-help: status %d, lists %q, which the build leaves out:\n%s", short.status, word, short.stdout)
			}
		}
		for _, topic := range []string{"convert", "documents"} {
			long := runBinary(t, binary, "", []string{"-help=" + topic})
			for _, part := range []string{"SysML v1 migration", "HTML styling"} {
				if long.status != 0 || strings.Contains(strings.Join(strings.Fields(short.stdout+long.stdout), " "), part) {
					t.Errorf("-help and -help=%s: status %d, a summary names %q, which the build leaves out:\n%s%s",
						topic, long.status, part, short.stdout, long.stdout)
				}
			}
		}
		if left := runBinary(t, binary, "", []string{"-help=sync"}); left.status != 2 || left.stdout != "" {
			t.Errorf("-help=sync: status %d, stdout %q; want the topic refused", left.status, left.stdout)
		}
		got := runBinary(t, binary, "", []string{"-help=all"})
		if got.status != 0 {
			t.Fatalf("-help=all: status %d, stderr %q", got.status, got.stderr)
		}
		for _, flag := range []string{"-migrate", "-compile", "-sync-diff", "-cpuprofile", "-fix", "-rename", "-extract-definition", "-inline-definition", "-validate-all", "-reference-lookup"} {
			if strings.Contains(got.stdout, "\n  "+flag+" ") {
				t.Errorf("-help lists %s, which the build leaves out", flag)
			}
		}
		if !strings.Contains(got.stdout, "\n  -query ") {
			t.Errorf("-help does not list -query, which the build keeps:\n%s", got.stdout)
		}
	})

	t.Run("repl", func(t *testing.T) {
		saved := filepath.Join(t.TempDir(), "out.sysml")
		got := runBinary(t, binary,
			"%help\n%print\n%save "+saved+"\n%query sysml:name=%22A%22\n%features A json\n", []string{model})
		if got.status != 0 {
			t.Fatalf("the prompt exited %d:\n%s%s", got.status, got.stdout, got.stderr)
		}
		out := got.stdout + got.stderr
		for _, cmd := range []string{"%print", "%save", "%query", "%import"} {
			if !strings.Contains(out, cmd+" ") {
				t.Errorf("%%help does not list %s:\n%s", cmd, out)
			}
			if strings.Contains(out, `unknown command "`+cmd+`"`) {
				t.Errorf("%s is an unknown command:\n%s", cmd, out)
			}
		}
		data, err := os.ReadFile(saved)
		if err != nil || !strings.Contains(string(data), "part def A") {
			t.Errorf("%%save wrote %v (%v), want the session model", data, err)
		}
		// The build leaves out only %features ... json: %features itself is
		// listed, and its help offers no json form.
		featuresHelp := out[strings.Index(out, "%features"):]
		if i := strings.Index(featuresHelp, "\n"); i >= 0 {
			featuresHelp = featuresHelp[:i]
		}
		if strings.Contains(featuresHelp, "json") {
			t.Errorf("%%features help offers json, which the build leaves out:\n%s", featuresHelp)
		}
	})
}
