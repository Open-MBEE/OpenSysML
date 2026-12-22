package hideo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/subprocess"
)

const (
	// PinPath is the script every fetch of the suite sources its pin from.
	PinPath = "scripts/hideo-suite-pin.sh"
	// DefaultRoot is where scripts/download-hideo-suite.sh checks the suite out.
	DefaultRoot = "build/hideo-suite"
	// RequireEnv makes an absent checkout a failure instead of a skip.
	RequireEnv = "OPENSYSML_REQUIRE_HIDEO_SUITE"
	// The script's variables; an environment value overrides each for the
	// downloader, so it overrides here too.
	RepositoryEnv = "HIDEO_SUITE_REPO"
	CommitEnv     = "HIDEO_SUITE_COMMIT"
)

// Pin is the suite's identity as scripts/hideo-suite-pin.sh records it.
type Pin struct {
	Repository string
	Commit     string
}

var (
	pinRepositoryRe = regexp.MustCompile(`HIDEO_SUITE_REPO="\$\{HIDEO_SUITE_REPO:-([^}"]+)\}"`)
	pinCommitRe     = regexp.MustCompile(`HIDEO_SUITE_COMMIT="\$\{HIDEO_SUITE_COMMIT:-([^}"]+)\}"`)
	commitRe        = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ReadPin resolves the pin as the script does: its defaults under the
// repository root, each replaced by its environment variable when set.
func ReadPin(repo string) (Pin, error) {
	content, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(PinPath))) // #nosec G304 -- the pin is at a fixed path in this repository
	if err != nil {
		return Pin{}, fmt.Errorf("read %s: %w", PinPath, err)
	}
	repository, commit := pinRepositoryRe.FindSubmatch(content), pinCommitRe.FindSubmatch(content)
	if repository == nil || commit == nil {
		return Pin{}, fmt.Errorf("%s pins no %s/%s", PinPath, RepositoryEnv, CommitEnv)
	}
	pin := Pin{Repository: string(repository[1]), Commit: string(commit[1])}
	if v := os.Getenv(RepositoryEnv); v != "" {
		pin.Repository = v
	}
	if v := os.Getenv(CommitEnv); v != "" {
		pin.Commit = v
	}
	if !commitRe.MatchString(pin.Commit) {
		return Pin{}, fmt.Errorf("%s=%q is not a full lowercase commit id", CommitEnv, pin.Commit)
	}
	return pin, nil
}

// Required reports whether an absent checkout must fail rather than skip.
func Required() bool {
	return testgate.Required(RequireEnv)
}

// provisioned are the untracked entries a checkout is expected to hold: the two that
// scripts/download-hideo-suite.sh leaves, and the lock file Execute's `uv sync` writes.
var provisioned = map[string]bool{".hideo-suite-pin": true, mdkLink: true, pythonDir + "/uv.lock": true}

// Verify refuses a checkout that is not the pinned commit with its tracked files
// untouched and no file of its own added, before anything in it is run.
func (p Pin) Verify(dir string) error {
	head, err := git(dir, "rev-parse", "HEAD^{commit}")
	if err != nil {
		return err
	}
	if head != p.Commit {
		return fmt.Errorf("%s is at commit %s, not the pinned %s; re-run ./scripts/download-hideo-suite.sh", dir, head, p.Commit)
	}
	status, err := git(dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	var changed, added []string
	for _, line := range strings.Split(status, "\n") {
		name, untracked := strings.CutPrefix(line, "?? ")
		switch {
		case line == "" || untracked && provisioned[strings.TrimSuffix(name, "/")]:
		case untracked:
			added = append(added, line)
		default:
			changed = append(changed, line)
		}
	}
	if len(changed) > 0 {
		return fmt.Errorf("%s has modified tracked files, so it is not the pinned suite; re-run ./scripts/download-hideo-suite.sh --force:\n%s", dir, strings.Join(changed, "\n"))
	}
	if len(added) > 0 {
		return fmt.Errorf("%s has untracked files the suites would read, so it is not the pinned suite; re-run ./scripts/download-hideo-suite.sh --force:\n%s", dir, strings.Join(added, "\n"))
	}
	return nil
}

// measured are the paths of the suite an outcome depends on: the cases and the models they
// read, the two readers that are run, and the runner whose commands the ratchet mirrors.
var measured = []string{suiteDir + "/data", pythonDir, goDir, suiteDir + "/run-all.sh"}

// Behind fetches the suite's default branch into the checkout at dir, changing no tracked file,
// and lists the measured paths in which its head differs from the pin.
func (p Pin) Behind(dir string) (head string, changed []string, err error) {
	if _, err := git(dir, "fetch", "--quiet", "--depth", "1", p.Repository, "HEAD"); err != nil {
		return "", nil, err
	}
	if head, err = git(dir, "rev-parse", "FETCH_HEAD^{commit}"); err != nil || head == p.Commit {
		return head, nil, err
	}
	names, err := git(dir, append([]string{"diff", "--name-only", p.Commit, head, "--"}, measured...)...)
	if err != nil {
		return "", nil, err
	}
	if names != "" {
		changed = strings.Split(names, "\n")
	}
	return head, changed, nil
}

// gitTimeout and maxGitAnswer bound one git query about the suite's checkout.
const (
	gitTimeout   = 5 * time.Minute
	maxGitAnswer = 16 << 20
)

func git(dir string, args ...string) (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", fmt.Errorf("git not found on PATH: %w", err)
	}
	out, _, err := subprocess.Output(gitTimeout, maxGitAnswer, path, append([]string{"-C", dir}, args...)...)
	if err != nil {
		return "", fmt.Errorf("git -C %s %s: %w", dir, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}
