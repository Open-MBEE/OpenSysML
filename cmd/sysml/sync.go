//go:build !sysml_re && !sysml_nosync

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/flexo"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/writethrough"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// syncTokenEnv is the variable the help names for the repository's bearer token.
const syncTokenEnv = flexo.EnvToken

func init() {
	syncFeature.link(func(fs *flag.FlagSet) {
		fs.StringVar(&syncDiffWith, "sync-diff", "", "Show the change set between the model and this repository — a graph file (.ttl) or a SysML v2 API endpoint URL — and exit; never writes")
		fs.StringVar(&syncApplyTo, "sync-apply", "", "Apply the change set to the model's project branch at this SysML v2 API endpoint URL, then record the commit in the sync state")
		fs.StringVar(&syncBase, "sync-base", "", "Repository graph at the last-seen commit; with it, repository changes since then surface as conflicts")
		fs.StringVar(&syncState, "sync-state", "", "Sync state file recording project, branch and last-seen commit; default <model>.sync.json beside the model")
		fs.BoolVar(&syncConfirmDeletes, "sync-confirm-deletes", false, "Confirm repository-side deletes; without it the diff reports them but applying is refused")
		fs.BoolVar(&syncConfirmViewExits, "sync-confirm-view-exits", false, "Confirm edits that take an element out of every view of another project showing it; without it they are conflicts")
		fs.BoolVar(&syncMintIDs, "sync-mint-ids", false, "Mint a UUID for each unannotated element being created, so the repository can address it stably")
		fs.StringVar(&syncAnnotate, "sync-annotate", "", "Write the model to this file with each minted id declared as an @ElementId annotation (needs -sync-mint-ids)")
	})
}

// runSyncDiff reports the identity-keyed change set against a graph file or a
// live endpoint on stdout, and never writes to a repository.
func runSyncDiff(files []string) int {
	return runSync(files, syncDiffWith, false)
}

// runSyncApply writes the change set to the live repository as commits and
// records the last one in the sync state; refusals and failures exit 1.
func runSyncApply(files []string) int {
	return runSync(files, syncApplyTo, true)
}

// isEndpoint tells a live SysML v2 API base URL from a graph file path.
func isEndpoint(target string) bool {
	return strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
}

// syncRepository is a graph file or a live project branch; only the live one
// has history and takes writes.
type syncRepository struct {
	graph func(context.Context) (*rdf.Graph, error)
	live  *flexo.Repository
}

func runSync(files []string, target string, apply bool) int {
	mode := "-sync-diff"
	if apply {
		mode = "-sync-apply"
	}
	if len(files) == 0 {
		return fail(fmt.Errorf("no model to sync; name the file, as `sysml model.sysml %s %s`", mode, target))
	}
	if len(files) > 1 {
		return fail(fmt.Errorf("%s syncs one model; unexpected extra argument %q", mode, files[1]))
	}
	if syncAnnotate != "" && !syncMintIDs {
		return fail(errors.New("-sync-annotate writes minted ids back into the notation, so it needs -sync-mint-ids"))
	}
	if apply && syncMintIDs && syncAnnotate == "" {
		return fail(errors.New("-sync-apply with -sync-mint-ids gives the repository ids the model does not declare; write them back with -sync-annotate"))
	}
	model := files[0]
	if apply && !isEndpoint(target) {
		return fail(fmt.Errorf("-sync-apply writes to a live repository; %q is not an http(s) endpoint", target))
	}
	statePath, err := syncStatePath(model, apply)
	if err != nil {
		return fail(err)
	}

	local, err := loadSyncGraph(model)
	if err != nil {
		return fail(err)
	}
	run := &syncRun{model: local, target: target, statePath: statePath}
	if run.parts, err = reposync.Split(local); err != nil {
		return fail(err)
	}
	ctx := context.Background()
	if err := run.open(); err != nil {
		return fail(err)
	}
	if live, err := run.read(ctx); err != nil {
		if live {
			return failRepository(err)
		}
		return fail(err)
	}
	projects, err := writethrough.Diff(local, run.parts, run.branches, writethrough.Options{
		Diff:             reposync.Options{ConfirmDeletes: syncConfirmDeletes, MintIDs: syncMintIDs, Representation: run.representation},
		ConfirmViewExits: syncConfirmViewExits,
	})
	if err != nil {
		return fail(err)
	}
	run.projects = projects
	for i, p := range projects {
		fmt.Print(p.Set.Text())
		if state := run.states[i]; state != nil && state.LastSeenCommit != "" && run.branches[i].Base == nil {
			fmt.Fprintf(os.Stderr, "note: the sync state last saw commit %s%s; pass its graph with -sync-base to surface repository changes since then as conflicts\n", state.LastSeenCommit, run.of(i))
		}
	}

	var annotated *annotation
	if syncAnnotate != "" {
		if annotated, err = prepareAnnotation(local, model, run.minted(), syncAnnotate); err != nil {
			return fail(err)
		}
	}

	if !apply {
		if annotated != nil {
			for _, change := range annotated.unnamed {
				fmt.Fprintf(os.Stderr, "note: %s (%s) has no name to write an annotation against; its minted id %s stays in the repository only\n", change.ID, change.Metaclass, change.MintedID)
			}
			if len(annotated.clauses) == 0 {
				return fail(fmt.Errorf("nothing to annotate: no minted element has a name to write an annotation against, so %s would repeat the model unchanged", annotated.path))
			}
			if err := annotated.write(); err != nil {
				return fail(err)
			}
		}
		status := exitHolds
		for i, p := range projects {
			if err := p.Set.Appliable(); err != nil {
				fmt.Fprintf(os.Stderr, "note: applying would be refused%s: %v\n", run.of(i), err)
			}
			if p.Set.Conflicts() > 0 {
				status = exitFailed
			}
		}
		return status
	}
	return run.apply(ctx, annotated)
}

