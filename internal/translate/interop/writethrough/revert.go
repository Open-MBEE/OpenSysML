package writethrough

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// derivedName names the element whose name decides the id of subject: itself,
// or for a nameless one or a membership the element it belongs to.
func derivedName(graph *rdf.Graph, owners *reposync.Owners, subject rdf.Term, changes map[string]reposync.Change) (string, bool) {
	seen := map[rdf.Term]bool{}
	for current := subject; current.Value != "" && !seen[current]; {
		seen[current] = true
		if strings.HasSuffix(graph.Type(current), "Membership") {
			if member, ok := graph.Object(current, rdf.SysML+"ownedMemberElement"); ok && !seen[member] {
				current = member
				continue
			}
		}
		id := rdf.LocalName(current.Value)
		name, _ := export.NamedAddress(graph, current)
		if name != "" && strings.HasPrefix(current.Value, rdf.Element) {
			change, changed := changes[id]
			declared := graph.BoolValue(current, rdf.OpenSysML+"declaredId") || id != rdf.EncodeElementID(name) ||
				export.NormativeSubject(id, name) || changed && (change.Declared || change.MintedID != "")
			return name, !declared
		}
		current = owners.Of(current)
	}
	return "", false
}

// reverter rebuilds the model as the repositories hold it, the views kept as
// the model states them: what they show is then compared over one set of views.
type reverter struct {
	model    *rdf.Graph
	projects []Project
	carrier  reposync.Carrier
	kept     map[rdf.Term]bool
	created  map[rdf.Term]bool
	// changed maps an element of the model to its repository spelling and project.
	changed map[rdf.Term]origin
	// deleted lists the elements only a branch holds, in change-set order.
	deleted    []origin
	branchOnly map[rdf.Term]bool // the deleted, by their IRIs in the whole model
	// keptNames are the names each project's kept new elements carry.
	keptNames []map[string]bool
	dropped   map[rdf.Term]bool       // elements that stay out
	whole     []map[rdf.Term]rdf.Term // each project's own IRIs to the model's
	owners    []*reposync.Owners      // ownership in each repository
	library   func(id string) bool
}

type origin struct {
	project int
	bare    rdf.Term
}

func reverted(model *rdf.Graph, projects []Project, carrier reposync.Carrier, library func(id string) bool) (*rdf.Graph, error) {
	model, err := rdf.ReconcileCollections(model)
	if err != nil {
		return nil, err
	}
	projects = slices.Clone(projects)
	for i := range projects {
		if projects[i].Repository, err = rdf.ReconcileCollections(projects[i].Repository); err != nil {
			return nil, fmt.Errorf("%s: %w", projects[i].Scope, err)
		}
	}
	for i := range projects {
		projects[i].Repository = spelledAsParts(projects, i)
	}
	r := &reverter{model: model, projects: projects, carrier: carrier, library: library,
		kept: map[rdf.Term]bool{}, created: map[rdf.Term]bool{}, changed: map[rdf.Term]origin{}, dropped: map[rdf.Term]bool{}, branchOnly: map[rdf.Term]bool{}}
	r.classify()
	r.keepViews()
	for _, p := range projects {
		names := map[string]bool{}
		for bare, subject := range p.Subjects {
			if name, ok := export.NamedAddress(p.Graph, bare); ok && name != "" && r.kept[subject] && r.created[subject] {
				names[name] = true
			}
		}
		r.keptNames = append(r.keptNames, names)
	}
	for _, at := range r.deleted {
		if r.gone(at) {
			r.dropped[r.whole[at.project][at.bare]] = true
		}
	}
	r.dropUnheldTargets()
	out := rdf.NewGraphWithCapacity(model.Len())
	for _, subject := range model.Subjects() {
		at, changed := r.changed[subject]
		switch {
		case r.dropped[subject]:
		case r.kept[subject] || !changed && !r.created[subject]:
			r.copyLocal(out, subject)
		case changed:
			r.copyRepository(out, subject, at)
		}
	}
	for _, at := range r.deleted {
		if r.dropped[r.whole[at.project][at.bare]] {
			continue
		}
		r.copyRepository(out, r.whole[at.project][at.bare], at)
	}
	if err := rdf.AnnotateCollections(out); err != nil {
		return nil, err
	}
	return out, nil
}

