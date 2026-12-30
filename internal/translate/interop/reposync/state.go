package reposync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
)

// State is the sync tool's record of what a sync last saw. Commit ids are tool
// state, never model content: they live in this JSON file — <model>.sync.json
// beside the model by default — and are never written into the notation.
type State struct {
	Org            string `json:"org,omitempty"`
	ProjectID      string `json:"projectId"`
	Branch         string `json:"branch,omitempty"`
	LastSeenCommit string `json:"lastSeenCommit,omitempty"`
}

// StatePath is the default state file for a model: its path with .sync.json
// appended, so two models beside each other keep separate sync state.
func StatePath(modelPath string) string { return modelPath + ".sync.json" }

// LoadState reads a state file, returning nil without error when the file does
// not exist yet: a first sync has no last-seen commit.
func LoadState(path string) (*State, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the user names their own sync state file
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stored storedState
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if len(stored.Projects) > 0 {
		return nil, fmt.Errorf("%s records the sync of several projects, not of one", path)
	}
	return &stored.State, nil
}

// Save writes the state file.
func (s *State) Save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// ErrIncompleteApply refuses to advance the state past an apply that left
// changes unapplied: no single commit then describes what the branch holds.
var ErrIncompleteApply = errors.New("the apply did not complete, so the last-seen commit stays where it was")

// Advance records a completed apply's last commit as last seen; an apply that
// wrote nothing leaves the state as it was.
func (s *State) Advance(result *Result) error {
	if !result.Complete() {
		return ErrIncompleteApply
	}
	if commit := result.LastCommit(); commit != "" {
		s.LastSeenCommit = commit
	}
	return nil
}

// Scope returns the scope the state pins the sync to.
func (s *State) Scope() Scope {
	return Scope{Org: s.Org, ProjectID: s.ProjectID, Branch: s.Branch}
}

// Check refuses a state that pins the sync to a different project or branch
// than the document's own scope: that would sync one element against two
// branches at once.
func (s *State) Check(scope Scope) error {
	if scope.IsZero() {
		return nil
	}
	if s.ProjectID != "" && scope.ProjectID != "" && !s.Scope().sameProject(scope) {
		return fmt.Errorf("the sync state pins %s but the document is scoped to %s", s.Scope(), scope)
	}
	if s.Branch != "" && scope.Branch != "" && s.Branch != scope.Branch {
		return fmt.Errorf("%w: the sync state pins branch %q but the document names branch %q", ErrTwoBranches, s.Branch, scope.Branch)
	}
	return nil
}

// StateFile is a state file's content, one record per project a model's syncs have seen: a single
// one is written as that State alone, more as a "projects" list.
type StateFile struct {
	Projects []*State
}

// storedState reads both forms of a state file.
type storedState struct {
	State
	Projects []*State `json:"projects"`
}

// LoadStateFile reads a state file in either form; one that does not exist yet
// holds no record.
func LoadStateFile(path string) (*StateFile, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the user names their own sync state file
	if os.IsNotExist(err) {
		return &StateFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	var stored storedState
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if len(stored.Projects) == 0 {
		return &StateFile{Projects: []*State{&stored.State}}, nil
	}
	for i, state := range stored.Projects {
		if state == nil || state.ProjectID == "" {
			return nil, fmt.Errorf("decode %s: entry %d of its projects names no project", path, i+1)
		}
		for _, other := range stored.Projects[:i] {
			if other.Scope().sameProject(state.Scope()) {
				return nil, fmt.Errorf("decode %s: its projects list names project %s twice", path, state.ProjectID)
			}
		}
	}
	return &StateFile{Projects: stored.Projects}, nil
}

// Of finds the record of each scope a sync covers, nil for a project no sync has seen. A file of one
// project refuses a sync that does not cover it; a list keeps the projects a sync leaves out.
func (f *StateFile) Of(scopes ...Scope) ([]*State, error) {
	found := make([]*State, len(scopes))
	matched := false
	for i, scope := range scopes {
		for _, state := range f.Projects {
			at := state.Scope()
			switch {
			case len(scopes) == 1 && len(f.Projects) == 1, at.sameProject(scope):
			case at.ProjectID == scope.ProjectID && (at.Org == "" || scope.Org == ""):
				// The same project, or another org's of the same id: never guess.
			default:
				continue
			}
			if err := state.Check(scope); err != nil {
				return nil, err
			}
			found[i], matched = state, true
		}
	}
	if len(f.Projects) == 1 && !matched {
		if f.Projects[0].ProjectID == "" {
			return nil, errors.New("the sync state names no project, and the document is scoped to more than one")
		}
		return nil, fmt.Errorf("the sync state pins %s, which the document does not hold", f.Projects[0].Scope())
	}
	return found, nil
}

// Record adds a project's record, unless the file already holds it.
func (f *StateFile) Record(state *State) {
	if !slices.Contains(f.Projects, state) {
		f.Projects = append(f.Projects, state)
	}
}

// Save writes the state file: a single record in the form Save on it writes.
func (f *StateFile) Save(path string) error {
	if len(f.Projects) == 1 {
		return f.Projects[0].Save(path)
	}
	data, err := json.MarshalIndent(struct {
		Projects []*State `json:"projects"`
	}{f.Projects}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}
