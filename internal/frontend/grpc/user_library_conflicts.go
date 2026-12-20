package grpc

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const userLibraryBindingChanged = "user-library-binding-changed"

// userLibraryBindingCheck compares bindings on private scopes because
// PrepareBatch links metadata into the scope trees it analyzes.
type userLibraryBindingCheck struct {
	standard        func() *symbols.Index
	combined        *symbols.Index
	docs            []*CachedDocument
	mode            diag.ConformanceMode
	baseline        []userLibraryDocumentBindings
	localLibrary    bool
	names, segments map[string]bool
	segmentUses     symbols.SegmentUses
}

func newUserLibraryBindingCheck(standard func() *symbols.Index, docs []*CachedDocument, mode diag.ConformanceMode, text source.Lookup, combined *symbols.Index, passReads map[string]*resolve.Reads, uses symbols.SegmentUses) *userLibraryBindingCheck {
	check := &userLibraryBindingCheck{standard: standard, combined: combined, docs: slices.Clone(docs), mode: mode}
	slices.SortFunc(check.docs, compareUserLibraryDocuments)
	check.names, check.segments = map[string]bool{}, map[string]bool{}
	check.segmentUses = uses
	observed := combined.RecordingSegmentUses(uses)
	for _, doc := range check.docs {
		sites, bindingReads := collectUserLibraryBindings(doc, observed, text)
		recorded := []*resolve.Reads{passReads[doc.Source.Name()], bindingReads}
		check.baseline = append(check.baseline, userLibraryDocumentBindings{sites: sites, reads: recorded})
		for _, reads := range recorded {
			if reads == nil {
				continue
			}
			for _, name := range reads.Names {
				check.names[name] = true
			}
			for _, segment := range reads.Segments {
				check.segments[segment] = true
			}
		}
	}
	check.localLibrary = !slices.ContainsFunc(check.docs, hasUnboundedLibraryLookup)
	return check
}

func compareUserLibraryDocuments(left, right *CachedDocument) int {
	return cmp.Compare(left.Source.Name(), right.Source.Name())
}

func (c *userLibraryBindingCheck) check(ctx context.Context, project []*CachedDocument, text source.Lookup) ([]diag.Diagnostic, error) {
	if len(project) == 0 || len(c.docs) == 0 {
		return nil, ctx.Err()
	}
	reusable, err := c.canReuse(ctx, project)
	if err != nil || reusable {
		return nil, err
	}
	return c.compare(ctx, project, text)
}

func (c *userLibraryBindingCheck) compare(ctx context.Context, project []*CachedDocument, text source.Lookup) ([]diag.Diagnostic, error) {
	current, err := c.analyze(ctx, project, text)
	if err != nil {
		return nil, err
	}
	for i, baseline := range c.baseline {
		file := c.docs[i].Source
		after := current[i]
		if len(baseline.sites) != len(after.sites) {
			return []diag.Diagnostic{bindingChangeDiagnostic(file, c.docs[i].Root.Span(), "the set of binding sites changed")}, nil
		}
		for j, before := range baseline.sites {
			if before.span != after.sites[j].span || !slices.Equal(before.targets, after.sites[j].targets) {
				return []diag.Diagnostic{bindingChangeDiagnostic(file, before.span, before.description)}, nil
			}
		}
		for _, finding := range after.errors {
			if !slices.Contains(baseline.errors, finding) {
				return []diag.Diagnostic{bindingChangeDiagnostic(file, finding.span, finding.message)}, nil
			}
		}
	}
	return nil, nil
}

func bindingChangeDiagnostic(file *source.SourceFile, span source.Span, description string) diag.Diagnostic {
	position := file.Lines().PosAt(span.Offset)
	return diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message:  fmt.Sprintf("the project changes the user library in %q at %d:%d: %s", file.Name(), position.Line, position.Col, description),
		Code:     userLibraryBindingChanged,
		Source:   "user-library",
	}
}

type userLibraryDocumentBindings struct {
	sites  []userLibraryBindingSite
	errors []userLibraryBindingError
	reads  []*resolve.Reads
}