// dropUnheldTargets keeps out each relationship to an element no branch holds: a commit of the
// project that names it landed, and one of its own project did not.
func (r *reverter) dropUnheldTargets() {
	for i, p := range r.projects {
		for _, subject := range p.Repository.Subjects() {
			whole, ok := r.whole[i][bareTerm(subject)]
			if target, relates := p.Repository.Object(subject, rdf.SysML+"target"); ok && relates && !r.kept[whole] && r.unheld(r.resolve(i, target)) {
				r.dropped[whole] = true
			}
		}
	}
}

// unheld reports an element of the whole model, or an id nothing in it has, that no branch holds.
func (r *reverter) unheld(object rdf.Term) bool {
	if !object.IsIRI() || r.kept[object] || !strings.HasPrefix(object.Value, rdf.Element) && !strings.HasPrefix(object.Value, rdf.Expression) {
		return false
	}
	// A project root's membership is named by an import, but no branch holds it.
	member := rdf.IRI(strings.TrimSuffix(object.Value, rdf.OwningMembershipSuffix))
	if r.created[object] || r.created[member] && !r.kept[member] {
		return true
	}
	for _, term := range []rdf.Term{object, member} {
		if r.model.Type(term) != "" || r.library(rdf.LocalName(term.Value)) {
			return false
		}
		if r.branchOnly[term] {
			return false
		}
	}
	return true
}

// expressionSeparator leads from an element's id to those of its expression nodes.
const expressionSeparator = "_p"

// spelledAsParts is a project's branch with each node under the IRI the parts give its id: a
// repository keeps the id alone, so an expression node comes back as an element.
func spelledAsParts(projects []Project, at int) *rdf.Graph {
	spelling := map[string]rdf.Term{}
	for bare := range projects[at].Subjects {
		spelling[rdf.LocalName(bare.Value)] = bare
	}
	for _, other := range projects {
		for bare := range other.Subjects {
			if _, own := spelling[rdf.LocalName(bare.Value)]; !own && strings.HasPrefix(bare.Value, rdf.Expression) {
				spelling[rdf.LocalName(bare.Value)] = bare
			}
		}
	}
	repository := projects[at].Repository
	ids := map[string]bool{}
	for _, subject := range repository.Subjects() {
		ids[rdf.LocalName(subject.Value)] = true
	}
	for _, subject := range repository.Subjects() {
		id := rdf.LocalName(subject.Value)
		if _, ok := spelling[id]; !ok && strings.HasPrefix(subject.Value, rdf.Element) && expressionNode(repository, subject, ids) {
			spelling[id] = rdf.IRI(rdf.Expression + id)
		}
	}
	respell := func(term rdf.Term) rdf.Term {
		if term.IsIRI() && (strings.HasPrefix(term.Value, rdf.Element) || strings.HasPrefix(term.Value, rdf.Expression)) {
			if bare, ok := spelling[rdf.LocalName(term.Value)]; ok {
				return bare
			}
		}
		return term
	}
	out := rdf.NewGraphWithCapacity(repository.Len())
	for _, triple := range repository.Triples() {
		out.Add(respell(triple.Subject), triple.Predicate, respell(triple.Object))
	}
	return out
}

// expressionNode reports whether an element of a branch is one the mapping writes as an expression
// node: unnamed, its id extending another's by the separator only such nodes and a port's conjugation use.
func expressionNode(graph *rdf.Graph, subject rdf.Term, ids map[string]bool) bool {
	if graph.HasProperty(subject, rdf.SysML+"qualifiedName") || graph.Type(subject) == rdf.SysML+"PortConjugation" {
		return false
	}
	id := rdf.LocalName(subject.Value)
	for from := 0; ; {
		next := strings.Index(id[from:], expressionSeparator)
		if next < 0 {
			return false
		}
		if ids[id[:from+next]] {
			return true
		}
		from += next + 1
	}
}

// gone reports a deleted element, or one inside it, that the model before the edit is compared
// without: part of a view, or one whose name a kept new element now carries.
func (r *reverter) gone(at origin) bool {
	repository, owners := r.projects[at.project].Repository, r.owners[at.project]
	seen := map[rdf.Term]bool{}
	for current := r.spelled(at); current.Value != "" && !seen[current]; current = owners.Of(current) {
		seen[current] = true
		subject := current
		if member, ok := repository.Object(current, rdf.SysML+"ownedMemberElement"); ok {
			subject = member
		}
		if isView(repository, subject) || r.kept[r.resolve(at.project, current)] {
			return true
		}
		if name, ok := export.NamedAddress(repository, subject); ok && r.keptNames[at.project][name] {
			return true
		}
	}
	return false
}