// syncRun is one sync of a model, with one entry per project it holds in each
// list, in the same order.
type syncRun struct {
	model          *rdf.Graph
	target         string
	statePath      string
	parts          []reposync.Part
	file           *reposync.StateFile
	states         []*reposync.State // nil for a project no sync has seen
	repositories   []syncRepository
	branches       []writethrough.Branch
	representation reposync.Carrier
	projects       []writethrough.Project
}

// of names a project in a message about one of several.
func (r *syncRun) of(i int) string {
	if len(r.parts) < 2 {
		return ""
	}
	return " for " + r.parts[i].Scope.String()
}

// open loads the sync state and opens each project's repository.
func (r *syncRun) open() error {
	scopes := make([]reposync.Scope, len(r.parts))
	for i, part := range r.parts {
		scopes[i] = part.Scope
	}
	r.file = &reposync.StateFile{}
	var err error
	if r.statePath != "" {
		if r.file, err = reposync.LoadStateFile(r.statePath); err != nil {
			return err
		}
	}
	if r.states, err = r.file.Of(scopes...); err != nil {
		return err
	}
	r.repositories = make([]syncRepository, len(r.parts))
	if !isEndpoint(r.target) {
		return r.openFile()
	}
	for i, scope := range scopes {
		for _, other := range scopes[:i] {
			if other.ProjectID == scope.ProjectID {
				return fmt.Errorf("%s and %s are one project of the stack: name its org in both ProjectRef annotations or in neither", other, scope)
			}
		}
		var opts reposync.Options
		if r.repositories[i], opts, err = openSyncRepository(r.target, scope, r.states[i]); err != nil {
			return err
		}
		r.representation = opts.Representation
	}
	return nil
}

// openFile takes each project's branch from the graph file that holds them all.
func (r *syncRun) openFile() error {
	if len(r.parts) == 1 {
		repository, _, err := openSyncRepository(r.target, r.parts[0].Scope, r.states[0])
		r.repositories[0] = repository
		return err
	}
	graphs, err := r.fromFile(r.target)
	if err != nil {
		return err
	}
	for i, graph := range graphs {
		if graph == nil {
			graph = rdf.NewGraph()
		}
		r.repositories[i].graph = func(context.Context) (*rdf.Graph, error) { return graph, nil }
	}
	return nil
}

// fromFile reads a graph file as each project's own graph, nil for a project of
// the model the file does not hold.
func (r *syncRun) fromFile(path string) ([]*rdf.Graph, error) {
	graph, err := loadSyncGraph(path)
	if err != nil {
		return nil, err
	}
	if len(r.parts) == 1 {
		return []*rdf.Graph{graph}, nil
	}
	parts, err := reposync.Split(graph)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if graph.Len() > 0 && parts[0].Scope.ProjectID == "" {
		return nil, fmt.Errorf("%s names no project, and the model holds %d: which of them it is the branch of cannot be told", path, len(r.parts))
	}
	graphs := make([]*rdf.Graph, len(r.parts))
	for i, part := range r.parts {
		for _, held := range parts {
			if held.Scope.Org == part.Scope.Org && held.Scope.ProjectID == part.Scope.ProjectID {
				graphs[i] = held.Graph
			}
		}
	}
	return graphs, nil
}

