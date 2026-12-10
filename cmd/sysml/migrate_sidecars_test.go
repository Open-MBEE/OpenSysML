package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var vehicleXMI = filepath.Join("..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi")

func absent(t *testing.T, what string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); err == nil {
			t.Errorf("%s left %s behind", what, filepath.Base(path))
		}
	}
}

// A migration whose model cannot be written leaves no report or results:
// they land only once the model has.
func TestMigrateUnwrittenModelLeavesNoSidecars(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	models := map[string]string{"model alone": simconfigXMI}
	withImages := filepath.Join(t.TempDir(), "documents.mdzip")
	if err := os.WriteFile(withImages, documentsMdzip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	models["model and images"] = withImages
	for name, model := range models {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "missing", "model.sysml")
			report, results := filepath.Join(dir, "report.json"), filepath.Join(dir, "results.json")
			res := runCommand(t, exec.Command(binary, model, "-migrate", "sysml", "-o", out, "-migration-report", report, "-migration-results", results))
			if res.status != 2 || !strings.Contains(res.stderr, "cannot write "+out) {
				t.Fatalf("exit %d:\n%s", res.status, res.stderr)
			}
			if strings.Contains(res.stderr, "wrote ") {
				t.Errorf("the failed run reports a file written:\n%s", res.stderr)
			}
			absent(t, "the failed run", report, results, filepath.Join(dir, "missing"))
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Errorf("the failed run left %d file(s) in %s: %v", len(entries), dir, err)
			}
		})
	}
}

// A report or results file that cannot be written fails the run before the
// model is: the model that was there stays, and the other sidecar is not written.
func TestMigrateUnwrittenSidecarLeavesTheModel(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	for _, failing := range []string{"-migration-report", "-migration-results"} {
		t.Run(failing, func(t *testing.T) {
			dir := t.TempDir()
			out := writeModel(t, dir, "model.sysml", "package Earlier;\n")
			report, results := filepath.Join(dir, "report.json"), filepath.Join(dir, "results.json")
			unwritable := filepath.Join(dir, "missing", "sidecar.json")
			if failing == "-migration-report" {
				report = unwritable
			} else {
				results = unwritable
			}
			res := runCommand(t, exec.Command(binary, simconfigXMI, "-migrate", "sysml", "-o", out, "-migration-report", report, "-migration-results", results))
			if res.status != 2 || !strings.Contains(res.stderr, "cannot write "+unwritable) {
				t.Fatalf("exit %d:\n%s", res.status, res.stderr)
			}
			if got, err := os.ReadFile(out); err != nil || string(got) != "package Earlier;\n" {
				t.Errorf("the failed run changed the model: %v\n%s", err, got)
			}
			absent(t, "the failed run", report, results)
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Errorf("the failed run left %d file(s) in %s: %v", len(entries), dir, err)
			}
		})
	}
}

// A failed migration over an earlier one's paths withdraws that run's report
// and results, which describe a model this run did not write; the model stays.
func TestMigrateFailedRerunWithdrawsEarlierSidecars(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	source, err := os.ReadFile(simconfigXMI)
	if err != nil {
		t.Fatal(err)
	}
	failures := map[string]struct {
		rerun func(xmi string, args []string) []string
		want  string
	}{
		"unparseable source": {func(xmi string, args []string) []string {
			if err := os.WriteFile(xmi, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			return args
		}, "parsing XMI"},
		"unreadable source": {func(xmi string, args []string) []string {
			if err := os.Remove(xmi); err != nil {
				t.Fatal(err)
			}
			return args
		}, "no such file"},
		"unknown format": {func(_ string, args []string) []string {
			args[2] = "nonsense"
			return args
		}, "nonsense"},
		"refused flags": {func(_ string, args []string) []string {
			return append(args, "-query", "x")
		}, "mutually exclusive"},
		"a second model": {func(xmi string, args []string) []string {
			return append(args, xmi)
		}, "one SysML v1 model per run"},
	}
	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			xmi := writeModel(t, dir, "source.xmi", string(source))
			out := filepath.Join(dir, "model.sysml")
			report, results := filepath.Join(dir, "report.json"), filepath.Join(dir, "results.json")
			args := []string{xmi, "-migrate", "sysml", "-o", out, "-migration-report", report, "-migration-results", results}
			run(t, binary, args...)
			model, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			for _, sidecar := range []string{report, results} {
				if _, err := os.Stat(sidecar); err != nil {
					t.Fatalf("the first run did not write %s: %v", filepath.Base(sidecar), err)
				}
			}

			res := runCommand(t, exec.Command(binary, failure.rerun(xmi, args)...))
			if res.status != 2 || !strings.Contains(res.stderr, failure.want) {
				t.Fatalf("exit %d:\n%s", res.status, res.stderr)
			}
			absent(t, "the failed rerun", report, results)
			if got, err := os.ReadFile(out); err != nil || string(got) != string(model) {
				t.Errorf("the failed rerun changed the model: %v", err)
			}
		})
	}
}

