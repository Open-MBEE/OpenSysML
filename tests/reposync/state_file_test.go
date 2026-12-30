package reposync_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
)

func stateFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.sync.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStateFileOfOneProjectKeepsItsForm(t *testing.T) {
	t.Parallel()
	const single = "{\n  \"projectId\": \"proj-1\",\n  \"branch\": \"main\",\n  \"lastSeenCommit\": \"c0ffee\"\n}\n"
	path := stateFile(t, single)
	file, err := reposync.LoadStateFile(path)
	if err != nil {
		t.Fatal(err)
	}
	states, err := file.Of(reposync.Scope{ProjectID: "proj-1", Branch: "main"})
	if err != nil || states[0] == nil || states[0].LastSeenCommit != "c0ffee" {
		t.Fatalf("record %+v, %v", states, err)
	}
	file.Record(states[0])
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != single {
		t.Errorf("saved as\n%s", got)
	}
}

func TestStateFileGrowsToAProjectsList(t *testing.T) {
	t.Parallel()
	path := stateFile(t, `{"projectId":"a","branch":"main","lastSeenCommit":"c1"}`)
	file, err := reposync.LoadStateFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := reposync.Scope{ProjectID: "a", Branch: "main"}, reposync.Scope{ProjectID: "b", Branch: "dev"}
	states, err := file.Of(a, b)
	if err != nil || states[0] == nil || states[0].LastSeenCommit != "c1" || states[1] != nil {
		t.Fatalf("records %+v, %v", states, err)
	}
	file.Record(&reposync.State{ProjectID: "b", Branch: "dev", LastSeenCommit: "c2"})
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	const want = `{
  "projects": [
    {
      "projectId": "a",
      "branch": "main",
      "lastSeenCommit": "c1"
    },
    {
      "projectId": "b",
      "branch": "dev",
      "lastSeenCommit": "c2"
    }
  ]
}
`
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Errorf("saved as\n%s", got)
	}
	if _, err := reposync.LoadState(path); err == nil {
		t.Error("a list of projects was read as the state of one")
	}
	// A sync of one of its projects reads its own record and keeps the others.
	if file, err = reposync.LoadStateFile(path); err != nil {
		t.Fatal(err)
	}
	if states, err = file.Of(b); err != nil || states[0].LastSeenCommit != "c2" || len(file.Projects) != 2 {
		t.Errorf("records %+v of %d, %v", states, len(file.Projects), err)
	}
	if states, err = file.Of(reposync.Scope{ProjectID: "new"}); err != nil || states[0] != nil {
		t.Errorf("a project no sync has seen: %+v, %v", states, err)
	}
}

func TestStateFileRefuses(t *testing.T) {
	t.Parallel()
	a, b := reposync.Scope{ProjectID: "a", Branch: "main"}, reposync.Scope{ProjectID: "b", Branch: "main"}
	for _, tc := range []struct {
		name, content, want string
		scopes              []reposync.Scope
	}{
		{"a project the model does not hold", `{"projectId":"c"}`, "pins project c", []reposync.Scope{a, b}},
		{"another single project", `{"projectId":"c"}`, "pins project c", []reposync.Scope{a}},
		{"no project under several", `{"projectId":"","lastSeenCommit":"c1"}`, "names no project", []reposync.Scope{a, b}},
		{"another branch in a list", `{"projects":[{"projectId":"a","branch":"dev"},{"projectId":"b"}]}`, "two branches", []reposync.Scope{a, b}},
		{"an org named on one side only", `{"projects":[{"org":"o","projectId":"a"},{"projectId":"b"}]}`, "pins", []reposync.Scope{a, b}},
		{"a project listed twice", `{"projects":[{"projectId":"a"},{"projectId":"a"}]}`, "twice", []reposync.Scope{a}},
		{"a listed entry without a project", `{"projects":[{"projectId":"a"},{}]}`, "names no project", []reposync.Scope{a}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file, err := reposync.LoadStateFile(stateFile(t, tc.content))
			if err == nil {
				_, err = file.Of(tc.scopes...)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("refused with %v, want %q", err, tc.want)
			}
		})
	}
}