// read reads each branch and its last-seen graph: the base file's, else the recorded commit's. With
// an error it reports whether a live repository failed, or a file did.
func (r *syncRun) read(ctx context.Context) (live bool, err error) {
	r.branches = make([]writethrough.Branch, len(r.parts))
	bases := make([]*rdf.Graph, len(r.parts))
	if syncBase != "" {
		if bases, err = r.fromFile(syncBase); err != nil {
			return false, err
		}
	}
	for i, repository := range r.repositories {
		if state := r.states[i]; bases[i] == nil && repository.live != nil && state != nil && state.LastSeenCommit != "" {
			base, err := repository.live.GraphAt(ctx, state.LastSeenCommit)
			if err != nil {
				return true, fmt.Errorf("read the repository%s at last-seen commit %s: %w", r.of(i), state.LastSeenCommit, err)
			}
			bases[i] = base
		}
		remote, err := repository.graph(ctx)
		if err != nil {
			if repository.live != nil {
				return true, fmt.Errorf("read the repository%s: %w", r.of(i), err)
			}
			return false, err
		}
		r.branches[i] = writethrough.Branch{Repository: remote, Base: bases[i]}
	}
	return false, nil
}

// minted lists the creates that minted an id, each under the subject the whole
// model gives it.
func (r *syncRun) minted() []reposync.Change {
	var minted []reposync.Change
	for _, p := range r.projects {
		for _, change := range p.Set.Changes {
			if change.MintedID != "" {
				change.Subject = p.Subjects[rdf.IRI(change.Subject)].Value
				minted = append(minted, change)
			}
		}
	}
	return minted
}

// apply writes every project's change set to its own branch, none unless all can be, and records
// each complete one; the annotated model is written once the repositories hold the ids it declares.
func (r *syncRun) apply(ctx context.Context, annotated *annotation) int {
	refused := false
	for i, p := range r.projects {
		if err := p.Set.Appliable(); err != nil {
			fmt.Fprintf(os.Stderr, "%srefused to apply%s: %v\n", commandPrefix, r.of(i), err)
			refused = true
		}
	}
	if refused {
		return exitFailed
	}
	if annotated != nil && len(annotated.unnamed) > 0 {
		fmt.Fprintf(os.Stderr, "%srefused to apply: %v\n", commandPrefix, &UnannotatableError{Changes: annotated.unnamed})
		return exitFailed
	}
	results, applyErr := r.write(ctx)
	if applyErr != nil {
		fmt.Fprintf(os.Stderr, "%sapply failed: %v\n", commandPrefix, applyErr)
	}
	status := exitHolds
	written := ""
	held := map[string]bool{}
	for i, result := range results {
		if result == nil {
			continue
		}
		for _, change := range result.Applied {
			held[change.MintedID] = true
		}
		if !result.Complete() {
			reportFates(os.Stderr, r.of(i), result)
			continue
		}
		if applyErr != nil && len(result.Applied) == 0 {
			continue
		}
		if len(result.Applied) > 0 {
			written = result.LastCommit()
		}
		if err := r.record(i, result); err != nil {
			status = fail(err)
		}
	}
	if applyErr != nil {
		if annotated != nil {
			annotated.byHand(held)
		}
		return exitFailed
	}
	if annotated != nil && written != "" {
		if err := annotated.write(); err != nil {
			fmt.Fprintf(os.Stderr, "%scommit %s holds the minted ids, but the annotated model could not be written: %v\n", commandPrefix, written, err)
			annotated.byHand(held)
			return exitFailed
		}
	}
	return status
}

// write applies the change sets, a result per project.
func (r *syncRun) write(ctx context.Context) ([]*reposync.Result, error) {
	opts := reposync.ApplyOptions{Message: "sysml -sync-apply"}
	if len(r.projects) == 1 {
		result, err := reposync.Apply(ctx, r.repositories[0].live, r.projects[0].Set, opts)
		return []*reposync.Result{result}, err
	}
	targets := make([]reposync.Target, len(r.projects))
	for i, p := range r.projects {
		targets[i] = reposync.Target{Repo: r.repositories[i].live, Set: p.Set}
	}
	return reposync.ApplyAll(ctx, targets, opts)
}