// Withdrawing removes no file the run reads or writes otherwise, and keeps
// a link, removing what it points at.
func TestMigrateWithdrawsOnlySidecars(t *testing.T) {
	needs(t, v1Feature)
	binary := buildCLI(t)
	source, err := os.ReadFile(vehicleXMI)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"-migration-report", "-migration-results"} {
		for _, named := range []string{"input", "output", "layout"} {
			t.Run(flag+" over the "+named, func(t *testing.T) {
				dir := t.TempDir()
				xmi := writeModel(t, dir, "source.xmi", string(source))
				out := writeModel(t, dir, "model.sysml", "package Earlier;\n")
				layout := writeModel(t, dir, "layout.json", "{}\n")
				kept := map[string]string{"input": xmi, "output": out, "layout": layout}[named]
				before, err := os.ReadFile(kept)
				if err != nil {
					t.Fatal(err)
				}
				// A missing second model fails the run after the flags are read and before any is checked.
				res := runCommand(t, exec.Command(binary, xmi, filepath.Join(dir, "absent.xmi"), "-migrate", "sysml", "-o", out, "-layout", layout, flag, kept))
				if res.status != 2 {
					t.Fatalf("exit %d:\n%s", res.status, res.stderr)
				}
				if after, err := os.ReadFile(kept); err != nil || string(after) != string(before) {
					t.Errorf("the failed run removed or changed the %s: %v", named, err)
				}
			})
		}
	}

	keeps := func(t *testing.T, what, kept string, cmd *exec.Cmd) {
		t.Helper()
		before, err := os.ReadFile(kept)
		if err != nil {
			t.Fatal(err)
		}
		if res := runCommand(t, cmd); res.status == 0 {
			t.Fatalf("the run held:\n%s", res.stderr)
		}
		if after, err := os.ReadFile(kept); err != nil || string(after) != string(before) {
			t.Errorf("the failed run removed or changed %s: %v", what, err)
		}
	}
	for _, flag := range []string{"-migration-report", "-migration-results"} {
		t.Run(flag+" over the model on standard input", func(t *testing.T) {
			dir := t.TempDir()
			xmi := writeModel(t, dir, "source.xmi", string(source))
			stdin, err := os.Open(xmi)
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			cmd := exec.Command(binary, "-", "-from", "xmi", "-migrate", "sysml", "-o", filepath.Join(dir, "missing", "model.sysml"), flag, xmi)
			cmd.Stdin = stdin
			keeps(t, "the model on standard input", xmi, cmd)
		})
		t.Run(flag+" over the archive of the input", func(t *testing.T) {
			dir := t.TempDir()
			archive := writeModel(t, dir, "project.kpar", "not an archive\n")
			keeps(t, "the archive", archive, exec.Command(binary, filepath.Join(archive, "source.xmi"), "-migrate", "sysml", "-o", filepath.Join(dir, "model.sysml"), flag, archive))
		})
		for _, named := range []string{"named", "beside the model"} {
			t.Run(flag+" over the sync state "+named, func(t *testing.T) {
				needs(t, syncFeature)
				dir := t.TempDir()
				xmi := writeModel(t, dir, "source.xmi", string(source))
				args := []string{xmi, "-migrate", "ttl", "-o", "flexo://proj-1/main"}
				state := writeModel(t, dir, "source.xmi.sync.json", "{}\n")
				if named == "named" {
					state = writeModel(t, dir, "state.json", "{}\n")
					args = append(args, "-sync-state", state)
				}
				keeps(t, "the sync state", state, exec.Command(binary, append(args, flag, state)...))
			})
		}
	}

	t.Run("the sync state named for a model on standard input", func(t *testing.T) {
		needs(t, syncFeature)
		dir := t.TempDir()
		state := writeModel(t, dir, "state.json", "{}\n")
		cmd := exec.Command(binary, "-", "-from", "xmi", "-migrate", "ttl", "-o", "flexo://proj-1/main", "-sync-state", state, "-migration-report", state)
		cmd.Stdin = strings.NewReader(string(source))
		keeps(t, "the sync state", state, cmd)
	})

	t.Run("a report where a push with -sync-state keeps no state", func(t *testing.T) {
		needs(t, syncFeature)
		dir := t.TempDir()
		xmi := writeModel(t, dir, "source.xmi", string(source))
		report := writeModel(t, dir, "source.xmi.sync.json", "{}\n")
		res := runCommand(t, exec.Command(binary, xmi, filepath.Join(dir, "absent.xmi"), "-migrate", "ttl", "-o", "flexo://proj-1/main",
			"-sync-state", filepath.Join(dir, "state.json"), "-migration-report", report))
		if res.status != 2 {
			t.Fatalf("exit %d:\n%s", res.status, res.stderr)
		}
		absent(t, "the failed run", report)
	})

	t.Run("keeping its permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows files carry no permission bits to keep")
		}
		dir := t.TempDir()
		xmi := writeModel(t, dir, "source.xmi", string(source))
		report := writeModel(t, dir, "report.json", "{}\n")
		if err := os.Chmod(report, 0o600); err != nil {
			t.Fatal(err)
		}
		run(t, binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "model.sysml"), "-migration-report", report)
		if info, err := os.Stat(report); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the rerun's report is not as private as the one it replaced: %v, %v", info.Mode().Perm(), err)
		}
	})

	t.Run("through a link", func(t *testing.T) {
		dir := t.TempDir()
		xmi := writeModel(t, dir, "source.xmi", string(source))
		target := writeModel(t, dir, "earlier-report.json", "{}\n")
		link := symlinkTo(t, dir, "report.json", target)
		res := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "missing", "model.sysml"), "-migration-report", link))
		if res.status != 2 {
			t.Fatalf("exit %d:\n%s", res.status, res.stderr)
		}
		absent(t, "the failed run", target)
		if _, err := os.Lstat(link); err != nil {
			t.Errorf("the failed run removed the link: %v", err)
		}
		run(t, binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "model.sysml"), "-migration-report", link)
		if body, err := os.ReadFile(target); err != nil || !strings.Contains(string(body), `"entries"`) {
			t.Errorf("the report is not written through the link: %v\n%s", err, body)
		}
	})

	t.Run("in a directory that takes no change", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes to a read-only directory")
		}
		dir := t.TempDir()
		xmi := writeModel(t, dir, "source.xmi", string(source))
		kept := filepath.Join(dir, "kept")
		if err := os.Mkdir(kept, 0o755); err != nil {
			t.Fatal(err)
		}
		report := writeModel(t, kept, "report.json", "{}\n")
		if err := os.Chmod(kept, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(kept, 0o755) })
		res := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "missing", "model.sysml"), "-migration-report", report))
		if res.status != 2 || !strings.Contains(res.stderr, "cannot write") {
			t.Fatalf("exit %d:\n%s", res.status, res.stderr)
		}
		if body, err := os.ReadFile(report); err != nil || len(body) != 0 {
			t.Errorf("the failed run did not empty the earlier report: %v\n%s", err, body)
		}
		run(t, binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "model.sysml"), "-migration-report", report)
		if body, err := os.ReadFile(report); err != nil || !strings.Contains(string(body), `"entries"`) {
			t.Errorf("the report is not written in place: %v\n%s", err, body)
		}
	})

	t.Run("a report that is not a file", func(t *testing.T) {
		dir := t.TempDir()
		xmi := writeModel(t, dir, "source.xmi", string(source))
		res := runCommand(t, exec.Command(binary, xmi, "-migrate", "sysml", "-o", filepath.Join(dir, "model.sysml"), "-migration-report", os.DevNull))
		if res.status != 0 || !strings.Contains(res.stderr, "wrote "+os.DevNull) {
			t.Fatalf("exit %d:\n%s", res.status, res.stderr)
		}
		if _, err := os.Stat(os.DevNull); err != nil {
			t.Errorf("the run removed %s: %v", os.DevNull, err)
		}
	})
}
