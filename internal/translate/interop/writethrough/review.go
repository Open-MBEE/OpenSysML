// Package writethrough checks edits made through another project's view: they may not replace an
// element, change a variant selection or, unconfirmed, take an element out of the views.
package writethrough

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Project is one project of the model with what its branch holds and the
// change set between the two.
type Project struct {
	reposync.Part
	Repository *rdf.Graph
	Set        *reposync.ChangeSet
}

// Options steer a review.
type Options struct {
	// Diff steers each project's own diff; its Base is the Branch's.
	Diff reposync.Options
	// ConfirmViewExits lets an edit take an element out of every view showing it.
	ConfirmViewExits bool
}

// reviewAll refuses, in the projects' change sets, the edits a write through a
// view must not make. Model is the graph the projects were split from.
func reviewAll(model *rdf.Graph, projects []Project, opts Options) error {
	changed := slices.ContainsFunc(projects, func(p Project) bool { return len(p.Set.Changes) > 0 })
	if !changed || !slices.ContainsFunc(model.Subjects(), func(subject rdf.Term) bool { return isView(model, subject) }) {
		return nil
	}
	after, err := analyze(model)
	if err != nil {
		return err
	}
	shownAfter, err := after.exposures()
	if err != nil {
		return err
	}
	was, err := reverted(model, projects, opts.Diff.Representation, after.library())
	if err != nil {
		return err
	}
	before, err := analyze(structureOf(was))
	if err != nil {
		return fmt.Errorf("the model as the repositories hold it cannot be rebuilt, so sync each project alone: %w", err)
	}
	shownBefore, err := before.exposures()
	if err != nil {
		return err
	}
	through := map[reposync.Scope]bool{}
	for _, shown := range []map[element][]string{shownBefore, shownAfter} {
		for at := range shown {
			through[at.project] = true
		}
	}
	selectedBefore, selectedAfter := before.selections(), after.selections()
	for i := range projects {
		r := newReview(&projects[i])
		if !through[r.key] {
			continue
		}
		r.refuseDerived()
		r.refuseSelections(selectedBefore, selectedAfter)
		if !opts.ConfirmViewExits {
			r.refuseExits(shownBefore, shownAfter)
		}
	}
	return nil
}

// review checks one project another project's view shows.
type review struct {
	*Project
	key  reposync.Scope
	bare map[string]string // the project's ids in the whole model to its own
	held map[string]bool   // the ids its branch holds
}

func newReview(p *Project) *review {
	r := &review{
		Project: p,
		key:     reposync.Scope{Org: p.Scope.Org, ProjectID: p.Scope.ProjectID},
		bare:    map[string]string{},
		held:    map[string]bool{},
	}
	for bare, subject := range p.Subjects {
		r.bare[rdf.LocalName(subject.Value)] = rdf.LocalName(bare.Value)
	}
	for _, subject := range p.Repository.Subjects() {
		r.held[rdf.LocalName(subject.Value)] = true
	}
	return r
}

// refuseDerived refuses the changes to an element whose id its name decides. A
// nameless one follows the element it belongs to.
func (r *review) refuseDerived() {
	byID := map[string]reposync.Change{}
	for _, change := range r.Set.Changes {
		byID[change.ID] = change
	}
	local, held := reposync.NewOwners(r.Graph), reposync.NewOwners(r.Repository)
	for _, change := range slices.Clone(r.Set.Changes) {
		graph, owners := r.Graph, local
		if change.Kind == reposync.KindDelete {
			graph, owners = r.Repository, held
		}
		if name, derived := derivedName(graph, owners, rdf.IRI(change.Subject), byID); derived {
			change.Conflict = reposync.ConflictDerivedID
			change.Detail = fmt.Sprintf("an edit through a view needs a declared id, and %s has none: %s", name, remedy(change.Kind))
			r.Set.Refuse(change)
		}
	}
}

// remedy is how an element comes by a declared id: a new one can be minted one
// here, one the branch holds changes its id, which only its own project may do.
func remedy(kind reposync.Kind) string {
	if kind == reposync.KindCreate {
		return "mint one with -sync-mint-ids -sync-annotate, or declare an @IdentityMetadata::ElementId"
	}
	return "declare an @IdentityMetadata::ElementId by syncing its own project alone"
}

// refuseSelections refuses an edit under a variant selection the branch does
// not make, on the usage that selects or on the element it configures.
func (r *review) refuseSelections(before, after map[element]selection) {
	usages := map[string]bool{}
	for _, side := range []map[element]selection{before, after} {
		for at := range side {
			if at.project == r.key {
				usages[at.id] = true
			}
		}
	}
	for id := range usages {
		at := element{project: r.key, id: id}
		was, is := before[at], after[at]
		if slices.Equal(was.variants, is.variants) {
			continue
		}
		bare, local := r.bareID(id)
		onBoth := local && r.held[bare]
		configures := was.reconfigures && r.onBoth(was.configured) || is.reconfigures && r.onBoth(is.configured)
		if !onBoth && !configures {
			continue
		}
		r.Set.Refuse(r.entry(bare, reposync.ConflictVariantSelection,
			fmt.Sprintf("the model selects %s where the repository branch selects %s: change the selection by syncing its own project alone", variantNames(is), variantNames(was))))
	}
}

func variantNames(s selection) string {
	if len(s.variants) == 0 {
		return "no variant"
	}
	return strings.Join(s.names, " and ")
}

// refuseExits refuses the edits after which no view shows an element one
// showed. Deleting it is confirmed as a delete.
func (r *review) refuseExits(before, after map[element][]string) {
	for at, views := range before {
		if at.project != r.key || len(after[at]) > 0 {
			continue
		}
		bare, local := r.bareID(at.id)
		if !local || !r.held[bare] {
			continue
		}
		slices.Sort(views)
		r.Set.Refuse(r.entry(bare, reposync.ConflictViewExit,
			fmt.Sprintf("the edit takes it out of every view that shows it, %s: confirm with -sync-confirm-view-exits", strings.Join(slices.Compact(views), ", "))))
	}
}

// bareID is an id of the whole model as the project's branch spells it, and
// whether the model still holds the element.
func (r *review) bareID(id string) (string, bool) {
	if bare, ok := r.bare[id]; ok {
		return bare, true
	}
	return id, false
}

func (r *review) onBoth(at element) bool {
	bare, local := r.bareID(at.id)
	return at.project == r.key && local && r.held[bare]
}

// entry describes an element for a refusal of its own.
func (r *review) entry(id string, conflict reposync.ConflictKind, detail string) reposync.Change {
	subject := rdf.IRI(rdf.Element + id)
	graph := r.Graph
	if graph.Type(subject) == "" {
		graph = r.Repository
	}
	name, _ := graph.Lexical(subject, rdf.SysML+"qualifiedName")
	return reposync.Change{
		ID: id, Subject: subject.Value, QualifiedName: name, Metaclass: rdf.LocalName(graph.Type(subject)),
		Declared: graph.BoolValue(subject, rdf.OpenSysML+"declaredId"), Conflict: conflict, Detail: detail,
	}
}
