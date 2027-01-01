package flexo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	mms "github.com/Open-MBEE/OpenSysML/internal/translate/interop/flexo"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/modelsync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/writethrough"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// viewedProjects are the fixture's placeholder project ids: its two owners and
// the project that holds only views of them.
var viewedProjects = []string{"requirements", "vehicles", "overview"}

// viewedEdit is one round: the model after some edits, and what it confirms.
type viewedEdit struct {
	name         string
	edits        []string // old and new text in turn, over the model of the last applied round
	confirmExits bool
}

var viewedEdits = []viewedEdit{
	{name: "initial"},
	{name: "owners-edited", edits: []string{"400 km", "500 km", "part cityCar", "part townCar"}},
	{name: "second-run"},
	{name: "view-exit", edits: []string{"#systemRequirement requirement def Mass", "requirement def Mass", "part townCar", "part villageCar"}},
	{name: "variant-selection", edits: []string{"engine::electric", "engine::gas", "500 km", "600 km"}},
	{name: "view-exit-confirmed", edits: []string{"#systemRequirement requirement def Mass", "requirement def Mass"}, confirmExits: true},
	{name: "last-run"},
}

// ViewedProject is one project's share of a round.
type ViewedProject struct {
	Project                              string // the fixture's name for it
	Creates, Updates, Deletes, Conflicts int
	Refused                              []string // "conflict\tid" per refused change
	Commits                              int      // commits the round added to the project
}

// ViewedRound is one diff-and-apply over every project of the model.
type ViewedRound struct {
	Name     string
	Applied  bool
	Projects []ViewedProject
}

// ViewedReport is a measurement of edits made through a view-only project.
type ViewedReport struct {
	Fixture string
	Rounds  []ViewedRound
}

// Text renders the report as the expectation file.
func (r *ViewedReport) Text(header string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n[viewed]\nfixture\t%s\n", header, r.Fixture)
	for _, round := range r.Rounds {
		fmt.Fprintf(&b, "\n[viewed.%s]\napplied\t%s\n", round.Name, yesNo(round.Applied))
		for _, p := range round.Projects {
			fmt.Fprintf(&b, "%s\tcreates=%d\tupdates=%d\tdeletes=%d\tconflicts=%d\tcommits=+%d\n",
				p.Project, p.Creates, p.Updates, p.Deletes, p.Conflicts, p.Commits)
			for _, refusal := range p.Refused {
				fmt.Fprintf(&b, "%s\t%s\n", p.Project, refusal)
			}
		}
	}
	return b.String()
}

// viewedRun is the fixture's projects on the stack, in Split's order.
type viewedRun struct {
	stack  *Stack
	names  map[string]string // stack project id to the fixture's name
	repos  map[string]*mms.Repository
	states map[string]*reposync.State
}

// MeasureViewed applies the fixture to three fresh projects, then a series of
// edits to it, counting the commits each project takes.
func MeasureViewed(ctx context.Context, c *Stack, fixture string, model []byte) (*ViewedReport, error) {
	report := &ViewedReport{Fixture: filepath.Base(fixture)}
	if err := c.EnsureOrg(ctx); err != nil {
		return nil, fmt.Errorf("ensure org %s: %w", c.Config().Org, err)
	}
	run := &viewedRun{stack: c, names: map[string]string{}, repos: map[string]*mms.Repository{}, states: map[string]*reposync.State{}}
	current := string(model)
	for _, name := range viewedProjects {
		// The name leads the id, so the projects are in the same order each run.
		id, err := uniqueProjectID(name)
		if err != nil {
			return nil, err
		}
		if _, err := c.CreateProject(ctx, id, applyCommitMessage, BranchID); err != nil {
			return nil, fmt.Errorf("create project %s: %w", name, err)
		}
		if current, err = replaceOnce(current, fmt.Sprintf("projectId = %q", name), fmt.Sprintf("projectId = %q", id)); err != nil {
			return nil, err
		}
		run.names[id], run.repos[id] = name, c.Repository(id, BranchID)
		run.states[id] = &reposync.State{ProjectID: id, Branch: BranchID}
	}
	for _, edit := range viewedEdits {
		edited := current
		for i := 0; i < len(edit.edits); i += 2 {
			var err error
			if edited, err = replaceOnce(edited, edit.edits[i], edit.edits[i+1]); err != nil {
				return report, fmt.Errorf("%s: %w", edit.name, err)
			}
		}
		round, err := run.round(ctx, edit, []byte(edited))
		if err != nil {
			return report, fmt.Errorf("%s: %w", edit.name, err)
		}
		report.Rounds = append(report.Rounds, *round)
		if round.Applied {
			current = edited
		}
	}
	return report, nil
}

