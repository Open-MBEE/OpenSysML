package writethrough

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Branch is what one project's branch holds, and what it held at the last-seen
// commit; a nil Base for a project no sync has seen.
type Branch struct {
	Repository *rdf.Graph
	Base       *rdf.Graph
}

// Diff computes a change set per project of a model against its own branch, refusing what a write
// through a view must not make. Parts are reposync.Split's, branches theirs in the same order.
func Diff(model *rdf.Graph, parts []reposync.Part, branches []Branch, opts Options) ([]Project, error) {
	if len(parts) != len(branches) {
		return nil, fmt.Errorf("%d project(s) to diff against %d branch(es)", len(parts), len(branches))
	}
	projects := make([]Project, len(parts))
	minted := make([][]string, len(parts))
	for i, part := range parts {
		diff := opts.Diff
		diff.Base = branches[i].Base
		newID := diff.NewID
		if newID == nil {
			newID = reposync.MintUUID
		}
		diff.NewID = func() (string, error) {
			id, err := newID()
			minted[i] = append(minted[i], id)
			return id, err
		}
		set, err := reposync.Diff(part.Graph, branches[i].Repository, diff)
		if err != nil {
			return nil, scoped(part.Scope, len(parts), err)
		}
		projects[i] = Project{Part: part, Repository: branches[i].Repository, Set: set}
	}
	if len(parts) < 2 {
		return projects, nil
	}
	mints := map[rdf.Term]string{}
	for _, p := range projects {
		for id, uuid := range p.Set.Mints() {
			mints[p.Subjects[rdf.IRI(rdf.Element+id)]] = uuid
		}
	}
	if len(mints) > 0 {
		for i := range projects {
			if err := respell(model, projects, i, branches[i], mints, minted[i], opts.Diff); err != nil {
				return nil, scoped(parts[i].Scope, len(parts), err)
			}
		}
	}
	if err := reviewAll(model, projects, opts); err != nil {
		return nil, fmt.Errorf("check the edit against the views that show it: %w", err)
	}
	return projects, nil
}

func scoped(scope reposync.Scope, projects int, err error) error {
	if projects < 2 {
		return err
	}
	return fmt.Errorf("%s: %w", scope, err)
}

// respell diffs a project again with its references to elements other projects
// mint ids for naming the minted ones, its own mints as they were.
func respell(model *rdf.Graph, projects []Project, at int, branch Branch, mints map[rdf.Term]string, own []string, diff reposync.Options) error {
	p := &projects[at]
	foreign := map[rdf.Term]rdf.Term{}
	for i, other := range projects {
		if i == at {
			continue
		}
		for bare, subject := range other.Subjects {
			if uuid, ok := mints[subject]; ok && references(model, p, subject) {
				if _, taken := foreign[bare]; taken {
					return fmt.Errorf("the reference to %q could name either of two elements to be minted an id: declare their ids", rdf.LocalName(bare.Value))
				}
				foreign[bare] = rdf.IRI(rdf.Element + uuid)
			}
		}
	}
	if len(foreign) == 0 {
		return nil
	}
	graph := rdf.NewGraphWithCapacity(p.Graph.Len())
	for _, triple := range p.Graph.Triples() {
		if object, ok := foreign[triple.Object]; ok {
			triple.Object = object
		}
		if !rdf.IsAnnotationJSON(triple.Predicate.Value) {
			graph.AddTriple(triple)
		}
	}
	if err := rdf.AnnotateCollections(graph); err != nil {
		return err
	}
	diff.Base = branch.Base
	diff.NewID = func() (string, error) {
		if len(own) == 0 {
			return "", errors.New("no id was minted for it")
		}
		id := own[0]
		own = own[1:]
		return id, nil
	}
	set, err := reposync.Diff(graph, branch.Repository, diff)
	if err != nil {
		return err
	}
	p.Set = set
	return nil
}

// references reports whether a project's element names target in the model.
func references(model *rdf.Graph, p *Project, target rdf.Term) bool {
	for _, subject := range p.Subjects {
		for _, predicate := range model.Predicates(subject) {
			for _, object := range model.Objects(subject, predicate) {
				if object == target {
					return true
				}
			}
		}
	}
	return false
}
