package docplan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	documentBaseFQN    = "DocumentQueries::Document"
	sectionBaseFQN     = "DocumentQueries::Section"
	paragraphBaseFQN   = "DocumentQueries::Paragraph"
	tableBaseFQN       = "DocumentQueries::Table"
	listBaseFQN        = "DocumentQueries::List"
	definitionsBaseFQN = "DocumentQueries::Definitions"
	formulaBaseFQN     = "DocumentQueries::Formula"
	diagramBaseFQN     = "DocumentQueries::Diagram"
	imageBaseFQN       = "DocumentQueries::Image"
	runBaseFQN         = "DocumentQueries::Run"
	spanBaseFQN        = "DocumentQueries::Span"
	linkBaseFQN        = "DocumentQueries::Link"
	refBaseFQN         = "DocumentQueries::Ref"

	columnRunBaseFQN  = "DocumentQueries::ColumnRun"
	spanColumnBaseFQN = "DocumentQueries::SpanColumn"
	linkColumnBaseFQN = "DocumentQueries::LinkColumn"
)

// diagramSourceName is the reference member a diagram names its view or
// target element through.
const diagramSourceName = "source"

type compiler struct {
	// convert parses a markup body, its converter stopped once the compilation is.
	convert  func(language markup.Parser, body string) ([]markup.Block, error)
	index    *symbols.Index
	model    *semantics.Model
	resolver *resolve.Resolver
	document string
	entry    *symbols.Symbol
	bases    bases
	stack    []string
	targets  map[*symbols.Symbol]refTarget
	parsed   map[*symbols.Symbol]*parsedBody
	outlines map[*symbols.Symbol]*markupOutline
	// lenient leaves a body whose converter is missing unchecked, warning once per
	// language and scanned document (entry, or another whose outline is read).
	lenient     bool
	scanned     *symbols.Symbol
	unchecked   []*Error
	uncheckedBy map[uncheckedKey]*Error
}

type uncheckedKey struct {
	document *symbols.Symbol
	language string
}

type bases struct {
	document    *symbols.Symbol
	section     *symbols.Symbol
	paragraph   *symbols.Symbol
	table       *symbols.Symbol
	list        *symbols.Symbol
	definitions *symbols.Symbol
	formula     *symbols.Symbol
	diagram     *symbols.Symbol
	image       *symbols.Symbol
	run         *symbols.Symbol
	span        *symbols.Symbol
	link        *symbols.Symbol
	ref         *symbols.Symbol

	columnRun  *symbols.Symbol
	spanColumn *symbols.Symbol
	linkColumn *symbols.Symbol
}

// refTarget is one referenceable target: the document that owns it ("" for
// the planned document), the named path from that document's root (empty for
// a document root), and the label a reference without text falls back to.
type refTarget struct {
	document string
	path     []string
	label    string
	element  string
}

// IsDocumentDefinition reports whether sym specializes DocumentQueries::Document.
func IsDocumentDefinition(index *symbols.Index, model *semantics.Model, sym *symbols.Symbol) bool {
	base := libraryBase(index, documentBaseFQN)
	return base != nil && sym != nil && sym != base &&
		sym.Kind == symbols.SymbolPartDef && model != nil && model.Conforms(sym, base)
}

// ReadsBody reports whether a document plan reads the body of the textual
// representation rep: one owned, at any depth, by a document, section or paragraph.
func ReadsBody(index *symbols.Index, model *semantics.Model, rep *symbols.Symbol) bool {
	if rep == nil || rep.Kind != symbols.SymbolTextualRepresentation || model == nil {
		return false
	}
	var bases []*symbols.Symbol
	for _, fqn := range []string{documentBaseFQN, sectionBaseFQN, paragraphBaseFQN} {
		if base := libraryBase(index, fqn); base != nil {
			bases = append(bases, base)
		}
	}
	for owner := rep.Owner(); owner != nil; owner = owner.Owner() {
		for _, base := range bases {
			if owner != base && model.Conforms(owner, base) {
				return true
			}
		}
	}
	return false
}

// QueryTarget resolves the query definition a calc usage is typed by, following
// redefinition lineage; nil when it is not typed by a query definition.
func QueryTarget(index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, usage *symbols.Symbol) *symbols.Symbol {
	if index == nil || model == nil || resolver == nil || usage == nil || usage.Kind != symbols.SymbolCalcUsage {
		return nil
	}
	c := &compiler{index: index, model: model, resolver: resolver}
	target := c.typingTarget(usage)
	if target == nil || !queryplan.IsQueryDefinition(index, model, target) {
		return nil
	}
	return target
}

// QueryReference plans the calc usage of a content block as Compile does: the
// query it is typed by, compiled, with the values the usage binds to its
// parameters. The error is the one that refuses the document.
func QueryReference(index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, usage *symbols.Symbol) (*QueryRef, error) {
	if index == nil || model == nil || resolver == nil || usage == nil || usage.Kind != symbols.SymbolCalcUsage {
		return nil, &Error{Kind: ErrorInvalidContext}
	}
	c := &compiler{index: index, model: model, resolver: resolver}
	return c.compileQueryUsage(usage.Owner(), usage)
}

// Compile compiles a document definition into an immutable document plan.
func Compile(index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol) (*Plan, error) {
	return CompileContext(context.Background(), index, model, resolver, entry)
}

// CompileContext is Compile stopped by ctx: once it is done, a markup body's
// converter is stopped and the error wraps the context's, naming no body.
func CompileContext(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol) (*Plan, error) {
	plan, _, err := compile(ctx, index, model, resolver, entry, false)
	return plan, err
}

// Validate plans entry as Compile does, except that a markup body whose
// converter is missing is left unchecked and reported as a warning, one per
// language, so the rest of the document is still checked. A rendering needs
// every body parsed and uses Compile, which stops at such a body.
func Validate(index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol) (warnings []*Error, err error) {
	return ValidateContext(context.Background(), index, model, resolver, entry)
}

// ValidateContext is Validate stopped by ctx, as CompileContext is Compile:
// a stopped validation answers no warnings, its report being partial.
func ValidateContext(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol) (warnings []*Error, err error) {
	_, warnings, err = compile(ctx, index, model, resolver, entry, true)
	return warnings, err
}

// compile plans entry, and answers a done ctx alone: whatever a body failed
// with once its converter was stopped says nothing of the document.
func compile(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol, lenient bool) (*Plan, []*Error, error) {
	plan, warnings, err := compileIn(ctx, index, model, resolver, entry, lenient)
	if stopped := ctx.Err(); stopped != nil {
		return nil, nil, fmt.Errorf("document planning stopped: %w", stopped)
	}
	return plan, warnings, err
}

func compileIn(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, entry *symbols.Symbol, lenient bool) (*Plan, []*Error, error) {
	if index == nil || model == nil || resolver == nil {
		return nil, nil, &Error{Kind: ErrorInvalidContext}
	}
	all := bases{
		document:    libraryBase(index, documentBaseFQN),
		section:     libraryBase(index, sectionBaseFQN),
		paragraph:   libraryBase(index, paragraphBaseFQN),
		table:       libraryBase(index, tableBaseFQN),
		list:        libraryBase(index, listBaseFQN),
		definitions: libraryBase(index, definitionsBaseFQN),
		formula:     libraryBase(index, formulaBaseFQN),
		diagram:     libraryBase(index, diagramBaseFQN),
		image:       libraryBase(index, imageBaseFQN),
		run:         libraryBase(index, runBaseFQN),
		span:        libraryBase(index, spanBaseFQN),
		link:        libraryBase(index, linkBaseFQN),
		ref:         libraryBase(index, refBaseFQN),

		columnRun:  libraryBase(index, columnRunBaseFQN),
		spanColumn: libraryBase(index, spanColumnBaseFQN),
		linkColumn: libraryBase(index, linkColumnBaseFQN),
	}
	if all.document == nil || all.section == nil || all.paragraph == nil ||
		all.table == nil || all.list == nil || all.definitions == nil || all.formula == nil || all.diagram == nil || all.image == nil ||
		all.run == nil || all.span == nil || all.link == nil || all.ref == nil ||
		all.columnRun == nil || all.spanColumn == nil || all.linkColumn == nil {
		return nil, nil, &Error{Kind: ErrorLibraryUnavailable}
	}
	name := symbols.FQNOf(entry)
	if entry == nil || entry == all.document || entry.Kind != symbols.SymbolPartDef || !model.Conforms(entry, all.document) {
		return nil, nil, &Error{Kind: ErrorNotDocumentDefinition, Document: name, Origin: entry.Origin()}
	}
	c := &compiler{
		convert: func(language markup.Parser, body string) ([]markup.Block, error) {
			return language.Parse(ctx, body)
		},
		index:    index,
		model:    model,
		resolver: resolver,
		document: name,
		entry:    entry,
		bases:    all,
		targets:  make(map[*symbols.Symbol]refTarget),
		parsed:   make(map[*symbols.Symbol]*parsedBody),
		outlines: make(map[*symbols.Symbol]*markupOutline),

		lenient:     lenient,
		scanned:     entry,
		uncheckedBy: make(map[uncheckedKey]*Error),
	}
	title, err := c.requiredText(entry, "title", ErrorMissingTitle)
	if err != nil {
		return nil, c.unchecked, err
	}
	content, err := c.compileMembers(entry)
	if err != nil {
		return nil, c.unchecked, err
	}
	if err := c.resolveRefs(content); err != nil {
		return nil, c.unchecked, err
	}
	return &Plan{
		compiled: true,
		name:     name,
		title:    title,
		content:  content,
		origin:   entry.Origin(),
	}, c.unchecked, nil
}

