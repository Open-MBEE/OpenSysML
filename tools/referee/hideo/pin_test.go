package hideo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
)

func TestReadPinReadsTheCommittedScript(t *testing.T) {
	root, err := repo.Choose("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(RepositoryEnv, "")
	t.Setenv(CommitEnv, "")
	pin, err := ReadPin(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(pin.Repository, "hideo67/sysmlv2-tests.git") {
		t.Errorf("repository = %q", pin.Repository)
	}
	committed, err := ReadBaseline(filepath.Join(root, filepath.FromSlash(BaselinePath)))
	if err != nil {
		t.Fatal(err)
	}
	if committed.Pin != pin {
		t.Errorf("%s was measured at %+v, %s pins %+v: re-record with -update", BaselinePath, committed.Pin, PinPath, pin)
	}
	if err := CheckDocTable(filepath.Join(root, filepath.FromSlash(DocPath)), committed); err != nil {
		t.Error(err)
	}
	doc, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(DocPath)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), pin.Commit) {
		t.Errorf("%s does not name the pinned commit %s", DocPath, pin.Commit)
	}
}

func TestReadPinTakesTheEnvironmentAndRefusesAShortCommit(t *testing.T) {
	root, err := repo.Choose("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(RepositoryEnv, testPin.Repository)
	t.Setenv(CommitEnv, testPin.Commit)
	if pin, err := ReadPin(root); err != nil || pin != testPin {
		t.Errorf("pin = %+v, %v", pin, err)
	}
	t.Setenv(CommitEnv, "99eae49")
	if _, err := ReadPin(root); err == nil {
		t.Error("an abbreviated commit was accepted")
	}
}

func TestVerifyRefusesAnotherCommitAndAModifiedTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	file := filepath.Join(dir, "case.json")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("init", "--quiet")
	run("add", "case.json")
	run("-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "c")
	pin := Pin{Repository: testPin.Repository, Commit: run("rev-parse", "HEAD")}
	if err := pin.Verify(dir); err != nil {
		t.Fatal(err)
	}
	if err := testPin.Verify(dir); err == nil || !strings.Contains(err.Error(), "not the pinned") {
		t.Errorf("another commit: %v", err)
	}
	if err := os.WriteFile(file, []byte("{\"edited\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pin.Verify(dir); err == nil || !strings.Contains(err.Error(), "modified tracked files") {
		t.Errorf("a modified tree: %v", err)
	}
}

// An untracked file is one the suites' go test and pytest would discover, so it is refused;
// what the download script and a run leave, and what the suite ignores, are not.
func TestVerifyRefusesAnUntrackedFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(ResultsDir+"/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("init", "--quiet")
	run("add", ".gitignore")
	run("-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "c")
	pin := Pin{Repository: testPin.Repository, Commit: run("rev-parse", "HEAD")}
	write(".hideo-suite-pin")
	write(ResultsDir + "/parse.csv")
	write(pythonDir + "/uv.lock")
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, mdkLink)); err != nil {
		t.Fatal(err)
	}
	if err := pin.Verify(dir); err != nil {
		t.Fatalf("a provisioned checkout with results is refused: %v", err)
	}
	write(goDir + "/extra_test.go")
	if err := pin.Verify(dir); err == nil || !strings.Contains(err.Error(), "untracked files") || !strings.Contains(err.Error(), "extra_test.go") {
		t.Errorf("an untracked test file: %v", err)
	}
}

// A head that moved only outside the measured paths leaves the pin current; one that
// added a case or changed a reader names what changed.
func TestBehindNamesTheMeasuredPathsTheHeadMoved(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	upstream, checkout := t.TempDir(), t.TempDir()
	commit := func(name string) string {
		t.Helper()
		path := filepath.Join(upstream, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", name}} {
			if _, err := git(upstream, args...); err != nil {
				t.Fatal(err)
			}
		}
		head, err := git(upstream, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return head
	}
	if _, err := git(upstream, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	pin := Pin{Repository: upstream, Commit: commit(suiteDir + "/data/cases/B20.json")}
	for _, args := range [][]string{{"init", "--quiet"}, {"fetch", "--quiet", "--depth", "1", upstream, pin.Commit}, {"checkout", "--quiet", "FETCH_HEAD"}} {
		if _, err := git(checkout, args...); err != nil {
			t.Fatal(err)
		}
	}
	if head, changed, err := pin.Behind(checkout); err != nil || head != pin.Commit || len(changed) != 0 {
		t.Errorf("at the head: %s, %v, %v", head, changed, err)
	}
	snapshot := commit(suiteDir + "/report-all-SNAPSHOT.md")
	if head, changed, err := pin.Behind(checkout); err != nil || head != snapshot || len(changed) != 0 {
		t.Errorf("a head that moved a snapshot: %s, %v, %v", head, changed, err)
	}
	commit(suiteDir + "/data/cases/B21.json")
	moved := commit(pythonDir + "/test_matrices.py")
	head, changed, err := pin.Behind(checkout)
	if want := []string{suiteDir + "/data/cases/B21.json", pythonDir + "/test_matrices.py"}; err != nil || head != moved || !slices.Equal(changed, want) {
		t.Errorf("a head with a new case and a changed reader: %s, %v, %v", head, changed, err)
	}
	if err := pin.Verify(checkout); err != nil {
		t.Errorf("the fetch left the checkout other than the pin: %v", err)
	}
}