type userLibraryBindingSite struct {
	span        source.Span
	description string
	targets     []userLibraryBindingTarget
}

// Pointers differ between indexes. Kind and name distinguish synthesized
// symbols that share their origin's declaration span.
type userLibraryBindingTarget struct {
	document string
	span     source.Span
	kind     symbols.SymbolKind
	name     string
}

type userLibraryBindingError struct {
	span    source.Span
	code    string
	message string
}

// canReuse records the changes after actual wildcard expansion: a project with
// a distinct file and package name can still surface a name the library reads.
func (c *userLibraryBindingCheck) canReuse(ctx context.Context, project []*CachedDocument) (bool, error) {
	idx := symbols.NewOverlay(c.combined)
	files := make(map[string]*source.SourceFile, len(project))
	idx.TrackChanges()
	for _, doc := range project {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		name := doc.Source.Name()
		if _, found := slices.BinarySearchFunc(c.docs, name, func(doc *CachedDocument, name string) int {
			return cmp.Compare(doc.Source.Name(), name)
		}); found {
			return false, fmt.Errorf("document %q conflicts with a user library document", name)
		}
		if err := addUserLibraryDocument(idx, files, doc); err != nil {
			return false, err
		}
	}
	idx.ExpandWildcardImports()
	return c.unchanged(ctx, idx, idx.TakeChanges(), project)
}

// unchanged uses the actual project delta for fresh and restored models.
// Incremental models compare against the original base in canReuse.
func (c *userLibraryBindingCheck) unchanged(ctx context.Context, idx *symbols.Index, changes symbols.Changes, project []*CachedDocument) (bool, error) {
	roots := c.separateProjectNamespaces(project)
	isolated := roots != nil && c.changesStayInNamespaces(idx, &changes, roots)
	for _, doc := range c.baseline {
		for _, reads := range doc.reads {
			if reads == nil {
				return false, nil
			}
			selected := *reads
			if isolated {
				// Only broad enumerations changed. Keep exact name, suffix
				// and document dependencies for lookups with a wider scope.
				selected.All = false
				selected.Spellings = false
			}
			if selected.Stale(changes) {
				return false, nil
			}
		}
	}
	return true, ctx.Err()
}

// separateProjectNamespaces excludes projects that can contribute to
// existing namespaces through global relationships or visible imports.
func (c *userLibraryBindingCheck) separateProjectNamespaces(project []*CachedDocument) map[string]bool {
	if !c.localLibrary {
		return nil
	}
	roots := make(map[string]bool, len(project))
	for _, doc := range project {
		if doc.Root == nil || len(doc.ParseDiags) != 0 || len(doc.Root.Members) != 1 || c.combined.DocumentRoot(doc.Source.Name()) != nil {
			return nil
		}
		member, ok := doc.Root.Members[0].(*ast.Membership)
		if !ok {
			return nil
		}
		pkg, ok := member.Member.(*ast.Package)
		if !ok || !ordinaryProjectPackage(pkg) {
			return nil
		}
		name := pkg.Ident.Name
		if roots[name] || len(c.combined.RegisteredUnder(name)) != 0 || !projectPackageIsLocal(pkg) {
			return nil
		}
		roots[name] = true
	}
	return roots
}

func ordinaryProjectPackage(pkg *ast.Package) bool {
	return !pkg.IsLibrary && !pkg.IsStandard && len(pkg.Prefixes) == 0 && pkg.Ident.Name != "" &&
		!pkg.Ident.HasShortName() && !strings.Contains(pkg.Ident.Name, "::")
}

func projectPackageIsLocal(pkg *ast.Package) bool {
	local := true
	ast.Inspect(pkg, func(node ast.Node) bool {
		if !local {
			return false
		}
		switch n := node.(type) {
		case *ast.Package:
			local = !n.IsLibrary && !n.IsStandard
		case *ast.Import:
			local = n.Visibility == ast.VisibilityPrivate && !n.IsAll && !n.IsRecursive && !n.IsExpose
		case *ast.PrefixMetadata:
			local = false
		case *ast.Comment:
			local = len(n.About) == 0
		case *ast.Relationship:
			local = n.Kind != ast.RelAnnotates
		case *ast.QualifiedName:
			local = !n.Global
		}
		return local
	})
	return local
}