// classify sorts the subjects by what the branches hold of them.
func (r *reverter) classify() {
	for i, p := range r.projects {
		r.owners = append(r.owners, reposync.NewOwners(p.Repository))
		whole := make(map[rdf.Term]rdf.Term, len(p.Subjects))
		for bare, subject := range p.Subjects {
			whole[bare] = subject
		}
		held := map[rdf.Term]bool{}
		for _, subject := range p.Repository.Subjects() {
			if !subject.IsIRI() || export.LibraryReference(p.Repository, subject) {
				continue
			}
			bare := bareTerm(subject)
			held[bare] = true
			if _, ok := whole[bare]; !ok {
				id := bare
				if outer := r.outer(origin{project: i, bare: bare}); outer != "" {
					namespace := strings.TrimSuffix(bare.Value, rdf.LocalName(bare.Value))
					id = rdf.IRI(namespace + rdf.EncodeElementID(outer+"::") + rdf.LocalName(bare.Value))
				}
				whole[bare] = scopedTerm(id, p.Scope)
				r.deleted = append(r.deleted, origin{project: i, bare: bare})
				r.branchOnly[whole[bare]] = true
			}
		}
		for bare, subject := range p.Subjects {
			if !held[bare] {
				r.created[subject] = true
			}
		}
		for _, change := range p.Set.Changes {
			bare := bareTerm(rdf.IRI(change.Subject))
			if subject, local := p.Subjects[bare]; local && held[bare] {
				r.changed[subject] = origin{project: i, bare: bare}
			}
		}
		r.whole = append(r.whole, whole)
	}
}

// outer is the name of what a nested project stands in, which its own branch leaves off its names:
// read off the nearest element around at that both the branch and the model name.
func (r *reverter) outer(at origin) string {
	p := r.projects[at.project]
	seen := map[rdf.Term]bool{}
	for current := r.spelled(at); current.Value != "" && !seen[current]; current = r.owners[at.project].Of(current) {
		seen[current] = true
		bare := bareTerm(current)
		subject, local := p.Subjects[bare]
		if !local {
			continue
		}
		own, named := export.NamedAddress(p.Graph, bare)
		if whole, ok := export.NamedAddress(r.model, subject); named && ok {
			outer, _ := strings.CutSuffix(whole, own)
			return strings.TrimSuffix(outer, "::")
		}
	}
	return ""
}

// bareTerm is an element or expression IRI without a project qualifier.
func bareTerm(term rdf.Term) rdf.Term {
	for _, namespace := range []string{rdf.Element, rdf.Expression} {
		if strings.HasPrefix(term.Value, namespace) {
			return rdf.IRI(namespace + rdf.LocalName(term.Value))
		}
	}
	return term
}

func scopedTerm(bare rdf.Term, scope reposync.Scope) rdf.Term {
	qualified := rdf.ScopedElementIRIForID(rdf.ScopeQualifier(scope.Org, scope.ProjectID), rdf.LocalName(bare.Value))
	if rest, ok := strings.CutPrefix(qualified.Value, rdf.Element); ok && strings.HasPrefix(bare.Value, rdf.Expression) {
		return rdf.IRI(rdf.Expression + rest)
	}
	return qualified
}

func isView(graph *rdf.Graph, subject rdf.Term) bool {
	metaclass := graph.Type(subject)
	return metaclass == rdf.SysML+"ViewUsage" || metaclass == rdf.SysML+"ViewDefinition"
}