// record moves a project's state to the commit its apply ended on.
func (r *syncRun) record(i int, result *reposync.Result) error {
	state, scope := r.states[i], r.parts[i].Scope
	if state == nil {
		state = &reposync.State{Org: scope.Org, ProjectID: scope.ProjectID, Branch: scope.Branch}
	}
	if len(result.Applied) == 0 {
		// An agreeing repository still fixes the baseline: the head just read is
		// what later repository changes are conflicts against.
		head := r.repositories[i].live.Seen()
		if head == state.LastSeenCommit {
			fmt.Fprintf(os.Stderr, "nothing applied%s: the repository already agrees with the model\n", r.of(i))
			return nil
		}
		state.LastSeenCommit = head
		r.file.Record(state)
		if err := r.file.Save(r.statePath); err != nil {
			return fmt.Errorf("nothing to apply%s, but could not record head commit %s: %w", r.of(i), head, err)
		}
		fmt.Fprintf(os.Stderr, "nothing applied%s: the repository already agrees with the model; head commit %s recorded in %s\n", r.of(i), head, r.statePath)
		return nil
	}
	if err := state.Advance(result); err != nil {
		return err
	}
	r.file.Record(state)
	if err := r.file.Save(r.statePath); err != nil {
		return fmt.Errorf("applied %d change(s)%s as commit %s, but could not record it: %w", len(result.Applied), r.of(i), result.LastCommit(), err)
	}
	fmt.Fprintf(os.Stderr, "applied %d change(s) in %d commit(s)%s; last-seen commit %s recorded in %s\n",
		len(result.Applied), len(result.Commits), r.of(i), result.LastCommit(), r.statePath)
	return nil
}

// UnannotatableError is an apply that would mint ids the notation cannot keep:
// the elements have no name for an about-form annotation to address.
type UnannotatableError struct {
	Changes []reposync.Change
}

func (e *UnannotatableError) Error() string {
	var ids []string
	for _, change := range e.Changes {
		ids = append(ids, fmt.Sprintf("%s (%s)", change.ID, change.Metaclass))
	}
	return fmt.Sprintf("%d minted id(s) could not be written back because the elements have no name: %s; name them, declare their ids, or apply without -sync-mint-ids",
		len(e.Changes), strings.Join(ids, ", "))
}

// failRepository reports a live repository operation that failed: status 1,
// as a failed apply, not the misuse status an unusable run gets.
func failRepository(err error) int {
	fmt.Fprintf(os.Stderr, "%s%v\n", commandPrefix, err)
	return exitFailed
}

// reportFates lists what an interrupted apply did and did not write.
func reportFates(w io.Writer, of string, result *reposync.Result) {
	for _, fate := range []struct {
		label   string
		changes []reposync.Change
	}{{"applied", result.Applied}, {"failed", result.Failed}, {"never sent", result.Pending}} {
		for _, change := range fate.changes {
			fmt.Fprintf(w, "  %-10s %-8s %s%s\n", fate.label, change.Kind, change.ID, of)
		}
	}
	if commit := result.LastCommit(); commit != "" {
		fmt.Fprintf(w, "the last commit that landed%s is %s; the sync state was not advanced\n", of, commit)
	}
}

// openSyncRepository opens a graph file as-is, or the model's project branch on
// a live stack under the representation its commit path stores.
func openSyncRepository(target string, scope reposync.Scope, state *reposync.State) (syncRepository, reposync.Options, error) {
	if !isEndpoint(target) {
		return syncRepository{graph: func(context.Context) (*rdf.Graph, error) { return loadSyncGraph(target) }}, reposync.Options{}, nil
	}
	cfg, err := flexo.ConfigFromEnv()
	if err != nil {
		return syncRepository{}, reposync.Options{}, fmt.Errorf("a live repository needs its bearer token: %w", err)
	}
	cfg.SysMLV2URL = strings.TrimRight(target, "/")
	if err := cfg.CheckTransport(); err != nil {
		return syncRepository{}, reposync.Options{}, err
	}
	if scope.ProjectID == "" {
		return syncRepository{}, reposync.Options{}, errors.New("the model names no project; annotate it with @IdentityMetadata::ProjectRef { projectId = \"...\"; branch = \"...\"; }")
	}
	if scope.Org != "" && scope.Org != cfg.Org {
		return syncRepository{}, reposync.Options{}, fmt.Errorf("the model is scoped to org %q but the stack is configured for org %q (%s)", scope.Org, cfg.Org, flexo.EnvOrg)
	}
	branch := scope.Branch
	if branch == "" && state != nil {
		branch = state.Branch
	}
	if branch == "" {
		return syncRepository{}, reposync.Options{}, errors.New("a live sync reads one branch; name it in the ProjectRef annotation (branch = \"...\") or the sync state")
	}
	live := flexo.New(cfg).Repository(scope.ProjectID, branch)
	return syncRepository{graph: live.Graph, live: live}, reposync.Options{Representation: flexo.Representation{}}, nil
}