func hasUnboundedLibraryLookup(doc *CachedDocument) bool {
	for _, member := range doc.Root.Members {
		if _, ok := member.(*ast.Import); ok {
			return true
		}
	}
	unbounded := false
	ast.Inspect(doc.Root, func(node ast.Node) bool {
		if name, ok := node.(*ast.QualifiedName); ok && name.Global {
			unbounded = true
		}
		return !unbounded
	})
	return unbounded
}

func (c *userLibraryBindingCheck) changesStayInNamespaces(idx *symbols.Index, changes *symbols.Changes, roots map[string]bool) bool {
	scopeOf := func(name string) string {
		root, _, _ := strings.Cut(name, "::")
		return root
	}
	for namespace := range changes.Namespaces {
		if namespace != "" && !roots[scopeOf(namespace)] {
			return false
		}
	}
	for name := range changes.Names {
		if !roots[scopeOf(name)] {
			return false
		}
	}
	delete(changes.Namespaces, "")
	for name := range changes.Names {
		// Only recorded reads warrant resolving a name. Private imports
		// are invisible to suffix searches from outside the package.
		relevant := c.names[name] || (c.segments[symbols.LastSegment(name)] && !c.segmentUses.UnaffectedByAddition(c.combined, idx, name))
		if !relevant || len(idx.LookupQualified(name)) == 0 {
			delete(changes.Names, name)
		}
	}
	return true
}

func addUserLibraryDocument(idx *symbols.Index, files map[string]*source.SourceFile, doc *CachedDocument) error {
	file := doc.Source
	name := file.Name()
	if _, exists := files[name]; exists {
		return fmt.Errorf("document %q conflicts with a user library document", name)
	}
	files[name] = file
	idx.AddDocumentWithKind(name, doc.Root, file.Kind())
	return nil
}

func (c *userLibraryBindingCheck) analyze(ctx context.Context, project []*CachedDocument, text source.Lookup) ([]userLibraryDocumentBindings, error) {
	idx := symbols.NewOverlay(c.standard())
	all := make([]*CachedDocument, 0, len(c.docs)+len(project))
	all = append(all, c.docs...)
	all = append(all, project...)
	slices.SortFunc(all, compareUserLibraryDocuments)
	names := make([]string, 0, len(all))
	files := make(map[string]*source.SourceFile, len(all))
	for _, doc := range all {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := addUserLibraryDocument(idx, files, doc); err != nil {
			return nil, err
		}
		names = append(names, doc.Source.Name())
	}
	idx.ExpandWildcardImports()
	text = source.TextOf(files, text)
	batch := &passes.Batch{Documents: names, Gathers: passes.NewGathers(), Source: text}
	passes.PrepareBatch(idx, batch)
	bindings := make([]userLibraryDocumentBindings, 0, len(c.docs))
	for _, doc := range c.docs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := doc.Source.Name()
		options := passes.Options{Conformance: c.mode, Context: ctx, ModelHygiene: true}
		findings, _, _ := passes.AnalyzeInBatch(name, doc.Source.Kind(), doc.Root, doc.Diagnostics, idx, options, batch)
		var errors []userLibraryBindingError
		for _, finding := range findings {
			if finding.Blocking() {
				errors = append(errors, userLibraryBindingError{finding.Span, finding.Code, finding.Message})
			}
		}
		sites, _ := collectUserLibraryBindings(doc, idx, text)
		bindings = append(bindings, userLibraryDocumentBindings{sites: sites, errors: errors})
	}
	return bindings, ctx.Err()
}

