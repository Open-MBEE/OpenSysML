package reposync_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// guardedRepository is a fake branch that can tell before a write that its head moved.
type guardedRepository struct {
	*fakeRepository
	moved error
}

func (g *guardedRepository) Preflight(context.Context) error { return g.moved }

func targetOf(t *testing.T, project string, repo reposync.Committer, held *rdf.Graph) reposync.Target {
	t.Helper()
	local := graphFrom([]rdf.Triple{
		{Subject: rdf.IRI(rdf.Element + project), Predicate: rdf.IRI(rdf.RDFType), Object: rdf.IRI(rdf.SysML + "Package")},
		{Subject: rdf.IRI(rdf.Element + project), Predicate: rdf.IRI(rdf.SysML + "declaredName"), Object: rdf.String(project)},
		{Subject: rdf.IRI(rdf.Element + project), Predicate: rdf.IRI(rdf.OpenSysML + "projectId"), Object: rdf.String(project)},
	})
	if held == nil {
		held = local
	}
	return reposync.Target{Repo: repo, Set: diffOf(t, local, held, reposync.Options{})}
}

func TestApplyAllCommitsEachChangedProjectOnce(t *testing.T) {
	t.Parallel()
	a, b, same := newFakeRepository(nil), newFakeRepository(nil), newFakeRepository(nil)
	results, err := reposync.ApplyAll(context.Background(), []reposync.Target{
		targetOf(t, "a", a, rdf.NewGraph()), targetOf(t, "b", b, rdf.NewGraph()), targetOf(t, "same", same, nil),
	}, reposync.ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.commits) != 1 || len(b.commits) != 1 || len(same.commits) != 0 {
		t.Errorf("commits %d, %d and %d, want 1, 1 and none for the unchanged project", len(a.commits), len(b.commits), len(same.commits))
	}
	if len(results) != 3 || results[0].LastCommit() != "c1" || results[1].LastCommit() != "c1" || !results[2].Complete() || results[2].LastCommit() != "" {
		t.Errorf("results %+v", results)
	}
}

func TestApplyAllWritesNothingUnlessEveryProjectCanBeWritten(t *testing.T) {
	t.Parallel()
	moved := errors.New("the head moved")
	for _, tc := range []struct {
		name   string
		second func(t *testing.T, repo *fakeRepository) reposync.Target
		check  func(error) bool
	}{
		{"conflict", func(t *testing.T, repo *fakeRepository) reposync.Target {
			target := targetOf(t, "b", repo, rdf.NewGraph())
			target.Set.Refuse(reposync.Change{ID: "b", Conflict: reposync.ConflictViewExit})
			return target
		}, func(err error) bool {
			var refused *reposync.NotAppliableError
			return errors.As(err, &refused) && refused.ViewExits == 1
		}},
		{"moved head", func(t *testing.T, repo *fakeRepository) reposync.Target {
			return targetOf(t, "b", &guardedRepository{repo, moved}, rdf.NewGraph())
		}, func(err error) bool { return errors.Is(err, moved) }},
		{"moved head of an unchanged project", func(t *testing.T, repo *fakeRepository) reposync.Target {
			return targetOf(t, "b", &guardedRepository{repo, moved}, nil)
		}, func(err error) bool { return errors.Is(err, moved) }},
		{"change without content", func(t *testing.T, repo *fakeRepository) reposync.Target {
			target := targetOf(t, "b", repo, rdf.NewGraph())
			target.Set.Changes[0].Content = nil
			return target
		}, func(err error) bool {
			var unwritable *reposync.UnwritableChangeError
			return errors.As(err, &unwritable)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, b := newFakeRepository(nil), newFakeRepository(nil)
			results, err := reposync.ApplyAll(context.Background(), []reposync.Target{
				targetOf(t, "a", a, rdf.NewGraph()), tc.second(t, b),
			}, reposync.ApplyOptions{})
			var at *reposync.ScopeError
			if !tc.check(err) || !errors.As(err, &at) || at.Scope.ProjectID != "b" {
				t.Errorf("refused with %v", err)
			}
			if len(a.commits)+len(b.commits) != 0 || results != nil {
				t.Errorf("a refused run wrote %d and %d commit(s), results %v", len(a.commits), len(b.commits), results)
			}
		})
	}
}

// A branch that refuses its commit once others were written leaves the rest unsent.
func TestApplyAllReportsWhereItStopped(t *testing.T) {
	t.Parallel()
	a, b, c := newFakeRepository(nil), newFakeRepository(nil), newFakeRepository(nil)
	b.failAt = 1
	results, err := reposync.ApplyAll(context.Background(), []reposync.Target{
		targetOf(t, "a", a, rdf.NewGraph()), targetOf(t, "b", b, rdf.NewGraph()), targetOf(t, "c", c, rdf.NewGraph()),
	}, reposync.ApplyOptions{})
	var at *reposync.ScopeError
	if !errors.As(err, &at) || at.Scope.ProjectID != "b" {
		t.Fatalf("stopped with %v", err)
	}
	if len(a.commits) != 1 || len(c.commits) != 0 || len(results) != 3 {
		t.Fatalf("%d and %d commit(s), %d result(s)", len(a.commits), len(c.commits), len(results))
	}
	if !results[0].Complete() || len(results[1].Failed) != 1 || len(results[2].Pending) != 1 {
		t.Errorf("results %+v, %+v, %+v", results[0], results[1], results[2])
	}
}