func libraryBase(index *symbols.Index, fqn string) *symbols.Symbol {
	if index == nil {
		return nil
	}
	matches := symbols.PreferDeclared(index.LookupLibrary(fqn))
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}

// compileMembers compiles the ordered structural members of a document
// definition or a section usage.
func (c *compiler) compileMembers(owner *symbols.Symbol) ([]Content, error) {
	content := make([]Content, 0)
	for _, member := range c.effectiveMembers(owner) {
		if member.Kind == symbols.SymbolPartUsage && c.isContent(member) {
			c.stack = append(c.stack, c.effectiveName(member))
			node, err := c.compileContent(member)
			if err != nil {
				c.stack = c.stack[:len(c.stack)-1]
				return nil, err
			}
			c.registerTarget(member, refTarget{
				path:  append([]string(nil), c.stack...),
				label: contentLabel(node),
			})
			c.stack = c.stack[:len(c.stack)-1]
			content = append(content, node)
			continue
		}
		if member.Kind == symbols.SymbolTextualRepresentation && !c.index.Library(member) {
			blocks, err := c.compileMarkupBlocks(owner, member)
			if err != nil {
				return nil, err
			}
			content = append(content, blocks...)
			continue
		}
		if !c.index.Library(member) {
			if err := c.rejectStructural(member); err != nil {
				return nil, err
			}
		}
	}
	return content, nil
}

// registerTarget records a reference target under the content symbol and every
// feature it redefines, transitively, so an inherited reference that resolves
// to a base document's content binds to its effective replacement.
func (c *compiler) registerTarget(member *symbols.Symbol, target refTarget) {
	pending := []*symbols.Symbol{member}
	for i := 0; i < len(pending); i++ {
		sym := pending[i]
		if _, seen := c.targets[sym]; seen {
			continue
		}
		c.targets[sym] = target
		pending = append(pending, c.model.RedefinedFeatures(sym)...)
	}
}