func collectUserLibraryBindings(doc *CachedDocument, idx *symbols.Index, text source.Lookup) ([]userLibraryBindingSite, *resolve.Reads) {
	resolver := resolve.NewRecording(idx)
	model := passes.NewTypedModel(resolver)
	model.SetSourceText(text)
	resolver.SetModel(model)
	name := doc.Source.Name()
	var sites []userLibraryBindingSite
	resolver.InDocument(name, func() {
		resolver.LinkMetadataBodies(name)
		resolver.ResolveDocument(name, doc.Root)
		scope := resolver.Index().DocumentRoot(name)
		for _, ref := range resolve.RunReferences(doc.Root, scope) {
			sites = append(sites, referenceBinding(resolver, model, ref))
		}
		collectUserLibraryScopeBindings(&sites, resolver, model, scope)
	})
	if reads, ok := resolver.ReadsOf(name); ok {
		return sites, &reads
	}
	return sites, nil
}

func referenceBinding(resolver *resolve.Resolver, model *semantics.Model, ref resolve.Reference) userLibraryBindingSite {
	site := userLibraryBindingSite{span: ref.QN.Span(), description: fmt.Sprintf("binding of %q changed", ref.QN.Text())}
	sym, _ := resolver.ResolveReference(ref)
	site.targets = append(site.targets, userLibraryTarget(sym))
	for i := range ref.QN.Parts {
		part, _ := resolver.PartSymbol(ref.QN, i)
		site.targets = append(site.targets, userLibraryTarget(part))
	}
	if ref.Invocation != nil {
		selection := passes.SelectInvocation(resolver, model, ref.Scope, ref.Invocation, semantics.CallSite(ref))
		if selection != nil {
			site.targets = append(site.targets, userLibraryTarget(selection.Called()))
			site.targets = append(site.targets, userLibraryTargets(selection.Tied)...)
		}
	}
	return site
}

func collectUserLibraryScopeBindings(sites *[]userLibraryBindingSite, resolver *resolve.Resolver, model *semantics.Model, scope *symbols.Scope) {
	if scope == nil {
		return
	}
	for _, imp := range scope.Imports() {
		*sites = append(*sites, userLibraryBindingSite{
			span: imp.Span(), description: "imported memberships changed",
			targets: sortedUserLibraryTargets(resolver.ImportedMemberships(scope, imp)),
		})
	}
	for _, sym := range scope.AllMembers() {
		targets := userLibraryTargets(model.DirectSupertypes(sym))
		targets = append(targets, userLibraryBindingTarget{})
		targets = append(targets, userLibraryTargets(model.ImplicitGenerals(sym))...)
		targets = append(targets, userLibraryBindingTarget{})
		targets = append(targets, userLibraryTargets(model.FeatureTypeSetWithImplied(sym))...)
		*sites = append(*sites, userLibraryBindingSite{
			span: sym.DeclSpan, description: fmt.Sprintf("generalizations or types of %q changed", sym.Name),
			targets: targets,
		})
	}
	for _, child := range scope.Children() {
		collectUserLibraryScopeBindings(sites, resolver, model, child)
	}
}

func userLibraryTarget(sym *symbols.Symbol) userLibraryBindingTarget {
	if sym == nil {
		return userLibraryBindingTarget{}
	}
	return userLibraryBindingTarget{sym.DocName, sym.DeclSpan, sym.Kind, sym.Name}
}

func userLibraryTargets(syms []*symbols.Symbol) []userLibraryBindingTarget {
	targets := make([]userLibraryBindingTarget, 0, len(syms))
	for _, sym := range syms {
		targets = append(targets, userLibraryTarget(sym))
	}
	return targets
}

func sortedUserLibraryTargets(syms []*symbols.Symbol) []userLibraryBindingTarget {
	targets := userLibraryTargets(syms)
	sort.Slice(targets, func(i, j int) bool {
		a, b := targets[i], targets[j]
		if a.document != b.document {
			return a.document < b.document
		}
		if a.span.Offset != b.span.Offset {
			return a.span.Offset < b.span.Offset
		}
		if a.span.Len != b.span.Len {
			return a.span.Len < b.span.Len
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return a.name < b.name
	})
	return targets
}