// syncStatePath is -sync-state or <model>.sync.json beside the model; a model
// on stdin has neither, which an apply cannot do without.
func syncStatePath(model string, apply bool) (string, error) {
	if syncState != "" {
		return syncState, nil
	}
	if project.IsStdin(model) {
		if apply {
			return "", errors.New("-sync-apply records the last-seen commit beside the model; with the model on stdin, name the state file with -sync-state")
		}
		return "", nil
	}
	return reposync.StatePath(model), nil
}

// loadSyncGraph reads a graph for the sync: Turtle as-is, the API's element
// form parsed back to its triples, notation converted through the
// identity-carrying RDF mapping.
func loadSyncGraph(path string) (*rdf.Graph, error) {
	format, err := convert.FormatOfPath(path)
	if err != nil {
		return nil, convert.Advise(err, convert.ExtensionAdvice)
	}
	name, data, err := project.ReadFile(path)
	if err != nil {
		return nil, err
	}
	switch format {
	case convert.FormatTurtle:
		return convert.ReadTurtle(name, data)
	case convert.FormatAPIJSON:
		return export.ReadAPIJSON(data)
	case convert.FormatXMI:
		return nil, fmt.Errorf("%s is SysML v1 XMI, which a sync cannot read; migrate it first with `sysml %s -migrate sysml -o model.sysml`", path, path)
	}
	return convert.SysMLToRDF(name, data)
}

// annotation is the model's original text with an about-form ElementId per
// minted id appended, analyzed and ready to write; unnamed elements, which no
// about clause can address, are listed rather than annotated.
type annotation struct {
	path     string
	notation []byte
	clauses  []mintedClause
	unnamed  []reposync.Change
}

// mintedClause is the annotation declaring one minted id.
type mintedClause struct{ id, text string }

// prepareAnnotation builds the annotated notation and checks that it analyzes,
// so the write-back is known good before anything reaches a repository.
func prepareAnnotation(local *rdf.Graph, model string, minted []reposync.Change, path string) (*annotation, error) {
	if len(minted) == 0 {
		return nil, fmt.Errorf("nothing to annotate: no id was minted, so %s would repeat the model unchanged", path)
	}
	if project.IsStdin(model) {
		return nil, errors.New("-sync-annotate keeps the model's text, so the model must be a file, not stdin")
	}
	name, data, err := project.ReadFile(model)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	out.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		out.WriteByte('\n')
	}
	a := &annotation{path: path}
	for _, change := range minted {
		target := annotationPath(local, change.Subject)
		if target == "" {
			a.unnamed = append(a.unnamed, change)
			continue
		}
		clause := identity.ElementIdAbout(target, change.MintedID)
		out.WriteString(clause + "\n")
		a.clauses = append(a.clauses, mintedClause{id: change.MintedID, text: clause})
	}
	a.notation = []byte(out.String())
	if _, err := convert.SysMLToRDF(name, a.notation); err != nil {
		return nil, fmt.Errorf("the annotated notation does not analyze: %w", err)
	}
	return a, nil
}

// write puts the annotated notation at its path — the explicit opt-in write-back.
func (a *annotation) write() error {
	replaced, err := export.WriteFile(a.path, a.notation)
	if err != nil {
		return err
	}
	what := ""
	if replaced {
		what = ", replaced the existing file"
	}
	fmt.Fprintf(os.Stderr, "wrote %s with %d minted id(s) annotated (%d bytes%s)\n", a.path, len(a.clauses), len(a.notation), what)
	return nil
}

// byHand lists the annotations of a model that could not be written, for the
// ids a repository holds.
func (a *annotation) byHand(held map[string]bool) {
	landed := slices.DeleteFunc(slices.Clone(a.clauses), func(clause mintedClause) bool { return !held[clause.id] })
	if len(landed) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "declare the ids the repository now holds by hand so the next sync finds these elements again:")
	for _, clause := range landed {
		fmt.Fprintf(os.Stderr, "  %s\n", clause.text)
	}
}

// annotationPath walks a subject's ownership chain, naming each step by its
// declared name or else its short name; empty when no name reaches the element.
func annotationPath(g *rdf.Graph, subject string) string {
	var segments []string
	seen := make(map[string]bool)
	for current := subject; current != "" && !seen[current]; {
		seen[current] = true
		term := rdf.IRI(current)
		name, ok := g.Lexical(term, rdf.SysML+"declaredName")
		if !ok {
			if name, ok = g.Lexical(term, rdf.SysML+"declaredShortName"); !ok {
				return ""
			}
		}
		segments = append([]string{source.NameText(name)}, segments...)
		owner, ok := g.Object(term, rdf.SysML+"owningNamespace")
		if !ok {
			break
		}
		current = owner.Value
	}
	return strings.Join(segments, "::")
}