func replaceOnce(text, old, new string) (string, error) {
	if n := strings.Count(text, old); n != 1 {
		return "", fmt.Errorf("%q occurs %d times in the fixture, not once", old, n)
	}
	return strings.Replace(text, old, new, 1), nil
}

// round diffs the model against every branch and applies it to all or none.
func (run *viewedRun) round(ctx context.Context, edit viewedEdit, model []byte) (*ViewedRound, error) {
	graph, err := convert.SysMLToRDF("viewed.sysml", model)
	if err != nil {
		return nil, err
	}
	projects, err := run.diff(ctx, graph, edit.confirmExits)
	if err != nil {
		return nil, err
	}
	round := &ViewedRound{Name: edit.name}
	targets := make([]reposync.Target, len(projects))
	before := make([]int, len(projects))
	for i, p := range projects {
		id := p.Scope.ProjectID
		targets[i] = reposync.Target{Repo: run.repos[id], Set: p.Set}
		if before[i], err = run.commits(ctx, id); err != nil {
			return nil, err
		}
	}
	results, err := reposync.ApplyAll(ctx, targets, reposync.ApplyOptions{Message: applyCommitMessage})
	var refused *reposync.NotAppliableError
	switch {
	case errors.As(err, &refused) && results == nil:
	case err != nil:
		return nil, err
	default:
		round.Applied = true
	}
	for i, p := range projects {
		id := p.Scope.ProjectID
		after, err := run.commits(ctx, id)
		if err != nil {
			return nil, err
		}
		measured := ViewedProject{Project: run.names[id], Commits: after - before[i]}
		measured.Creates, measured.Updates, measured.Deletes, measured.Conflicts = counts(p.Set)
		for _, change := range p.Set.Changes {
			if change.Kind == reposync.KindConflict {
				measured.Refused = append(measured.Refused, fmt.Sprintf("%s\t%s", change.Conflict, change.ID))
			}
		}
		round.Projects = append(round.Projects, measured)
		if !round.Applied {
			continue
		}
		if err := run.states[id].Advance(results[i]); err != nil {
			return nil, err
		}
	}
	return round, nil
}

// diff reads every branch at its head and at its own last-seen commit.
func (run *viewedRun) diff(ctx context.Context, graph *rdf.Graph, confirmExits bool) ([]writethrough.Project, error) {
	parts, err := reposync.Split(graph)
	if err != nil {
		return nil, err
	}
	branches := make([]writethrough.Branch, len(parts))
	for i, part := range parts {
		repo := run.repos[part.Scope.ProjectID]
		if branches[i].Base, err = modelsync.Baseline(ctx, repo, run.states[part.Scope.ProjectID]); err != nil {
			return nil, err
		}
		if branches[i].Repository, err = repo.Graph(ctx); err != nil {
			return nil, fmt.Errorf("read the branch of %s: %w", part.Scope, err)
		}
	}
	return writethrough.Diff(graph, parts, branches, writethrough.Options{
		Diff:             reposync.Options{Representation: mms.Representation{}, ConfirmDeletes: true},
		ConfirmViewExits: confirmExits,
	})
}

func (run *viewedRun) commits(ctx context.Context, project string) (int, error) {
	commits, err := run.stack.Commits(ctx, project)
	if err != nil {
		return 0, fmt.Errorf("list the commits of %s: %w", run.names[project], err)
	}
	return len(commits), nil
}
