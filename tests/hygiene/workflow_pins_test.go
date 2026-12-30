package hygiene

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestWorkflowsUseOnePinPerAction fails when two steps pin one action at different commits,
// or a step names an action by anything but a full commit with its release in a comment.
func TestWorkflowsUseOnePinPerAction(t *testing.T) {
	uses := regexp.MustCompile(`(?m)^\s*(?:-\s+)?uses:\s+(\S+)(.*)$`)
	pinned := regexp.MustCompile(`^([^@]+)@([0-9a-f]{40})$`)
	type pin struct{ commit, where string }
	first := map[string]pin{}
	steps := 0
	for _, path := range ciConfigFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range uses.FindAllStringSubmatch(string(raw), -1) {
			if strings.HasPrefix(match[1], "./") {
				continue
			}
			steps++
			parts := pinned.FindStringSubmatch(match[1])
			if parts == nil || !regexp.MustCompile(`^\s+# v\d`).MatchString(match[2]) {
				t.Errorf("%s uses %s%s; pin a full commit and name its release in a comment", path, match[1], match[2])
				continue
			}
			// actions/cache, actions/cache/restore and actions/cache/save are one repository.
			repo := strings.Join(strings.SplitN(parts[1], "/", 3)[:2], "/")
			if seen, ok := first[repo]; !ok {
				first[repo] = pin{parts[2], path}
			} else if seen.commit != parts[2] {
				t.Errorf("%s pins %s at %s, %s pins it at %s", path, repo, parts[2], seen.where, seen.commit)
			}
		}
	}
	if steps < 100 {
		t.Fatalf("found only %d action steps", steps)
	}
}

// TestWorkflowsNameTheirRunnerImage fails on a job that runs on ubuntu-latest, a label
// whose image moves and which the runner pin of ci/config.example.json forbids.
func TestWorkflowsNameTheirRunnerImage(t *testing.T) {
	raw, err := os.ReadFile("../../ci/config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		RunnerPin struct{ File, Require, Forbid string } `json:"runner_pin"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	forbid, require := config.RunnerPin.Forbid, config.RunnerPin.Require
	if forbid == "" || require == "" {
		t.Fatalf("ci/config.example.json no longer states the runner pin: %+v", config.RunnerPin)
	}
	files := ciConfigFiles(t)
	if !slices.Contains(files, "../../"+config.RunnerPin.File) {
		t.Fatalf("the runner pin names %s, which is not a workflow", config.RunnerPin.File)
	}
	for _, path := range files {
		if !strings.Contains(path, ".github/") {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(text), "\n") {
			if code, _, _ := strings.Cut(line, " #"); !strings.HasPrefix(strings.TrimSpace(line), "#") && strings.Contains(code, forbid) {
				t.Errorf("%s:%d names %s; name the image, %s", path, i+1, forbid, require)
			}
		}
	}
}