// keepViews keeps the views as the model states them, and with them each new
// element they reference, the new elements around it and all those own.
func (r *reverter) keepViews() {
	owned := map[rdf.Term][]rdf.Term{}
	var pending []rdf.Term
	owners := reposync.NewOwners(r.model)
	for _, subject := range r.model.Subjects() {
		if owner := owners.Of(subject); owner.Value != "" {
			owned[owner] = append(owned[owner], subject)
		}
		if isView(r.model, subject) {
			pending = append(pending, subject)
		}
	}
	for len(pending) > 0 {
		subject := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if r.kept[subject] {
			continue
		}
		r.kept[subject] = true
		pending = append(pending, owned[subject]...)
		for _, predicate := range r.model.Predicates(subject) {
			for _, object := range r.model.Objects(subject, predicate) {
				if !r.created[object] {
					// A project root's membership is named by an import, but no branch holds it.
					object = rdf.IRI(strings.TrimSuffix(object.Value, rdf.OwningMembershipSuffix))
				}
				if r.created[object] {
					pending = append(pending, object)
				}
			}
		}
	}
}

// copyLocal keeps a subject as the model states it, less the members that
// belonged to another element before the edit.
func (r *reverter) copyLocal(out *rdf.Graph, subject rdf.Term) {
	for _, predicate := range r.model.Predicates(subject) {
		if rdf.IsAnnotationJSON(predicate) {
			continue
		}
		for _, object := range r.model.Objects(subject, predicate) {
			if at, moved := r.changed[object]; moved && !r.kept[object] && reposync.OwnerOf(r.model, object) == subject {
				owner := reposync.OwnerOf(r.projects[at.project].Repository, r.spelled(at))
				if r.resolve(at.project, owner) != subject {
					continue
				}
			}
			if !r.kept[subject] && (r.dropped[object] || r.unheld(object)) {
				continue
			}
			out.Add(subject, rdf.IRI(predicate), object)
		}
	}
}

// spelled is an element's IRI as its own repository graph writes it.
func (r *reverter) spelled(at origin) rdf.Term {
	repository := r.projects[at.project].Repository
	if repository.Type(at.bare) != "" {
		return at.bare
	}
	return scopedTerm(at.bare, r.projects[at.project].Scope)
}

// copyRepository writes a subject as its branch holds it, with what the model states of it that no
// branch carries: provenance, notation details and the ties to a project nested in it.
func (r *reverter) copyRepository(out *rdf.Graph, subject rdf.Term, at origin) {
	p := r.projects[at.project]
	source, outer := r.spelled(at), r.outer(at)
	carried := map[rdf.Triple]bool{}
	for _, predicate := range p.Graph.Predicates(at.bare) {
		for _, object := range p.Graph.Objects(at.bare, predicate) {
			carried[rdf.Triple{Subject: subject, Predicate: rdf.IRI(predicate), Object: r.resolve(at.project, object)}] = true
		}
	}
	for _, predicate := range r.model.Predicates(subject) {
		if rdf.IsAnnotationJSON(predicate) {
			continue
		}
		for _, object := range r.model.Objects(subject, predicate) {
			triple := rdf.Triple{Subject: subject, Predicate: rdf.IRI(predicate), Object: object}
			severed := object.IsIRI() && predicate != rdf.RDFType && !carried[triple]
			if severed || r.kept[object] || r.uncarried(triple) {
				out.AddTriple(triple)
			}
		}
	}
	for _, predicate := range p.Repository.Predicates(source) {
		if rdf.IsAnnotationJSON(predicate) {
			continue
		}
		for _, object := range p.Repository.Objects(source, predicate) {
			if outer != "" && predicate == rdf.SysML+"qualifiedName" {
				object = rdf.String(naming.Escaped(outer) + "::" + object.Value)
			}
			if target := r.resolve(at.project, object); !r.dropped[target] && !r.unheld(target) {
				out.Add(subject, rdf.IRI(predicate), target)
			}
		}
	}
}

// uncarried reports a property the repository has no place for.
func (r *reverter) uncarried(triple rdf.Triple) bool {
	if r.carrier == nil || triple.Predicate.Value == rdf.RDFType {
		return false
	}
	_, ok, err := r.carrier.Carry(triple)
	return err == nil && !ok
}

// resolve finds what a branch's reference names in the whole model: an element
// of its own project, else of another.
func (r *reverter) resolve(project int, object rdf.Term) rdf.Term {
	if !object.IsIRI() {
		return object
	}
	bare := bareTerm(object)
	if subject, ok := r.whole[project][bare]; ok {
		return subject
	}
	if reference, ok := r.projects[project].References[bare]; ok {
		return reference.Subject
	}
	for _, whole := range r.whole {
		if subject, ok := whole[bare]; ok {
			return subject
		}
	}
	return object
}
