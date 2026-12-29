package writethrough

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// analysis is one state of a model of several projects, resolved.
type analysis struct {
	resolver *resolve.Resolver
	model    *semantics.Model
	ids      *identity.Table
}

// element addresses an element within the whole model: its project and its
// effective id there.
type element struct {
	project reposync.Scope // without the branch
	id      string
}

// analyze resolves the model a graph states, from its source text where it carries any.
func analyze(graph *rdf.Graph) (*analysis, error) {
	notation, err := convert.FromGraph(graph, convert.FormatSysML)
	if err != nil {
		return nil, fmt.Errorf("write the model its views are evaluated over: %w", err)
	}
	file := source.New("writethrough.sysml", notation)
	p := parser.New(file)
	root := p.ParseFile()
	if err := convert.SyntaxErrorOf(file.Name(), file, p.Diagnostics); err != nil {
		return nil, err
	}
	resolver, model, ids := export.AnalyzeDocument(file, root)
	return &analysis{resolver: resolver, model: model, ids: ids}, nil
}

// library reports whether an id is a library element's.
func (a *analysis) library() func(id string) bool {
	catalog := identity.SharedLibraryCatalog(a.resolver.Index())
	return func(id string) bool {
		_, ok := catalog().Element(id)
		return ok
	}
}

// structureOf is a graph without its source text, which restates the document as it was before the
// graph was edited, and its line comments.
func structureOf(graph *rdf.Graph) *rdf.Graph {
	structure := rdf.NewGraphWithCapacity(graph.Len())
	for _, triple := range graph.Triples() {
		if name := triple.Predicate.Value; !strings.HasPrefix(name, rdf.OpenSysML+"source") && !strings.HasPrefix(name, rdf.OpenSysML+"note") &&
			triple.Object.Value != rdf.OpenSysML+"Note" {
			structure.AddTriple(triple)
		}
	}
	return structure
}

// elementOf addresses a symbol of the model; false for one no project holds.
func (a *analysis) elementOf(sym *symbols.Symbol) (element, bool) {
	info, ok := a.ids.Info(sym)
	if !ok || info.Scope == nil || info.EffectiveID == "" {
		return element{}, false
	}
	return element{project: reposync.Scope{Org: info.Scope.Org, ProjectID: info.Scope.ProjectID}, id: info.EffectiveID}, true
}

// exposures maps each element a view of another project exposes to the
// qualified names of those views, in declaration order.
func (a *analysis) exposures() (map[element][]string, error) {
	shown := map[element][]string{}
	for _, sym := range a.ids.Symbols() {
		if !semantics.IsView(sym) {
			continue
		}
		view, ok := a.elementOf(sym)
		if !ok {
			continue
		}
		members, err := a.model.ExposedMembers(sym)
		if err != nil {
			return nil, err
		}
		info, _ := a.ids.Info(sym)
		for _, member := range members {
			if at, ok := a.elementOf(member); ok && at.project != view.project {
				shown[at] = append(shown[at], info.FQN)
			}
		}
	}
	return shown, nil
}

// selection is the variants one usage selects, of the variation it configures.
type selection struct {
	variants []string // each variant's project and id, sorted
	names    []string // their qualified names, for the report
	// configured is the element whose feature the usage redefines, when the
	// variation is one: adding or dropping such a usage reconfigures it.
	configured   element
	reconfigures bool
}

// selections finds the usages that select a variant: valued by one, or
// specializing one. An enumerated value is data, not a configuration.
func (a *analysis) selections() map[element]selection {
	out := map[element]selection{}
	for _, sym := range a.ids.Symbols() {
		at, ok := a.elementOf(sym)
		if !ok || semantics.DeclaresVariant(sym) {
			continue
		}
		var found selection
		for _, variant := range a.selected(sym) {
			point := a.model.VariationPointOwning(variant)
			if point == nil || !semantics.DeclaresVariant(variant) {
				continue
			}
			found.variants = append(found.variants, a.keyOf(variant))
			found.names = append(found.names, a.nameOf(variant))
			if _, isUsage := point.Decl.(*ast.Usage); isUsage && sym.OwnerScope != nil {
				found.configured, found.reconfigures = a.elementOf(sym.OwnerScope.Owner())
			}
		}
		if len(found.variants) > 0 {
			slices.Sort(found.variants)
			found.variants = slices.Compact(found.variants)
			slices.Sort(found.names)
			found.names = slices.Compact(found.names)
			out[at] = found
		}
	}
	return out
}

// selected lists what a usage is valued by and directly specializes.
func (a *analysis) selected(sym *symbols.Symbol) []*symbols.Symbol {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return nil
	}
	out := slices.Clone(a.model.DeclaredSupertypes(sym))
	if usage.Value != nil && sym.OwnerScope != nil {
		if value, ok := a.resolver.ResolveTarget(sym.OwnerScope, usage.Value); ok {
			out = append(out, value)
		}
	}
	return out
}

// keyOf identifies a variant across a rename of what holds it.
func (a *analysis) keyOf(sym *symbols.Symbol) string {
	if at, ok := a.elementOf(sym); ok {
		return at.project.Org + "\x00" + at.project.ProjectID + "\x00" + at.id
	}
	return a.nameOf(sym)
}

func (a *analysis) nameOf(sym *symbols.Symbol) string {
	if info, ok := a.ids.Info(sym); ok {
		return info.FQN
	}
	return sym.Name
}
