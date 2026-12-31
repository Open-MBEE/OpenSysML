package reposync

import (
	"context"
	"errors"
	"fmt"
)

// Target is one project's change set with the branch that takes it.
type Target struct {
	Repo Committer
	Set  *ChangeSet
}

// Preflighter is a branch that can tell, without writing, that a commit would
// be refused: its head moved since the change set was computed.
type Preflighter interface {
	Preflight(ctx context.Context) error
}

// ScopeError names the project a run over several stopped at. Results holds what each target took,
// in order: nothing when the run was refused before the first write.
type ScopeError struct {
	Scope   Scope
	Results []*Result
	Err     error
}

func (e *ScopeError) Error() string { return fmt.Sprintf("%s: %v", e.Scope, e.Err) }

func (e *ScopeError) Unwrap() error { return e.Err }

// ApplyAll writes each project's change set to its own branch, once every set is appliable and no
// branch has moved. A branch that then refuses its commit stops the run, the rest unsent.
func ApplyAll(ctx context.Context, targets []Target, opts ApplyOptions) ([]*Result, error) {
	var refused []error
	for _, target := range targets {
		if err := preflight(ctx, target); err != nil {
			refused = append(refused, &ScopeError{Scope: target.Set.Scope, Err: err})
		}
	}
	if len(refused) > 0 {
		return nil, errors.Join(refused...)
	}
	results := make([]*Result, 0, len(targets))
	for i, target := range targets {
		result, err := Apply(ctx, target.Repo, target.Set, opts)
		results = append(results, result)
		if err != nil {
			for _, unsent := range targets[i+1:] {
				results = append(results, &Result{Pending: unsent.Set.Changes})
			}
			return results, &ScopeError{Scope: target.Set.Scope, Results: results, Err: err}
		}
	}
	return results, nil
}

func preflight(ctx context.Context, target Target) error {
	if err := target.Set.Appliable(); err != nil {
		return err
	}
	if _, err := elementChanges(target.Set); err != nil {
		return err
	}
	if repo, ok := target.Repo.(Preflighter); ok {
		return repo.Preflight(ctx)
	}
	return nil
}