// rejectStructural rejects declarations that cannot appear in a structural
// scope, letting attributes, annotations, and other non-content members
// through.
func (c *compiler) rejectStructural(member *symbols.Symbol) error {
	if member.Kind == symbols.SymbolCalcUsage || member.Kind == symbols.SymbolPartUsage {
		return &Error{
			Kind:     ErrorInvalidContent,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return nil
}

// isContent reports whether a part usage conforms to a document content kind.
func (c *compiler) isContent(member *symbols.Symbol) bool {
	return c.model.Conforms(member, c.bases.document) ||
		c.model.Conforms(member, c.bases.section) ||
		c.model.Conforms(member, c.bases.paragraph) ||
		c.model.Conforms(member, c.bases.table) ||
		c.model.Conforms(member, c.bases.list) ||
		c.model.Conforms(member, c.bases.definitions) ||
		c.model.Conforms(member, c.bases.formula) ||
		c.model.Conforms(member, c.bases.diagram) ||
		c.model.Conforms(member, c.bases.image)
}

func (c *compiler) compileContent(member *symbols.Symbol) (Content, error) {
	switch {
	case c.model.Conforms(member, c.bases.document):
		return Content{}, &Error{
			Kind:     ErrorNestedDocument,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	case c.model.Conforms(member, c.bases.section):
		return c.compileSection(member)
	case c.model.Conforms(member, c.bases.paragraph):
		return c.compileParagraph(member)
	case c.model.Conforms(member, c.bases.table):
		return c.compileTable(member)
	case c.model.Conforms(member, c.bases.list):
		return c.compileList(member)
	case c.model.Conforms(member, c.bases.definitions):
		return c.compileDefinitions(member)
	case c.model.Conforms(member, c.bases.formula):
		return c.compileFormula(member)
	case c.model.Conforms(member, c.bases.diagram):
		return c.compileDiagram(member)
	case c.model.Conforms(member, c.bases.image):
		return c.compileImage(member)
	default:
		return Content{}, &Error{
			Kind:     ErrorInvalidContent,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
}

func (c *compiler) compileSection(member *symbols.Symbol) (Content, error) {
	title, err := c.requiredText(member, "title", ErrorMissingTitle)
	if err != nil {
		return Content{}, err
	}
	children, err := c.compileMembers(member)
	if err != nil {
		return Content{}, err
	}
	return Content{
		kind:     ContentSection,
		name:     c.effectiveName(member),
		title:    title,
		children: children,
		origin:   member.Origin(),
	}, nil
}

func (c *compiler) compileParagraph(member *symbols.Symbol) (Content, error) {
	text, stated, err := c.optionalText(member, "text")
	if err != nil {
		return Content{}, err
	}
	query, err := c.compileQueryRef(member)
	if err != nil {
		return Content{}, err
	}
	runs, err := c.compileRuns(member)
	if err != nil {
		return Content{}, err
	}
	columnRuns, err := c.compileColumnRuns(member, query)
	if err != nil {
		return Content{}, err
	}
	bodies := c.markupBodies(member)
	if len(columnRuns) > 0 && query == nil {
		return Content{}, &Error{
			Kind:     ErrorColumnRunWithoutQuery,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	if len(columnRuns) > 0 && (stated || len(runs) > 0 || len(bodies) > 0) {
		return Content{}, &Error{
			Kind:     ErrorConflictingColumnRuns,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	if len(bodies) > 0 && (stated || query != nil || len(runs) > 0) {
		return Content{}, &Error{
			Kind:     ErrorConflictingRuns,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   bodies[0].Origin(),
		}
	}
	if len(runs) > 0 && (stated || query != nil) {
		return Content{}, &Error{
			Kind:     ErrorConflictingRuns,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	if stated && query != nil {
		return Content{}, &Error{
			Kind:     ErrorConflictingText,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	var unchecked bool
	if len(bodies) > 0 {
		runs, unchecked, err = c.compileParagraphBody(member, bodies)
		if err != nil {
			return Content{}, err
		}
	}
	if !stated && query == nil && len(runs) == 0 && !unchecked {
		return Content{}, &Error{
			Kind:     ErrorMissingText,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:       ContentParagraph,
		name:       c.effectiveName(member),
		text:       text,
		runs:       runs,
		columnRuns: columnRuns,
		query:      query,
		origin:     member.Origin(),
	}, nil
}

// compileColumnRuns compiles the ordered column runs declared in a
// query-backed paragraph or list.
func (c *compiler) compileColumnRuns(member *symbols.Symbol, query *QueryRef) ([]ColumnRun, error) {
	var runs []ColumnRun
	for _, candidate := range c.effectiveMembers(member) {
		if candidate.Kind != symbols.SymbolPartUsage || !c.isColumnRun(candidate) {
			continue
		}
		run, err := c.compileColumnRun(candidate, query)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// isColumnRun reports whether a part usage conforms to a column run kind.
func (c *compiler) isColumnRun(member *symbols.Symbol) bool {
	return c.model.Conforms(member, c.bases.columnRun)
}

// compileColumnRun compiles one column run: a styled span or link template
// applied to each result row.
func (c *compiler) compileColumnRun(member *symbols.Symbol, query *QueryRef) (ColumnRun, error) {
	if err := c.rejectNestedContent(member); err != nil {
		return ColumnRun{}, err
	}
	if err := c.rejectQuery(member); err != nil {
		return ColumnRun{}, err
	}
	span := c.model.Conforms(member, c.bases.spanColumn)
	link := c.model.Conforms(member, c.bases.linkColumn)
	if span == link {
		kind := ErrorInvalidContent
		if span {
			kind = ErrorAmbiguousRun
		}
		return ColumnRun{}, &Error{
			Kind:     kind,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	column, err := c.requiredColumn(member, "column")
	if err != nil {
		return ColumnRun{}, err
	}
	run := ColumnRun{kind: TemplateSpan, column: column, style: StylePlain, origin: member.Origin()}
	if link {
		targetColumn, err := c.requiredColumn(member, "targetColumn")
		if err != nil {
			return ColumnRun{}, err
		}
		run.kind, run.style, run.targetColumn = TemplateLink, "", targetColumn
	} else {
		style, styleStated, err := c.optionalText(member, "style")
		if err != nil {
			return ColumnRun{}, err
		}
		styleColumn, styleColumnStated, err := c.optionalText(member, "styleColumn")
		if err != nil {
			return ColumnRun{}, err
		}
		if styleStated && styleColumnStated {
			return ColumnRun{}, &Error{
				Kind:     ErrorConflictingRunStyle,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Origin:   member.Origin(),
			}
		}
		if styleStated {
			run.style = RunStyle(style)
			if !ValidRunStyle(run.style) {
				return ColumnRun{}, &Error{
					Kind:     ErrorInvalidRunStyle,
					Document: c.document,
					Content:  symbols.FQNOf(member),
					Actual:   style,
					Origin:   member.Origin(),
				}
			}
		}
		if styleColumnStated {
			if styleColumn == "" {
				return ColumnRun{}, &Error{
					Kind:      ErrorMissingRunColumn,
					Document:  c.document,
					Content:   symbols.FQNOf(member),
					Parameter: "styleColumn",
					Origin:    member.Origin(),
				}
			}
			run.style, run.styleColumn = "", styleColumn
		}
	}
	if query != nil {
		if err := c.validateRunColumns(member, query, run); err != nil {
			return ColumnRun{}, err
		}
	}
	return run, nil
}

// requiredColumn reads a column run's required column-name attribute.
func (c *compiler) requiredColumn(member *symbols.Symbol, attribute string) (string, error) {
	name, stated, err := c.optionalText(member, attribute)
	if err != nil {
		return "", err
	}
	if !stated || name == "" {
		return "", &Error{
			Kind:      ErrorMissingRunColumn,
			Document:  c.document,
			Content:   symbols.FQNOf(member),
			Parameter: attribute,
			Origin:    member.Origin(),
		}
	}
	return name, nil
}

// validateRunColumns checks a column run's names against the columns its
// query statically projects.
func (c *compiler) validateRunColumns(member *symbols.Symbol, query *QueryRef, run ColumnRun) error {
	columns, known := staticColumns(query.program, query.entry)
	if !known {
		return nil
	}
	for _, name := range []string{run.column, run.styleColumn, run.targetColumn} {
		if name != "" && !slices.Contains(columns, name) {
			return &Error{
				Kind:     ErrorUnknownRunColumn,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Query:    query.entry,
				Actual:   name,
				Origin:   member.Origin(),
			}
		}
	}
	return nil
}

// compileRuns compiles the ordered inline runs declared in a paragraph.
func (c *compiler) compileRuns(member *symbols.Symbol) ([]Run, error) {
	var runs []Run
	for _, candidate := range c.effectiveMembers(member) {
		if candidate.Kind != symbols.SymbolPartUsage || !c.isRun(candidate) {
			continue
		}
		run, err := c.compileRun(candidate)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// isRun reports whether a part usage conforms to an inline run kind.
func (c *compiler) isRun(member *symbols.Symbol) bool {
	return c.model.Conforms(member, c.bases.run)
}

// compileRun compiles one inline run: a styled span, a link, or a reference.
func (c *compiler) compileRun(member *symbols.Symbol) (Run, error) {
	if err := c.rejectNestedContent(member); err != nil {
		return Run{}, err
	}
	if err := c.rejectQuery(member); err != nil {
		return Run{}, err
	}
	span := c.model.Conforms(member, c.bases.span)
	link := c.model.Conforms(member, c.bases.link)
	ref := c.model.Conforms(member, c.bases.ref)
	if (span && link) || (span && ref) || (link && ref) {
		return Run{}, &Error{
			Kind:     ErrorAmbiguousRun,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	switch {
	case span:
		return c.compileSpanRun(member)
	case link:
		return c.compileLinkRun(member)
	case ref:
		return c.compileRefRun(member)
	default:
		return Run{}, &Error{
			Kind:     ErrorInvalidContent,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
}

func (c *compiler) compileSpanRun(member *symbols.Symbol) (Run, error) {
	text, err := c.requiredRunText(member)
	if err != nil {
		return Run{}, err
	}
	style, stated, err := c.optionalText(member, "style")
	if err != nil {
		return Run{}, err
	}
	runStyle := StylePlain
	if stated {
		runStyle = RunStyle(style)
		if !ValidRunStyle(runStyle) {
			return Run{}, &Error{
				Kind:     ErrorInvalidRunStyle,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   style,
				Origin:   member.Origin(),
			}
		}
	}
	// Blank LaTeX typesets nothing, where blank prose is at least a space.
	if runStyle == StyleMath && strings.TrimSpace(text) == "" {
		return Run{}, &Error{
			Kind:     ErrorMissingRunText,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return Run{kind: RunSpan, text: text, style: runStyle, origin: member.Origin()}, nil
}

func (c *compiler) compileLinkRun(member *symbols.Symbol) (Run, error) {
	text, err := c.requiredRunText(member)
	if err != nil {
		return Run{}, err
	}
	target, stated, err := c.optionalText(member, "target")
	if err != nil {
		return Run{}, err
	}
	if !stated || target == "" {
		return Run{}, &Error{
			Kind:     ErrorMissingLinkTarget,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return Run{kind: RunLink, text: text, target: target, origin: member.Origin()}, nil
}

func (c *compiler) compileRefRun(member *symbols.Symbol) (Run, error) {
	text, _, err := c.optionalText(member, "text")
	if err != nil {
		return Run{}, err
	}
	target, root, err := c.refRunTarget(member)
	if err != nil {
		return Run{}, err
	}
	return Run{kind: RunRef, text: text, refSym: target, refRoot: root, origin: member.Origin()}, nil
}

// requiredRunText reads a run's text attribute, which must be a non-empty
// string.
func (c *compiler) requiredRunText(member *symbols.Symbol) (string, error) {
	text, stated, err := c.optionalText(member, "text")
	if err != nil {
		return "", err
	}
	if !stated || text == "" {
		return "", &Error{
			Kind:     ErrorMissingRunText,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return text, nil
}

// refRunTarget resolves the element a reference run's target names, and the
// usage a dot-notation chain starts from, when the target is one.
func (c *compiler) refRunTarget(member *symbols.Symbol) (*symbols.Symbol, *symbols.Symbol, error) {
	for _, candidate := range c.effectiveMembers(member) {
		if c.effectiveName(candidate) != "target" {
			continue
		}
		resolved, root, stated, err := c.namedTarget(member, candidate, ErrorInvalidRefTarget, ErrorUnknownRefTarget, make(map[*symbols.Symbol]bool))
		if err != nil || stated {
			return resolved, root, err
		}
	}
	return nil, nil, &Error{
		Kind:     ErrorMissingRefTarget,
		Document: c.document,
		Content:  symbols.FQNOf(member),
		Origin:   member.Origin(),
	}
}

// chainRoot resolves the usage a feature chain's innermost operand names.
func (c *compiler) chainRoot(scope *symbols.Scope, chain *ast.FeatureChainExpr) *symbols.Symbol {
	operand := chain.Operand
	for {
		inner, ok := operand.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		operand = inner.Operand
	}
	if reference, ok := operand.(*ast.FeatureReference); ok {
		operand = reference.Name
	}
	name, ok := operand.(*ast.QualifiedName)
	if !ok {
		return nil
	}
	resolved, ok := c.resolver.ResolveQualified(scope, name)
	if !ok || resolved == nil {
		return nil
	}
	if canonical, ok := c.resolver.ResolveAliasTarget(resolved); ok {
		return canonical
	}
	return resolved
}

// qualifiedRoot returns the deepest document definition a resolved qualified
// target's written prefix names, so an inherited block links to the document
// the author wrote rather than the base declaring it.
func (c *compiler) qualifiedRoot(name *ast.QualifiedName) *symbols.Symbol {
	for i := len(name.Parts) - 2; i >= 0; i-- {
		sym, ok := c.resolver.PartSymbol(name, i)
		if !ok || sym == nil {
			continue
		}
		if canonical, ok := c.resolver.ResolveAliasTarget(sym); ok {
			sym = canonical
		}
		if sym.Kind == symbols.SymbolPartDef && c.model.Conforms(sym, c.bases.document) {
			return sym
		}
	}
	return nil
}

// rejectQuery rejects a query declared in content that renders no query rows:
// an inline run, or a diagram, which renders a view.
func (c *compiler) rejectQuery(member *symbols.Symbol) error {
	for _, candidate := range c.effectiveMembers(member) {
		if candidate.Kind == symbols.SymbolCalcUsage {
			return &Error{
				Kind:     ErrorInvalidContent,
				Document: c.document,
				Content:  symbols.FQNOf(candidate),
				Origin:   candidate.Origin(),
			}
		}
	}
	return nil
}

// contentLabel is what a reference without text renders: the target's title,
// caption, or declared name.
func contentLabel(node Content) string {
	if node.title != "" {
		return node.title
	}
	if node.caption != "" {
		return node.caption
	}
	return node.name
}

// resolveRefs resolves every reference run against the compiled content tree,
// filling its named path and fallback label.
func (c *compiler) resolveRefs(content []Content) error {
	for i := range content {
		if err := c.resolveRunRefs(content[i].runs); err != nil {
			return err
		}
		for _, item := range content[i].items {
			if err := c.resolveRunRefs(item.runs); err != nil {
				return err
			}
		}
		if err := c.resolveRefs(content[i].children); err != nil {
			return err
		}
	}
	return nil
}

// resolveRunRefs stamps the reference runs among runs in place.
func (c *compiler) resolveRunRefs(runs []Run) error {
	for r := range runs {
		run := &runs[r]
		if run.kind != RunRef {
			continue
		}
		target, ok := c.targets[run.refSym]
		if run.refName != "" {
			target, ok = c.markupSectionTarget(run)
		}
		if !ok {
			cross, err := c.crossDocumentTarget(run)
			if err != nil {
				return err
			}
			target = cross
		}
		for _, segment := range target.path {
			if segment == "" {
				return &Error{
					Kind:     ErrorInvalidRefTarget,
					Document: c.document,
					Content:  symbols.FQNOf(run.refSym),
					Actual:   "an anonymous content block",
					Origin:   run.origin,
				}
			}
		}
		run.ref = append([]string(nil), target.path...)
		run.refDocument = target.document
		run.refElement = target.element
		if run.text == "" {
			run.text = target.label
			run.defaultText = true
		}
	}
	return nil
}

// crossDocumentTarget resolves a reference whose target lives outside the
// planned document: another document definition's root or one of its named
// content blocks, or a model element of neither, labelled by its name.
func (c *compiler) crossDocumentTarget(run *Run) (refTarget, error) {
	sym := run.refSym
	if root, err := c.documentRootTarget(sym, run); root != nil || err != nil {
		if err != nil {
			return refTarget{}, err
		}
		label, stated, err := c.optionalText(root, "title")
		if err != nil {
			return refTarget{}, err
		}
		if !stated || label == "" {
			label = c.effectiveName(root)
		}
		return refTarget{document: symbols.FQNOf(root), label: label}, nil
	}
	destination, err := c.chainRootDocument(run)
	if err != nil {
		return refTarget{}, err
	}
	var path []string
	node := sym
	for node != nil && node.Kind == symbols.SymbolPartUsage && c.isContent(node) {
		path = append([]string{c.effectiveName(node)}, path...)
		owner := (*symbols.Symbol)(nil)
		if node.OwnerScope != nil {
			owner = node.OwnerScope.Owner()
		}
		if owner != nil && owner != c.entry && owner.Kind == symbols.SymbolPartDef && c.model.Conforms(owner, c.bases.document) {
			label, err := c.crossContentLabel(sym)
			if err != nil {
				return refTarget{}, err
			}
			// A chain through a typed usage targets the usage's document,
			// not the base definition declaring the inherited block.
			if destination == nil {
				destination = owner
			}
			if destination == c.entry {
				return refTarget{path: path, label: label}, nil
			}
			return refTarget{document: symbols.FQNOf(destination), path: path, label: label}, nil
		}
		node = owner
	}
	if sym == nil || sym == c.entry || c.contentOwner(sym) != nil {
		return refTarget{}, &Error{
			Kind:     ErrorInvalidRefTarget,
			Document: c.document,
			Content:  symbols.FQNOf(sym),
			Actual:   symbols.FQNOf(sym),
			Origin:   run.origin,
		}
	}
	return refTarget{element: symbols.FQNOf(sym), label: c.effectiveName(sym)}, nil
}

// documentRootTarget returns the document definition a reference names as a
// whole: the definition itself, or the single document definition typing a
// referenced document usage. A usage typed by more than one document
// definition is an ambiguous target.
func (c *compiler) documentRootTarget(sym *symbols.Symbol, run *Run) (*symbols.Symbol, error) {
	if sym == nil || sym == c.entry {
		return nil, nil
	}
	if sym.Kind == symbols.SymbolPartDef {
		if c.model.Conforms(sym, c.bases.document) {
			return sym, nil
		}
		return nil, nil
	}
	if _, usage := sym.Decl.(*ast.Usage); !usage || c.contentOwner(sym) != nil {
		return nil, nil
	}
	defs := c.documentTypesOf(sym)
	switch len(defs) {
	case 0:
		return nil, nil
	case 1:
		if defs[0] == c.entry {
			return nil, nil
		}
		return defs[0], nil
	default:
		return nil, c.ambiguousDocument(sym, defs, run.origin)
	}
}

// chainRootDocument returns the document definition typing the usage a
// reference's dot-notation chain starts from, when there is exactly one; a
// root typed by more than one document is an ambiguous target.
func (c *compiler) chainRootDocument(run *Run) (*symbols.Symbol, error) {
	root := run.refRoot
	if root == nil {
		return nil, nil
	}
	if root.Kind == symbols.SymbolPartDef {
		if c.model.Conforms(root, c.bases.document) {
			return root, nil
		}
		return nil, nil
	}
	defs := c.documentTypesOf(root)
	switch len(defs) {
	case 0:
		return nil, nil
	case 1:
		return defs[0], nil
	default:
		return nil, c.ambiguousDocument(root, defs, run.origin)
	}
}

// ambiguousDocument is the error for a usage typed by more than one document
// definition where a reference needs exactly one.
func (c *compiler) ambiguousDocument(usage *symbols.Symbol, defs []*symbols.Symbol, origin symbols.Origin) *Error {
	names := make([]string, len(defs))
	for i, def := range defs {
		names[i] = symbols.FQNOf(def)
	}
	return &Error{
		Kind:     ErrorAmbiguousRefTarget,
		Document: c.document,
		Content:  symbols.FQNOf(usage),
		Actual:   strings.Join(names, " and "),
		Origin:   origin,
	}
}

// contentOwner returns the document definition a content block belongs to,
// walking the block's owners; nil when sym is not owned by one.
func (c *compiler) contentOwner(sym *symbols.Symbol) *symbols.Symbol {
	node := sym
	for node != nil && node.OwnerScope != nil {
		owner := node.OwnerScope.Owner()
		if owner != nil && owner.Kind == symbols.SymbolPartDef && c.model.Conforms(owner, c.bases.document) {
			return owner
		}
		node = owner
	}
	return nil
}

// documentTypesOf returns the document definitions a usage has as types,
// stated on the usage itself or inherited through its redefinition lineage
// when the usage states none.
func (c *compiler) documentTypesOf(sym *symbols.Symbol) []*symbols.Symbol {
	return c.documentTypes(sym, make(map[*symbols.Symbol]bool))
}

func (c *compiler) documentTypes(sym *symbols.Symbol, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	if sym == nil || seen[sym] {
		return nil
	}
	seen[sym] = true
	var defs []*symbols.Symbol
	stated := false
	for _, relationship := range semantics.RelationshipsOf(sym) {
		if relationship == nil || relationship.Kind != ast.RelTyping || relationship.Target == nil {
			continue
		}
		stated = true
		target := relationship.Target
		if reference, ok := target.(*ast.FeatureReference); ok {
			target = reference.Name
		}
		name, ok := target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		resolved, ok := c.resolver.ResolveQualified(sym.OwnerScope, name)
		if !ok || resolved == nil {
			continue
		}
		if canonical, ok := c.resolver.ResolveAliasTarget(resolved); ok {
			resolved = canonical
		}
		if resolved.Kind == symbols.SymbolPartDef && c.model.Conforms(resolved, c.bases.document) {
			defs = appendDocumentType(defs, resolved)
		}
	}
	if stated {
		return defs
	}
	for _, target := range c.model.RedefinedFeatures(sym) {
		for _, def := range c.documentTypes(target, seen) {
			defs = appendDocumentType(defs, def)
		}
	}
	return defs
}

// appendDocumentType adds a document definition to defs unless it holds it.
func appendDocumentType(defs []*symbols.Symbol, def *symbols.Symbol) []*symbols.Symbol {
	for _, held := range defs {
		if held == def {
			return defs
		}
	}
	return append(defs, def)
}

// crossContentLabel derives the default reference label of another document's
// content block: its title, caption, or effective name.
func (c *compiler) crossContentLabel(sym *symbols.Symbol) (string, error) {
	for _, attr := range []string{"title", "caption"} {
		label, stated, err := c.optionalText(sym, attr)
		if err != nil {
			return "", err
		}
		if stated && label != "" {
			return label, nil
		}
	}
	return c.effectiveName(sym), nil
}

func (c *compiler) compileTable(member *symbols.Symbol) (Content, error) {
	caption, _, err := c.optionalText(member, "caption")
	if err != nil {
		return Content{}, err
	}
	groupBy, groupStated, err := c.optionalText(member, "groupBy")
	if err != nil {
		return Content{}, err
	}
	widths, err := c.optionalWidths(member)
	if err != nil {
		return Content{}, err
	}
	labels, err := c.optionalLabels(member)
	if err != nil {
		return Content{}, err
	}
	query, err := c.requiredQueryRef(member)
	if err != nil {
		return Content{}, err
	}
	if groupStated {
		if columns, known := staticColumns(query.program, query.entry); groupBy == "" ||
			(known && !slices.Contains(columns, groupBy)) {
			return Content{}, &Error{
				Kind:     ErrorUnknownGroupColumn,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Query:    query.entry,
				Actual:   groupBy,
				Origin:   member.Origin(),
			}
		}
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:         ContentTable,
		name:         c.effectiveName(member),
		caption:      caption,
		groupBy:      groupBy,
		columnWidths: widths,
		columnLabels: labels,
		query:        query,
		origin:       member.Origin(),
	}, nil
}

// optionalWidths reads a table's columnWidths: a sequence of non-negative
// integer literals, or one such literal, in projection order.
func (c *compiler) optionalWidths(member *symbols.Symbol) ([]int, error) {
	candidate, literals := c.optionalSequence(member, "columnWidths")
	if candidate != nil {
		widths := make([]int, 0, len(literals))
		for _, literal := range literals {
			integer, ok := literal.(*ast.LiteralInteger)
			if !ok {
				return nil, c.invalidColumnWidths(member, candidate)
			}
			width, err := strconv.Atoi(integer.Value)
			if err != nil || width < 0 {
				return nil, c.invalidColumnWidths(member, candidate)
			}
			widths = append(widths, width)
		}
		return widths, nil
	}
	return nil, nil
}

// optionalLabels reads a table's columnLabels: a sequence of string literals,
// or one such literal, in projection order.
func (c *compiler) optionalLabels(member *symbols.Symbol) ([]string, error) {
	candidate, literals := c.optionalSequence(member, "columnLabels")
	if candidate == nil {
		return nil, nil
	}
	labels := make([]string, 0, len(literals))
	for _, literal := range literals {
		text, ok := literal.(*ast.LiteralString)
		if !ok {
			return nil, &Error{
				Kind:      ErrorInvalidColumnLabels,
				Document:  c.document,
				Content:   symbols.FQNOf(member),
				Parameter: "columnLabels",
				Origin:    candidate.Origin(),
			}
		}
		labels = append(labels, source.StringValue(text.Value))
	}
	return labels, nil
}

// optionalSequence is a table's valued attribute of the given name and the
// literals of its value: the elements of a sequence, or the one value itself.
func (c *compiler) optionalSequence(member *symbols.Symbol, name string) (*symbols.Symbol, []ast.Node) {
	for _, candidate := range c.effectiveMembers(member) {
		if !candidate.Kind.IsAttributeLike() || c.effectiveName(candidate) != name {
			continue
		}
		value := c.attributeValue(candidate, make(map[*symbols.Symbol]bool))
		if value == nil {
			continue
		}
		if sequence, ok := value.(*ast.SequenceExpr); ok {
			return candidate, sequence.Elements
		}
		return candidate, []ast.Node{value}
	}
	return nil, nil
}

// attributeValue is the value expression of an attribute declaration,
// following redefinition lineage when the declaration itself is unvalued.
func (c *compiler) attributeValue(candidate *symbols.Symbol, seen map[*symbols.Symbol]bool) ast.Node {
	if candidate == nil || seen[candidate] {
		return nil
	}
	seen[candidate] = true
	if declaration, ok := candidate.Decl.(*ast.Usage); ok && declaration.Value != nil {
		return declaration.Value
	}
	for _, target := range c.model.RedefinedFeatures(candidate) {
		if value := c.attributeValue(target, seen); value != nil {
			return value
		}
	}
	return nil
}

func (c *compiler) invalidColumnWidths(member, candidate *symbols.Symbol) error {
	return &Error{
		Kind:      ErrorInvalidColumnWidths,
		Document:  c.document,
		Content:   symbols.FQNOf(member),
		Parameter: "columnWidths",
		Origin:    candidate.Origin(),
	}
}

// staticColumns resolves the columns a compiled query statically projects,
// mirroring how execution carries cells: projection sets them, filters and
// ordering preserve them, traversals drop them. known is false when the
// projected properties are parameter-driven.
func staticColumns(program *queryplan.Program, entry string) ([]string, bool) {
	for _, definition := range program.Definitions() {
		if definition.Name() == entry {
			return expressionColumns(program, definition.Expression())
		}
	}
	return nil, true
}

func expressionColumns(program *queryplan.Program, expression queryplan.Expression) ([]string, bool) {
	switch expression.Operation() {
	case queryplan.OperationProject:
		var names []string
		known := false
		for _, argument := range expression.Arguments() {
			switch argument.Name {
			case "properties":
				properties, ok := literalStrings(argument.Value)
				if !ok {
					return nil, false
				}
				names = append(names, properties...)
				known = true
			case "columns":
				names = append(names, columnNames(argument.Value)...)
				known = true
			}
		}
		return names, known
	case queryplan.OperationInvoke:
		return staticColumns(program, expression.Target())
	case queryplan.OperationWhereType,
		queryplan.OperationWhereMetadata,
		queryplan.OperationWhereName,
		queryplan.OperationWhereText,
		queryplan.OperationTree,
		queryplan.OperationWhereFeature,
		queryplan.OperationOrderBy,
		queryplan.OperationWhereRelated,
		queryplan.OperationExcept:
		return argumentColumns(program, expression, "source")
	case queryplan.OperationUnion:
		// Union keeps the columns both inputs share; execution refuses inputs
		// whose columns differ, so a static mismatch is left to it.
		source, sourceKnown := argumentColumns(program, expression, "source")
		other, otherKnown := argumentColumns(program, expression, "other")
		if !sourceKnown || !otherKnown || !slices.Equal(source, other) {
			return nil, false
		}
		return source, true
	default:
		return nil, true
	}
}

// argumentColumns resolves the columns of the named row argument; an absent
// argument carries none.
func argumentColumns(program *queryplan.Program, expression queryplan.Expression, name string) ([]string, bool) {
	for _, argument := range expression.Arguments() {
		if argument.Name == name {
			return expressionColumns(program, argument.Value)
		}
	}
	return nil, true
}

// literalStrings extracts the string literals of a planned argument value;
// ok is false when any element is not a string literal.
func literalStrings(value queryplan.Expression) ([]string, bool) {
	if value.Operation() == queryplan.OperationSequence {
		var out []string
		for _, element := range value.Arguments() {
			strings, ok := literalStrings(element.Value)
			if !ok {
				return nil, false
			}
			out = append(out, strings...)
		}
		return out, true
	}
	if value.Operation() == queryplan.OperationLiteral {
		if kind, raw := value.Literal(); kind == queryplan.LiteralString {
			return []string{source.StringValue(raw)}, true
		}
	}
	return nil, false
}

// columnNames extracts the explicit names of a projection's planned
// computed and relationship-derived columns.
func columnNames(value queryplan.Expression) []string {
	if value.Operation() == queryplan.OperationSequence {
		var out []string
		for _, element := range value.Arguments() {
			out = append(out, columnNames(element.Value)...)
		}
		return out
	}
	switch value.Operation() {
	case queryplan.OperationColumn, queryplan.OperationRelatedColumn:
		return []string{value.Target()}
	}
	return nil
}

func (c *compiler) compileList(member *symbols.Symbol) (Content, error) {
	style, stated, err := c.optionalText(member, "style")
	if err != nil {
		return Content{}, err
	}
	listStyle := ListBullet
	if stated {
		listStyle = ListStyle(style)
		if listStyle != ListBullet && listStyle != ListNumber {
			return Content{}, &Error{
				Kind:     ErrorInvalidStyle,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   style,
				Origin:   member.Origin(),
			}
		}
	}
	query, err := c.requiredQueryRef(member)
	if err != nil {
		return Content{}, err
	}
	columnRuns, err := c.compileColumnRuns(member, query)
	if err != nil {
		return Content{}, err
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:       ContentList,
		name:       c.effectiveName(member),
		style:      listStyle,
		columnRuns: columnRuns,
		query:      query,
		origin:     member.Origin(),
	}, nil
}

// compileDefinitions compiles a definitions block: the query it renders one
// entry per row of, and the projected columns naming and describing entries.
func (c *compiler) compileDefinitions(member *symbols.Symbol) (Content, error) {
	term, err := c.definitionColumn(member, "term")
	if err != nil {
		return Content{}, err
	}
	description, err := c.definitionColumn(member, "description")
	if err != nil {
		return Content{}, err
	}
	query, err := c.requiredQueryRef(member)
	if err != nil {
		return Content{}, err
	}
	if columns, known := staticColumns(query.program, query.entry); known {
		for _, column := range []struct{ attribute, name string }{{"term", term}, {"description", description}} {
			if !slices.Contains(columns, column.name) {
				return Content{}, &Error{
					Kind:      ErrorUnknownDefinitionColumn,
					Document:  c.document,
					Content:   symbols.FQNOf(member),
					Query:     query.entry,
					Parameter: column.attribute,
					Actual:    column.name,
					Origin:    member.Origin(),
				}
			}
		}
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:        ContentDefinitions,
		name:        c.effectiveName(member),
		term:        term,
		description: description,
		query:       query,
		origin:      member.Origin(),
	}, nil
}

// definitionColumn reads a definitions block's required column-name attribute.
func (c *compiler) definitionColumn(member *symbols.Symbol, attribute string) (string, error) {
	name, stated, err := c.optionalText(member, attribute)
	if err != nil {
		return "", err
	}
	if !stated || name == "" {
		return "", &Error{
			Kind:      ErrorMissingDefinitionColumn,
			Document:  c.document,
			Content:   symbols.FQNOf(member),
			Parameter: attribute,
			Origin:    member.Origin(),
		}
	}
	return name, nil
}

// compileDiagram compiles a diagram content block: the view or element its
// source names, the resolved rendering kind, and the stated presentation.
// compileFormula compiles a display formula: its LaTeX source, which must
// not be blank, and an optional caption.
func (c *compiler) compileFormula(member *symbols.Symbol) (Content, error) {
	source, stated, err := c.optionalText(member, "source")
	if err != nil {
		return Content{}, err
	}
	if !stated || strings.TrimSpace(source) == "" {
		return Content{}, &Error{
			Kind:     ErrorMissingFormulaSource,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	caption, _, err := c.optionalText(member, "caption")
	if err != nil {
		return Content{}, err
	}
	if err := c.rejectQuery(member); err != nil {
		return Content{}, err
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:    ContentFormula,
		name:    c.effectiveName(member),
		source:  source,
		caption: caption,
		origin:  member.Origin(),
	}, nil
}

// compileImage compiles an image block: the location it shows, which must
// not be blank, an optional caption and an optional text alternative.
func (c *compiler) compileImage(member *symbols.Symbol) (Content, error) {
	location, stated, err := c.optionalText(member, "location")
	if err != nil {
		return Content{}, err
	}
	if !stated || strings.TrimSpace(location) == "" {
		return Content{}, &Error{
			Kind:     ErrorMissingImageLocation,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	caption, _, err := c.optionalText(member, "caption")
	if err != nil {
		return Content{}, err
	}
	alt, _, err := c.optionalText(member, "alt")
	if err != nil {
		return Content{}, err
	}
	if err := c.rejectQuery(member); err != nil {
		return Content{}, err
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:    ContentImage,
		name:    c.effectiveName(member),
		source:  location,
		caption: caption,
		alt:     alt,
		origin:  member.Origin(),
	}, nil
}

func (c *compiler) compileDiagram(member *symbols.Symbol) (Content, error) {
	caption, _, err := c.optionalText(member, "caption")
	if err != nil {
		return Content{}, err
	}
	kindText, kindStated, err := c.optionalText(member, "kind")
	if err != nil {
		return Content{}, err
	}
	directionText, directionStated, err := c.optionalText(member, "direction")
	if err != nil {
		return Content{}, err
	}
	paletteText, paletteStated, err := c.optionalText(member, "palette")
	if err != nil {
		return Content{}, err
	}
	portsText, portsStated, err := c.optionalText(member, "ports")
	if err != nil {
		return Content{}, err
	}
	overlayText, overlayStated, err := c.optionalText(member, "overlay")
	if err != nil {
		return Content{}, err
	}
	showText, showStated, err := c.optionalText(member, "show")
	if err != nil {
		return Content{}, err
	}
	source, err := c.diagramSource(member)
	if err != nil {
		return Content{}, err
	}
	reference := &DiagramRef{origin: member.Origin()}
	if semantics.IsView(source) {
		if kindStated {
			return Content{}, &Error{
				Kind:     ErrorConflictingKind,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   kindText,
				Origin:   member.Origin(),
			}
		}
		renderer := view.NewRenderer(c.model, c.resolver, nil)
		kind, stated, err := renderer.KindOf(source)
		if err != nil {
			if errors.Is(err, view.ErrUnsupportedKind) {
				return Content{}, &Error{
					Kind:     ErrorUnsupportedKind,
					Document: c.document,
					Content:  symbols.FQNOf(member),
					Origin:   member.Origin(),
					Err:      err,
				}
			}
			return Content{}, &Error{
				Kind:     ErrorInvalidViewSource,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Origin:   member.Origin(),
				Err:      err,
			}
		}
		reference.view, reference.kind, reference.stated = source, kind, stated
	} else {
		if !kindStated {
			return Content{}, &Error{
				Kind:     ErrorMissingDiagramKind,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Origin:   member.Origin(),
			}
		}
		kind, ok := view.PseudoViewKind(kindText)
		if !ok {
			return Content{}, &Error{
				Kind:     ErrorUnsupportedKind,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   kindText,
				Origin:   member.Origin(),
			}
		}
		reference.target, reference.kind = source, kind
		reference.stated = fmt.Sprintf("the diagram states kind %q", kindText)
	}
	if directionStated {
		direction, ok := view.ParseDirection(directionText)
		if !ok {
			return Content{}, &Error{
				Kind:     ErrorInvalidDirection,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   directionText,
				Origin:   member.Origin(),
			}
		}
		if !reference.kind.SupportsDirection() {
			return Content{}, &Error{
				Kind:     ErrorUnsupportedDirection,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Expected: string(reference.kind),
				Actual:   directionText,
				Origin:   member.Origin(),
			}
		}
		reference.direction = direction
	}
	if paletteStated {
		palette, ok := view.ParsePalette(paletteText)
		if !ok {
			return Content{}, &Error{
				Kind:     ErrorInvalidPalette,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   paletteText,
				Origin:   member.Origin(),
			}
		}
		if !reference.kind.SupportsPalette() {
			return Content{}, &Error{
				Kind:     ErrorUnsupportedPalette,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Expected: string(reference.kind),
				Actual:   paletteText,
				Origin:   member.Origin(),
			}
		}
		reference.palette = palette
	}
	if portsStated {
		ports, ok := view.ParsePorts(portsText)
		if !ok || portsText == "" {
			return Content{}, &Error{
				Kind:     ErrorInvalidPorts,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   portsText,
				Origin:   member.Origin(),
			}
		}
		if !reference.kind.SupportsPorts() {
			return Content{}, &Error{
				Kind:     ErrorUnsupportedPorts,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Expected: string(reference.kind),
				Actual:   portsText,
				Origin:   member.Origin(),
			}
		}
		reference.ports = ports
	}
	if showStated {
		shown, err := view.ParseShown(showText)
		if err != nil || shown == nil {
			return Content{}, &Error{
				Kind:     ErrorInvalidShow,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   showText,
				Origin:   member.Origin(),
			}
		}
		reference.shown = shown
	}
	if overlayStated {
		overlay, ok := view.ParseOverlay(overlayText)
		if !ok || overlayText == "" {
			return Content{}, &Error{
				Kind:     ErrorInvalidOverlay,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   overlayText,
				Origin:   member.Origin(),
			}
		}
		if !reference.kind.SupportsOverlay(overlay) {
			return Content{}, &Error{
				Kind:     ErrorUnsupportedOverlay,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Expected: string(reference.kind),
				Actual:   overlayText,
				Origin:   member.Origin(),
			}
		}
		reference.overlay = overlay
	}
	if err := c.rejectQuery(member); err != nil {
		return Content{}, err
	}
	if err := c.rejectNestedContent(member); err != nil {
		return Content{}, err
	}
	return Content{
		kind:    ContentDiagram,
		name:    c.effectiveName(member),
		caption: caption,
		diagram: reference,
		origin:  member.Origin(),
	}, nil
}

// diagramSource resolves the element the diagram's source reference names.
func (c *compiler) diagramSource(member *symbols.Symbol) (*symbols.Symbol, error) {
	for _, candidate := range c.effectiveMembers(member) {
		if c.effectiveName(candidate) != diagramSourceName {
			continue
		}
		resolved, stated, err := c.sourceTarget(member, candidate, make(map[*symbols.Symbol]bool))
		if err != nil || stated {
			return resolved, err
		}
	}
	return nil, &Error{
		Kind:     ErrorMissingViewSource,
		Document: c.document,
		Content:  symbols.FQNOf(member),
		Origin:   member.Origin(),
	}
}

// sourceTarget resolves a source declaration's named value, following
// redefinition lineage when the declaration itself is unvalued.
func (c *compiler) sourceTarget(
	member, candidate *symbols.Symbol,
	seen map[*symbols.Symbol]bool,
) (*symbols.Symbol, bool, error) {
	resolved, _, stated, err := c.namedTarget(member, candidate, ErrorInvalidViewSource, ErrorUnknownViewSource, seen)
	return resolved, stated, err
}

// namedTarget resolves a reference declaration's named value, following
// redefinition lineage when the declaration itself is unvalued. The second
// symbol is the usage a dot-notation chain starts from, nil otherwise.
func (c *compiler) namedTarget(
	member, candidate *symbols.Symbol,
	invalid, unknown ErrorKind,
	seen map[*symbols.Symbol]bool,
) (*symbols.Symbol, *symbols.Symbol, bool, error) {
	if candidate == nil || seen[candidate] {
		return nil, nil, false, nil
	}
	seen[candidate] = true
	if declaration, ok := candidate.Decl.(*ast.Usage); ok && declaration.Value != nil {
		origin := symbols.NodeOrigin(candidate.DocName, declaration.Value)
		resolved, root, err := c.resolveTargetValue(member, candidate.OwnerScope, declaration.Value, invalid, unknown, origin)
		return resolved, root, true, err
	}
	for _, target := range c.model.RedefinedFeatures(candidate) {
		resolved, root, stated, err := c.namedTarget(member, target, invalid, unknown, seen)
		if err != nil || stated {
			return resolved, root, stated, err
		}
	}
	return nil, nil, false, nil
}

// resolveTargetValue resolves the element a target expression names, in scope:
// a qualified name, a feature chain, or `E.metadata` for the element E itself
// (a definition or package a feature reference cannot name). The root is the
// usage the expression's innermost name resolves to.
func (c *compiler) resolveTargetValue(
	member *symbols.Symbol,
	scope *symbols.Scope,
	value ast.Node,
	invalid, unknown ErrorKind,
	origin symbols.Origin,
) (*symbols.Symbol, *symbols.Symbol, error) {
	target := value
	if reference, ok := target.(*ast.FeatureReference); ok {
		target = reference.Name
	}
	if access, ok := target.(*ast.MetadataAccessExpr); ok && access.Ref != nil {
		target = access.Ref
	}
	if chain, ok := target.(*ast.FeatureChainExpr); ok {
		resolved, ok := c.resolver.ResolveTarget(scope, chain)
		if !ok || resolved == nil {
			return nil, nil, &Error{
				Kind:     unknown,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Actual:   chainText(chain),
				Origin:   origin,
			}
		}
		return resolved, c.chainRoot(scope, chain), nil
	}
	name, ok := target.(*ast.QualifiedName)
	if !ok {
		return nil, nil, &Error{
			Kind:     invalid,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   origin,
		}
	}
	resolved, ok := c.resolver.ResolveQualified(scope, name)
	if !ok || resolved == nil {
		return nil, nil, &Error{
			Kind:     unknown,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Actual:   name.Text(),
			Origin:   origin,
		}
	}
	if canonical, ok := c.resolver.ResolveAliasTarget(resolved); ok {
		resolved = canonical
	}
	return resolved, c.qualifiedRoot(name), nil
}

// chainText renders a feature chain the way it was written, for diagnostics.
func chainText(chain *ast.FeatureChainExpr) string {
	operand := ""
	switch node := chain.Operand.(type) {
	case *ast.FeatureChainExpr:
		operand = chainText(node)
	case *ast.FeatureReference:
		if node.Name != nil {
			operand = node.Name.Text()
		}
	case *ast.QualifiedName:
		operand = node.Text()
	}
	if chain.Member == nil {
		return operand
	}
	return operand + "." + chain.Member.Text()
}

// rejectNestedContent rejects content blocks nested inside a content block,
// inline runs nested anywhere but a paragraph, and column runs nested
// anywhere but a paragraph or list.
func (c *compiler) rejectNestedContent(owner *symbols.Symbol) error {
	allowRuns := c.model.Conforms(owner, c.bases.paragraph)
	allowColumnRuns := allowRuns || c.model.Conforms(owner, c.bases.list)
	for _, member := range c.effectiveMembers(owner) {
		if member.Kind == symbols.SymbolTextualRepresentation && !allowRuns && !c.index.Library(member) {
			return &Error{
				Kind:      ErrorMisplacedMarkupBody,
				Document:  c.document,
				Content:   symbols.FQNOf(owner),
				Parameter: markupLanguage(member),
				Origin:    member.Origin(),
			}
		}
		if member.Kind != symbols.SymbolPartUsage {
			continue
		}
		if c.isContent(member) || (!allowRuns && c.isRun(member)) ||
			(!allowColumnRuns && c.isColumnRun(member)) {
			return &Error{
				Kind:     ErrorInvalidContent,
				Document: c.document,
				Content:  symbols.FQNOf(member),
				Origin:   member.Origin(),
			}
		}
	}
	return nil
}

// requiredQueryRef compiles the single query reference a table, list or
// definitions block needs.
func (c *compiler) requiredQueryRef(member *symbols.Symbol) (*QueryRef, error) {
	query, err := c.compileQueryRef(member)
	if err != nil {
		return nil, err
	}
	if query == nil {
		return nil, &Error{
			Kind:     ErrorMissingQuery,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return query, nil
}

// compileQueryRef compiles the calc usage inside a content block into a
// planned query reference, or nil when the block declares none.
func (c *compiler) compileQueryRef(owner *symbols.Symbol) (*QueryRef, error) {
	var usage *symbols.Symbol
	for _, member := range c.effectiveMembers(owner) {
		if member.Kind != symbols.SymbolCalcUsage {
			continue
		}
		if usage != nil {
			return nil, &Error{
				Kind:     ErrorConflictingQuery,
				Document: c.document,
				Content:  symbols.FQNOf(owner),
				Origin:   member.Origin(),
			}
		}
		usage = member
	}
	if usage == nil {
		return nil, nil
	}
	return c.compileQueryUsage(owner, usage)
}

// compileQueryUsage compiles one calc usage of the content block owner into a
// planned query reference.
func (c *compiler) compileQueryUsage(owner, usage *symbols.Symbol) (*QueryRef, error) {
	target := c.typingTarget(usage)
	if target == nil || !queryplan.IsQueryDefinition(c.index, c.model, target) {
		return nil, &Error{
			Kind:     ErrorUnknownQuery,
			Document: c.document,
			Content:  symbols.FQNOf(owner),
			Query:    symbols.FQNOf(target),
			Origin:   usage.Origin(),
		}
	}
	entry := symbols.FQNOf(target)
	program, err := queryplan.Compile(c.index, c.model, c.resolver, target)
	if err != nil {
		return nil, &Error{
			Kind:     ErrorQueryPlanning,
			Document: c.document,
			Content:  symbols.FQNOf(owner),
			Query:    entry,
			Origin:   usage.Origin(),
			Err:      err,
		}
	}
	bindings, err := c.compileBindings(owner, usage, entry, program)
	if err != nil {
		return nil, err
	}
	return &QueryRef{
		entry:    entry,
		program:  program,
		bindings: bindings,
		origin:   usage.Origin(),
	}, nil
}

// typingTarget resolves the declared type of a usage, following redefinition
// lineage when the declaration omits an explicit type.
func (c *compiler) typingTarget(sym *symbols.Symbol) *symbols.Symbol {
	return c.typingTargetSeen(sym, make(map[*symbols.Symbol]bool))
}

func (c *compiler) typingTargetSeen(sym *symbols.Symbol, seen map[*symbols.Symbol]bool) *symbols.Symbol {
	if sym == nil || seen[sym] {
		return nil
	}
	seen[sym] = true
	declared := false
	for _, relationship := range semantics.RelationshipsOf(sym) {
		if relationship == nil || relationship.Kind != ast.RelTyping || relationship.Target == nil {
			continue
		}
		declared = true
		target := relationship.Target
		if reference, ok := target.(*ast.FeatureReference); ok {
			target = reference.Name
		}
		name, ok := target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		if resolved, ok := c.resolver.ResolveQualified(sym.OwnerScope, name); ok {
			if canonical, ok := c.resolver.ResolveAliasTarget(resolved); ok {
				return canonical
			}
		}
	}
	if declared {
		return nil // an explicit type that fails to resolve must not inherit one
	}
	for _, target := range c.model.RedefinedFeatures(sym) {
		if resolved := c.typingTargetSeen(target, seen); resolved != nil {
			return resolved
		}
	}
	return nil
}

// compileBindings compiles the `in` members of a query usage against the
// compiled signature of the entry query.
func (c *compiler) compileBindings(
	content, usage *symbols.Symbol,
	entry string,
	program *queryplan.Program,
) ([]Binding, error) {
	parameters := entryParameters(program, entry)
	known := make(map[string]queryplan.Parameter, len(parameters))
	for _, parameter := range parameters {
		known[parameter.Name] = parameter
	}
	bindings := make([]Binding, 0)
	bound := make(map[string]bool)
	for _, member := range localMembers(usage) {
		declaration, ok := member.Decl.(*ast.Usage)
		if !ok || declaration.Direction != ast.DirIn {
			continue
		}
		name := c.effectiveName(member)
		if _, ok := known[name]; !ok {
			return nil, &Error{
				Kind:      ErrorUnknownParameter,
				Document:  c.document,
				Content:   symbols.FQNOf(content),
				Query:     entry,
				Parameter: name,
				Origin:    member.Origin(),
			}
		}
		if bound[name] {
			return nil, &Error{
				Kind:      ErrorDuplicateBinding,
				Document:  c.document,
				Content:   symbols.FQNOf(content),
				Query:     entry,
				Parameter: name,
				Origin:    member.Origin(),
			}
		}
		bound[name] = true
		values, err := c.bindingValues(content, member, entry, name, declaration.Value)
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, Binding{
			parameter: name,
			values:    values,
			origin:    member.Origin(),
		})
	}
	for _, parameter := range parameters {
		if bound[parameter.Name] {
			binding := bindingFor(bindings, parameter.Name)
			if err := c.validateBinding(content, entry, parameter, binding); err != nil {
				return nil, err
			}
			continue
		}
		// An unbound defaulted parameter is evaluated by the query executor.
		if parameter.HasDefault || (parameter.Multiplicity.Known && parameter.Multiplicity.Lower == 0) {
			continue
		}
		return nil, &Error{
			Kind:      ErrorMissingBinding,
			Document:  c.document,
			Content:   symbols.FQNOf(content),
			Query:     entry,
			Parameter: parameter.Name,
			Origin:    usage.Origin(),
		}
	}
	return bindings, nil
}

func entryParameters(program *queryplan.Program, entry string) []queryplan.Parameter {
	for _, definition := range program.Definitions() {
		if definition.Name() == entry {
			return definition.Parameters()
		}
	}
	return nil
}

func bindingFor(bindings []Binding, name string) Binding {
	for _, binding := range bindings {
		if binding.parameter == name {
			return binding
		}
	}
	return Binding{}
}

// bindingValues compiles one binding expression into planned values. A KerML
// sequence is flat, so `null` contributes nothing and a nested sequence its own
// values, in written order.
func (c *compiler) bindingValues(
	content, member *symbols.Symbol,
	entry, parameter string,
	node ast.Node,
) ([]BindingValue, error) {
	if node == nil {
		return nil, c.unsupportedBinding(content, member, entry, parameter)
	}
	switch expression := node.(type) {
	case *ast.NullExpr:
		return nil, nil
	case *ast.SequenceExpr:
		values := make([]BindingValue, 0, len(expression.Elements))
		for _, element := range expression.Elements {
			elementValues, err := c.bindingValues(content, member, entry, parameter, element)
			if err != nil {
				return nil, err
			}
			values = append(values, elementValues...)
		}
		return values, nil
	}
	value, err := c.bindingValue(content, member, entry, parameter, node)
	if err != nil {
		return nil, err
	}
	return []BindingValue{value}, nil
}

func (c *compiler) bindingValue(
	content, member *symbols.Symbol,
	entry, parameter string,
	node ast.Node,
) (BindingValue, error) {
	origin := symbols.NodeOrigin(member.DocName, node)
	switch expression := node.(type) {
	case *ast.FeatureReference:
		return c.elementBinding(content, member, entry, parameter, expression.Name, origin)
	case *ast.QualifiedName:
		return c.elementBinding(content, member, entry, parameter, expression, origin)
	case *ast.FeatureChainExpr:
		return c.chainBinding(content, member, entry, parameter, expression, origin)
	case *ast.LiteralString:
		return BindingValue{kind: BindingString, text: source.StringValue(expression.Value), origin: origin}, nil
	case *ast.LiteralInteger:
		integer, ok := semantics.ParseInteger(expression.Value)
		if !ok {
			return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
		}
		return BindingValue{kind: BindingInteger, integer: integer, origin: origin}, nil
	case *ast.LiteralReal:
		rational, err := semantics.ParseRational(expression.Value, semantics.DefaultMaxIntegerBits)
		if err != nil {
			return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
		}
		return rationalBinding(rational, origin), nil
	case *ast.LiteralBool:
		return BindingValue{kind: BindingBoolean, boolean: expression.Value, origin: origin}, nil
	case *ast.OperatorExpr:
		return c.signedBinding(content, member, entry, parameter, expression, origin)
	default:
		return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
	}
}

// signedBinding compiles a unary-signed numeric literal binding.
func (c *compiler) signedBinding(
	content, member *symbols.Symbol,
	entry, parameter string,
	expression *ast.OperatorExpr,
	origin symbols.Origin,
) (BindingValue, error) {
	if (expression.Operator != ast.OpNeg && expression.Operator != ast.OpPos) || len(expression.Operands) != 1 {
		return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
	}
	sign := ""
	if expression.Operator == ast.OpNeg {
		sign = "-"
	}
	switch operand := expression.Operands[0].(type) {
	case *ast.LiteralInteger:
		integer, ok := semantics.ParseInteger(sign + operand.Value)
		if !ok {
			return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
		}
		return BindingValue{kind: BindingInteger, integer: integer, origin: origin}, nil
	case *ast.LiteralReal:
		rational, err := semantics.ParseRational(sign+operand.Value, semantics.DefaultMaxIntegerBits)
		if err != nil {
			return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
		}
		return rationalBinding(rational, origin), nil
	default:
		return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
	}
}

func (c *compiler) elementBinding(
	content, member *symbols.Symbol,
	entry, parameter string,
	name *ast.QualifiedName,
	origin symbols.Origin,
) (BindingValue, error) {
	resolved, ok := c.resolver.ResolveQualified(member.OwnerScope, name)
	if !ok || resolved == nil {
		return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
	}
	if canonical, ok := c.resolver.ResolveAliasTarget(resolved); ok {
		resolved = canonical
	}
	return BindingValue{kind: BindingElement, element: resolved, origin: origin}, nil
}

// chainBinding compiles a dot-notation binding to the nested element the
// chain names, as a diagram's source may name one.
func (c *compiler) chainBinding(
	content, member *symbols.Symbol,
	entry, parameter string,
	chain *ast.FeatureChainExpr,
	origin symbols.Origin,
) (BindingValue, error) {
	resolved, ok := c.resolver.ResolveTarget(member.OwnerScope, chain)
	if !ok || resolved == nil {
		return BindingValue{}, c.unsupportedBinding(content, member, entry, parameter)
	}
	return BindingValue{kind: BindingElement, element: resolved, origin: origin}, nil
}

func (c *compiler) unsupportedBinding(content, member *symbols.Symbol, entry, parameter string) error {
	return &Error{
		Kind:      ErrorUnsupportedBinding,
		Document:  c.document,
		Content:   symbols.FQNOf(content),
		Query:     entry,
		Parameter: parameter,
		Origin:    member.Origin(),
	}
}

// validateBinding checks one bound parameter against its compiled signature.
func (c *compiler) validateBinding(
	content *symbols.Symbol,
	entry string,
	parameter queryplan.Parameter,
	binding Binding,
) error {
	if !withinMultiplicity(int64(len(binding.values)), parameter.Multiplicity) {
		return &Error{
			Kind:      ErrorBindingMultiplicity,
			Document:  c.document,
			Content:   symbols.FQNOf(content),
			Query:     entry,
			Parameter: parameter.Name,
			Expected:  multiplicityString(parameter.Multiplicity),
			Actual:    strconv.Itoa(len(binding.values)),
			Origin:    binding.origin,
		}
	}
	for _, value := range binding.values {
		if !c.valueConforms(value, parameter.Type) {
			actual := string(value.Kind())
			if element, ok := value.Element(); ok {
				actual = symbols.FQNOf(element)
			}
			return &Error{
				Kind:      ErrorBindingType,
				Document:  c.document,
				Content:   symbols.FQNOf(content),
				Query:     entry,
				Parameter: parameter.Name,
				Expected:  parameter.Type,
				Actual:    actual,
				Origin:    value.Origin(),
			}
		}
	}
	return nil
}

func withinMultiplicity(count int64, multiplicity queryplan.Multiplicity) bool {
	if !multiplicity.Known {
		return true
	}
	if count < multiplicity.Lower {
		return false
	}
	return multiplicity.UpperInfinite || count <= multiplicity.Upper
}

func multiplicityString(multiplicity queryplan.Multiplicity) string {
	if !multiplicity.Known {
		return "unknown"
	}
	upper := strconv.FormatInt(multiplicity.Upper, 10)
	if multiplicity.UpperInfinite {
		upper = "*"
	}
	return strconv.FormatInt(multiplicity.Lower, 10) + ".." + upper
}

// valueConforms mirrors execution-time binding conformance for planned values.
func (c *compiler) valueConforms(value BindingValue, expected string) bool {
	if element, ok := value.Element(); ok {
		for _, target := range c.index.LookupQualified(expected) {
			if symbols.SameElement(element, target) || c.model.Conforms(element, target) {
				return true
			}
		}
		return expected == "Element" || expected == "KerML::Root::Element"
	}
	actual, ok := scalarBindingType(value)
	if !ok {
		return false
	}
	for _, target := range c.index.LookupQualified(expected) {
		expectedType := c.model.PrimTypeOf(target)
		if expectedType != semantics.PrimUnknown && semantics.PrimConforms(actual, expectedType) {
			return true
		}
	}
	return false
}

// rationalBinding binds a decimal literal's exact value, an Integer when it is one.
func rationalBinding(value semantics.Value, origin symbols.Origin) BindingValue {
	if value.Kind == semantics.ValInt {
		return BindingValue{kind: BindingInteger, integer: value, origin: origin}
	}
	return BindingValue{kind: BindingRational, integer: value, origin: origin}
}

func scalarBindingType(value BindingValue) (semantics.PrimType, bool) {
	switch value.Kind() {
	case BindingBoolean:
		return semantics.PrimBoolean, true
	case BindingString:
		return semantics.PrimString, true
	case BindingInteger:
		return semantics.PrimInteger, true
	case BindingRational:
		return semantics.PrimRational, true
	case BindingReal:
		return semantics.PrimReal, true
	default:
		return semantics.PrimUnknown, false
	}
}

// requiredText reads a required string attribute of one structural member.
func (c *compiler) requiredText(member *symbols.Symbol, attribute string, missing ErrorKind) (string, error) {
	text, stated, err := c.optionalText(member, attribute)
	if err != nil {
		return "", err
	}
	if !stated {
		return "", &Error{
			Kind:     missing,
			Document: c.document,
			Content:  symbols.FQNOf(member),
			Origin:   member.Origin(),
		}
	}
	return text, nil
}

// optionalText reads an optional string attribute of one structural member.
func (c *compiler) optionalText(member *symbols.Symbol, attribute string) (string, bool, error) {
	for _, candidate := range c.effectiveMembers(member) {
		if !candidate.Kind.IsAttributeLike() || c.effectiveName(candidate) != attribute {
			continue
		}
		text, stated, err := c.attributeText(member, candidate, attribute, make(map[*symbols.Symbol]bool))
		if err != nil || stated {
			return text, stated, err
		}
	}
	return "", false, nil
}

// attributeText reads a declaration's string value, following redefinition
// lineage when the declaration itself is unvalued.
func (c *compiler) attributeText(
	member, candidate *symbols.Symbol,
	attribute string,
	seen map[*symbols.Symbol]bool,
) (string, bool, error) {
	if candidate == nil || seen[candidate] {
		return "", false, nil
	}
	seen[candidate] = true
	if declaration, ok := candidate.Decl.(*ast.Usage); ok && declaration.Value != nil {
		literal, ok := declaration.Value.(*ast.LiteralString)
		if !ok {
			return "", false, c.invalidAttribute(member, candidate, attribute)
		}
		return source.StringValue(literal.Value), true, nil
	}
	for _, target := range c.model.RedefinedFeatures(candidate) {
		text, stated, err := c.attributeText(member, target, attribute, seen)
		if err != nil || stated {
			return text, stated, err
		}
	}
	return "", false, nil
}

func (c *compiler) invalidAttribute(member, candidate *symbols.Symbol, attribute string) error {
	return &Error{
		Kind:      ErrorInvalidAttribute,
		Document:  c.document,
		Content:   symbols.FQNOf(member),
		Parameter: attribute,
		Origin:    candidate.Origin(),
	}
}

// localMembers returns a scope's named and anonymous declarations in source order.
func localMembers(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	members := sym.Scope.Members()
	if sym.Scope.HasAnonymousMembers() {
		members = append(members, sym.Scope.AnonymousMembers()...)
		sort.SliceStable(members, func(i, j int) bool {
			return members[i].DeclSpan.Offset < members[j].DeclSpan.Offset
		})
	}
	return members
}

// effectiveMembers returns local declarations in source order followed by
// unmasked inherited members.
func (c *compiler) effectiveMembers(sym *symbols.Symbol) []*symbols.Symbol {
	local := localMembers(sym)
	seen := make(map[*symbols.Symbol]bool, len(local))
	for _, member := range local {
		seen[member] = true
	}
	members := local
	for _, member := range c.model.MembersOf(sym) {
		if !seen[member] {
			members = append(members, member)
		}
	}
	return members
}

// effectiveName returns a member's declared or redefinition-inherited name.
func (c *compiler) effectiveName(sym *symbols.Symbol) string {
	if name := c.model.EffectiveNameOf(sym); name != "" {
		return name
	}
	return sym.Name
}
