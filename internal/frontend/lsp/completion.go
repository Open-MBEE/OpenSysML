package lsp

import (
	"bytes"
	"context"
	"slices"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// Completion implements textDocument/completion: members of what a member
// access names, else the names in scope plus library names and keywords.
// Prefix filtering is left to the client.
func (s *Server) Completion(ctx context.Context, params *protocol.CompletionParams) (protocol.CompletionResult, error) {
	c := &completionItems{seen: map[string]bool{}, hidden: map[string]bool{}}

	name := uriToName(params.TextDocument.URI)
	doc := s.held(name)
	if doc != nil && doc.Scope != nil {
		at := positionsOf(doc)
		offset := at.offset(params.Position)
		c.replaced = protocol.NewOptional(at.rangeOf(writtenName(doc.Content, offset)))
		c.qualifier = at.rangeOf(writtenQualifier(doc.Content, offset))
		c.segment = at.rangeOf(writtenSegment(doc.Content, offset))
		c.abutting = beforeKeyword(doc.Content, offset)
		c.quoted = insideQuotedName(doc.Content, offset)
		scope := enclosingScope(doc.Scope, offset)
		if path, ok := memberPathBefore(doc.Content, offset); ok {
			members := s.ws.MembersOnPath(scope, path, separatorBefore(doc.Content, typedNameStart(doc.Content, offset)) == 1)
			// A qualified name in a calc usage's type position still names a
			// query, so the package's members are filtered the same way.
			if calcTypingPositionAt(doc.Content, memberPathStart(doc.Content, offset)) && s.insideDocumentDefinition(scope) {
				members = queryTypeMembers(s, members)
			}
			// The last segment of what a usage subsets or redefines is judged as a bare name there is.
			if start := memberPathStart(doc.Content, offset); !valuePositionAt(doc.Content, offset) {
				if specializing, redefining, payload, usage, _, _ := declarationTargetAt(doc.Content, start); specializing && usage {
					s.judgeUsageTarget(c, doc.Content, scope, start, redefining, payload,
						separatorBefore(doc.Content, typedNameStart(doc.Content, offset)) == 1)
					c.qualified = true
					members = accessibleFrom(scope, members)
				}
			}
			for _, sym := range members {
				c.addSymbol(s, sym)
			}
			c.addHeld(s)
			return c.list(), nil
		}
		// A declaration in a metadata annotation body redefines a feature of
		// the metadata definition, so only its features are offered there. A
		// value position resolves in the enclosing scope chain as usual.
		if body := s.ws.EnclosingMetadataBody(bodyScopeAt(doc.Content, scope, offset)); body != nil && !valuePositionAt(doc.Content, offset) {
			for _, sym := range s.ws.MetadataBodyMembers(body) {
				c.addSymbol(s, sym)
			}
			return c.list(), nil
		}
		// The type of a calc usage inside a document definition is a query, so
		// only query definitions (and the packages qualifying one) are offered.
		if calcTypingPositionAt(doc.Content, offset) && s.insideDocumentDefinition(scope) {
			for _, cand := range s.ws.QueryTypeCandidates(scope) {
				c.addNamedSymbol(s, cand.Name, cand.Sym)
			}
			// Library root packages, which a visible-name walk never offers as
			// top-level names, may still qualify a query.
			for _, sym := range s.ws.TopLevelSymbols(name) {
				if sym != nil && (sym.Kind == symbols.SymbolPackage || sym.Kind == symbols.SymbolNamespace) {
					c.addSymbol(s, sym)
				}
			}
			return c.list(), nil
		}
		// Inside a query-typed calc usage, a binding names one of the query's
		// parameters; its value resolves in the enclosing scope chain as usual.
		if !valuePositionAt(doc.Content, offset) {
			for sc := scope; sc != nil; sc = sc.Parent() {
				owner := sc.Owner()
				if owner == nil {
					continue
				}
				if params, ok := s.ws.QueryUsageParameters(owner); ok {
					for _, sym := range params {
						c.addSymbol(s, sym)
					}
					return c.list(), nil
				}
			}
		}
		// A declaration is no candidate for what it itself subsets, redefines or references.
		flow := flowAt(doc.Content, scope, offset)
		specializing, redefining, payload, usage, named, opening := declarationTargetAt(doc.Content, offset)
		c.nameOnly, c.opening = named, opening
		// beside holds the features declared next to a redefining usage, which it may not name.
		var beside *symbols.Scope
		switch {
		case !specializing:
		case usage:
			s.judgeUsageTarget(c, doc.Content, scope, offset, redefining, payload, false)
		default:
			c.declaring = declaringAt(doc.Content, offset, scope, scope.Parent())
		}
		switch {
		case flow != nil && payload && specializing:
			// A redefinition names what the flow inherits; a subsetting, a feature the flow still has.
			c.addSpecializable(s, scope, flow.Owner(), redefining, false)
			// What surrounds the flow is the payload's to name too, with what its owner inherits.
			if around := flow.Parent(); around != nil && around.Owner() != nil {
				c.addSpecializable(s, scope, around.Owner(), false, false)
			}
		case flow != nil && payload:
			// A type is looked up by name, which the payload's redefinition hides.
			for _, sym := range s.ws.MembersOf(scope, flow.Owner()) {
				if inheritedBy(flow.Owner(), sym) {
					c.addSymbol(s, sym)
				}
			}
			if around := flow.Parent(); around != nil && around.Owner() != nil {
				for _, sym := range s.ws.MembersOf(scope, around.Owner()) {
					if inheritedBy(around.Owner(), sym) {
						c.addSymbol(s, sym)
					}
				}
			}
		case c.usageTarget:
			// A usage redefines what its owner inherits or a feature around the owner, never one beside
			// it; it subsets or references those and the ones beside it alike.
			owner := scope.Owner()
			if c.declaring != nil && c.declaring.Owner() != nil {
				owner = c.declaring.Owner()
			}
			if owner == nil {
				break
			}
			c.addSpecializable(s, scope, owner, redefining, true)
			if redefining {
				beside = owner.Scope
			}
		}
		for ; scope != nil; scope = scope.Parent() {
			if scope == beside || scope == flow && payload && redefining {
				continue // a feature of the flow, or one beside the usage, is none to redefine
			}
			for _, sym := range scope.Members() {
				c.addSymbol(s, sym)
			}
			if c.usageTarget {
				// What a namespace around the usage imports is the usage's to name as its own members are.
				for _, sym := range s.ws.ImportedInto(scope) {
					c.addSymbol(s, sym)
				}
			}
		}
	}

	for _, sym := range s.ws.TopLevelSymbols(name) {
		c.addSymbol(s, sym)
	}
	c.addHeld(s)
	if c.nameOnly {
		// Where a declaration names its type or what it specializes, only a clause keyword of an
		// unnamed flow payload stands in place of the name.
		for _, kw := range c.opening {
			c.add(protocol.CompletionItem{
				Label:  kw,
				Kind:   protocol.CompletionItemKindKeyword,
				Detail: protocol.NewOptional("keyword"),
			})
		}
		return c.list(), nil
	}
	for _, kw := range source.Keywords() {
		c.add(protocol.CompletionItem{
			Label:  kw,
			Kind:   protocol.CompletionItemKindKeyword,
			Detail: protocol.NewOptional("keyword"),
		})
	}
	// Words the parser reads as syntax positionally but the lexer does not
	// reserve, so they are offered without being usable only as a keyword.
	for _, kw := range lexer.ContextualWords(source.KindOf(name)) {
		c.add(protocol.CompletionItem{
			Label:  kw,
			Kind:   protocol.CompletionItemKindKeyword,
			Detail: protocol.NewOptional("contextual keyword"),
		})
	}

	return c.list(), nil
}

// addSpecializable offers what owner inherits that the usage may subset or, redefining, redefine; a name
// it inherits and may not finds that member still, so nothing further out is offered under it.
func (c *completionItems) addSpecializable(s *Server, scope *symbols.Scope, owner *symbols.Symbol, redefining, named bool) {
	taken, offered := map[*symbols.Symbol]bool{}, map[string]bool{}
	for _, sym := range s.ws.MembersOfSpecializable(scope, owner, c.declaring, redefining) {
		taken[sym] = true
		// The usage's own name hides an inherited one from all but its redefinition.
		own := named && !redefining && c.declaring != nil && s.ws.NameOf(sym) == symbols.MemberName(c.declaring)
		if inheritedBy(owner, sym) && !own {
			c.addSymbol(s, sym)
			offered[s.ws.NameOf(sym)] = true
		}
	}
	for _, sym := range s.ws.MembersOf(scope, owner) {
		// A feature named by what it redefines leaves that name to the one redefined, already offered.
		if inheritedBy(owner, sym) && !taken[sym] && sym != c.declaring &&
			!(sym.Naming == symbols.NamedByRedefinition && offered[s.ws.NameOf(sym)]) {
			c.hidden[s.ws.NameOf(sym)] = true
		}
	}
}

// declaredAround reports whether member is declared in a namespace that encloses owner.
func declaredAround(owner, member *symbols.Symbol) bool {
	for owner != nil {
		if owner = owner.Owner(); owner != nil && owner == member.Owner() {
			return true
		}
	}
	return false
}

// inheritedBy reports whether owner has member by name: its own, or one no supertype keeps private.
func inheritedBy(owner, member *symbols.Symbol) bool {
	return member.Visibility != ast.VisibilityPrivate || member.Owner() == owner
}

// completionItems accumulates items, keeping the first offered for the text it
// inserts so a nearer declaration wins over an inherited or library name, while a
// name spelling a keyword (`'part'`) and the keyword are each offered.
type completionItems struct {
	seen  map[string]bool
	items []protocol.CompletionItem
	// declaring is the element whose own type or specialization target is being completed: never a candidate.
	declaring *symbols.Symbol
	// usageTarget is set where a usage names what it subsets, redefines or references: a feature,
	// so no definition is offered and a package only as the start of a qualified name.
	usageTarget bool
	// qualified is set where the usage's target is completed after a qualifier.
	qualified bool
	// accepted, where set, keeps of the symbols held for it the ones the position takes.
	accepted func([]*symbols.Symbol) []*symbols.Symbol
	held     []*symbols.Symbol
	// hidden are the names of what a usage's target leaves out, which nothing further out is found by.
	hidden map[string]bool
	// replaced is the name written at the cursor, which an accepted item takes the place of.
	replaced protocol.Optional[protocol.Range]
	// qualifier is the first segment of that name with its `::`, which a qualifier takes the place of.
	qualifier protocol.Range
	// nameOnly is set where the grammar takes a name and nothing else: a declaration's type or target.
	nameOnly bool
	// opening holds the keywords that may stand there instead: the clauses of an unnamed flow payload.
	opening []string
	// segment is the segment of that name at the cursor, which a package or namespace takes the place of.
	segment protocol.Range
	// abutting is set where the cursor stands directly before a keyword, which no edit replaces: a name
	// or keyword inserted there is followed by a space, so `of |from` yields `of Fuel from`.
	abutting bool
	// quoted is set where the cursor stands in or after a quoted name, which every edit replaces from
	// its opening quote: a client matches that text, `'ca`, against the item, so each is filtered quoted.
	quoted bool
}

// separated returns text as a whole name or keyword is inserted at the cursor: with a space after it
// where a keyword follows directly, which it would otherwise run into.
func (c *completionItems) separated(text string) string {
	if c.abutting {
		return text + " "
	}
	return text
}

func (c *completionItems) add(item protocol.CompletionItem) {
	inserted := item.Label
	if text, ok := item.InsertText.Get(); ok {
		inserted = text
	}
	if item.Label == "" || c.seen[inserted] {
		return
	}
	c.seen[inserted] = true
	c.items = append(c.items, item)
}

// addNamed offers item under the name label, inserted as the notation spells it: a name
// that is no basic name is quoted, so `pkg::T` completes to the one name it is.
func (c *completionItems) addNamed(item protocol.CompletionItem, label string) {
	item.Label = label
	item.InsertText.Clear()
	if text := source.NameText(label); text != label {
		item.InsertText.Set(text)
	}
	c.add(item)
}

// addSymbol offers a declared element with its real kind, detail and docs, under
// both names a short-named declaration is referable by (`part def <v> Vehicle`),
// the short name a redefining feature takes from the redefined one included.
func (c *completionItems) addSymbol(s *Server, sym *symbols.Symbol) {
	if sym == nil || sym == c.declaring {
		return
	}
	// The usage's own name finds the usage, so a feature further out is offered by its qualified name.
	shadowed := c.usageTarget && c.declaring != nil && sym.IsFeature() &&
		s.ws.NameOf(sym) == symbols.MemberName(c.declaring) && declaredAround(c.declaring.Owner(), sym)
	qualifies := sym.Kind == symbols.SymbolPackage || sym.Kind == symbols.SymbolNamespace
	if c.qualified {
		// After a qualifier the name is the segment written, and a definition the next qualifier.
		shadowed = false
		qualifies = qualifies || sym.Kind.IsDefinition()
	}
	if c.usageTarget && !sym.IsFeature() && !qualifies && sym.Kind != symbols.SymbolAlias {
		// A usage specializes a feature; a type of the name hides whatever is declared further out.
		c.hidden[s.ws.NameOf(sym)] = true
		return
	}
	if c.hidden[s.ws.NameOf(sym)] {
		return
	}
	if c.accepted != nil {
		c.held = append(c.held, sym)
		return
	}
	item := protocol.CompletionItem{
		Kind:   completionKind(sym.Kind),
		Detail: protocol.NewOptional(s.completionDetail(sym)),
	}
	if doc := s.symbolDocumentation(sym); doc != nil {
		item.Documentation = doc
	}
	named := c.addNamed
	switch {
	case c.usageTarget && qualifies:
		named = c.addQualifier
	case qualifies:
		named = c.addSegment
	}
	name := s.ws.NameOf(sym)
	if shadowed {
		if fqn := s.ws.FQNOf(sym); fqn != "" {
			item.Label = fqn
			item.InsertText.Clear()
			if text := source.QualifiedNameText(fqn); text != fqn {
				item.InsertText.Set(text)
			}
			c.add(item)
		}
		return
	}
	named(item, name)
	if short := s.ws.ShortNameOf(sym); short != "" && short != name {
		named(item, short)
	}
}

// judgeUsageTarget has c offer, at offset in scope, only what the usage written there may subset
// or, redefining, redefine with no error, wherever it is declared; a flow's payload is the flow's.
// Chained, the target ends a feature chain, by which a subsetting reaches what the usage does not access itself.
func (s *Server) judgeUsageTarget(c *completionItems, content []byte, scope *symbols.Scope, offset int, redefining, payload, chained bool) {
	c.usageTarget = true
	owner := scope.Owner()
	if flow := flowAt(content, scope, offset); flow != nil && payload {
		// The payload is the one written, not its flow; one declaring no name is the flow's `payload` (KerML 8.3.3.3.4).
		c.declaring = declaringAt(content, offset, flow)
		if c.declaring == nil {
			c.declaring = declaringAmong(content, offset, flow.AllMembers())
		}
		owner = flow.Owner()
	} else {
		c.declaring = declaringAt(content, offset, scope, scope.Parent())
	}
	declaring := c.declaring
	if declaring != nil && !payload && declaring.Owner() != nil {
		owner = declaring.Owner()
	}
	leads, walking := map[*symbols.Symbol]bool{}, map[*symbols.Symbol]bool{}
	var accepted func(syms []*symbols.Symbol, chained, qualified bool) []*symbols.Symbol
	accepted = func(syms []*symbols.Symbol, chained, qualified bool) []*symbols.Symbol {
		// After a qualifier, the next is offered for the names it leads to: one with none is a dead end.
		return slices.DeleteFunc(s.ws.SpecializableBy(model.SpecializationSite{
			Scope: scope, Owner: owner, Declaring: declaring, Redefining: redefining, Chained: chained, Qualified: qualified, At: offset,
		}, syms), func(sym *symbols.Symbol) bool {
			step := s.ws.AliasTarget(sym)
			if step.IsFeature() || !qualified {
				return false
			}
			if !leads[step] && !walking[step] {
				walking[step] = true
				leads[step] = len(accepted(accessibleFrom(scope, s.ws.MembersOf(scope, step)), false, true)) > 0
				delete(walking, step)
			}
			return !leads[step]
		})
	}
	c.accepted = func(syms []*symbols.Symbol) []*symbols.Symbol { return accepted(syms, chained, c.qualified) }
}

// accessibleFrom keeps the members a qualified name written in scope may end in: a private one
// only inside the namespace declaring it.
func accessibleFrom(scope *symbols.Scope, members []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, member := range members {
		inside := member.Visibility != ast.VisibilityPrivate
		for sc := scope; sc != nil && !inside; sc = sc.Parent() {
			inside = sc == member.OwnerScope
		}
		if inside {
			out = append(out, member)
		}
	}
	return out
}

// addHeld offers the symbols held for the position's judgment that it takes, in the order they came.
func (c *completionItems) addHeld(s *Server) {
	if c.accepted == nil {
		return
	}
	held, taken := c.held, map[*symbols.Symbol]bool{}
	for _, sym := range c.accepted(held) {
		taken[sym] = true
	}
	c.accepted, c.held = nil, nil
	for _, sym := range held {
		if taken[sym] {
			c.addSymbol(s, sym)
		} else {
			// The name still finds the feature left out, not one declared further out.
			c.hidden[symbols.MemberName(sym)] = true
		}
	}
}

// addQualifier offers item under the name label as the first segment of a qualified name: `M::`.
func (c *completionItems) addQualifier(item protocol.CompletionItem, label string) {
	item.Label = label
	text := source.NameText(label) + "::"
	item.InsertText.Set(text)
	if !c.replaced.IsZero() {
		item.TextEdit = &protocol.TextEdit{Range: c.qualifier, NewText: text}
	}
	c.add(item)
}

// addSegment offers item under the name label in place of the segment at the cursor alone, so the
// members written after a package or namespace stay: `Mod|::Motor` becomes `Modules::Motor`.
func (c *completionItems) addSegment(item protocol.CompletionItem, label string) {
	if !c.replaced.IsZero() {
		item.TextEdit = &protocol.TextEdit{Range: c.segment, NewText: c.separated(source.NameText(label))}
	}
	c.addNamed(item, label)
}

// addNamedSymbol offers sym under a visible spelling of its own — an alias name
// rather than the target's declared name.
func (c *completionItems) addNamedSymbol(s *Server, label string, sym *symbols.Symbol) {
	if sym == nil || label == "" {
		return
	}
	item := protocol.CompletionItem{
		Kind:   completionKind(sym.Kind),
		Detail: protocol.NewOptional(s.completionDetail(sym)),
	}
	if doc := s.symbolDocumentation(sym); doc != nil {
		item.Documentation = doc
	}
	c.addNamed(item, label)
}

// list returns the items, each replacing the name written at the cursor with its own spelling.
func (c *completionItems) list() *protocol.CompletionList {
	if written, ok := c.replaced.Get(); ok {
		for i := range c.items {
			if c.items[i].TextEdit != nil {
				continue
			}
			text := c.items[i].Label
			if inserted, ok := c.items[i].InsertText.Get(); ok {
				text = inserted
			}
			c.items[i].TextEdit = &protocol.TextEdit{Range: written, NewText: c.separated(text)}
		}
	}
	if c.quoted {
		for i := range c.items {
			c.items[i].FilterText.Set(source.UnrestrictedNameText(c.items[i].Label))
		}
	}
	return &protocol.CompletionList{IsIncomplete: false, Items: c.items}
}

// symbolDocumentation returns a declaration's owned `doc` bodies, then the notes
// above it, as prose for a Markdown client; nil when there is nothing to show.
func (s *Server) symbolDocumentation(sym *symbols.Symbol) *protocol.MarkupContent {
	if sym.DocName == "" {
		return nil
	}
	docs := s.ws.DocumentationOf(sym)
	notes := s.symbolNotes(sym)
	if s.wantsMarkdownCompletion() {
		prose := documentationProse(docs, notes)
		if prose == "" {
			return nil
		}
		return &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: prose}
	}
	text := documentationText(docs, notes)
	if text == "" {
		return nil
	}
	return &protocol.MarkupContent{Kind: protocol.MarkupKindPlainText, Value: text}
}

// completionDetail describes an element the way hover does: its kind, plus its typing.
func (s *Server) completionDetail(sym *symbols.Symbol) string {
	detail := sym.Notation()
	if t := s.typingText(sym); t != "" {
		detail += " : " + t
	}
	return detail
}

// typingText is the typing a usage writes, else the types it inherits from the
// features it redefines, subsets or references; "" when it has neither.
func (s *Server) typingText(sym *symbols.Symbol) string {
	if t := declaredTypeText(sym); t != "" {
		return t
	}
	return typeNames(s.ws.InheritedTypesOf(sym))
}

// declaredTypeText returns the qualified name a usage declares as its type,
// with the `~` of a conjugated typing (SysML v2 8.3.12.3), or
// "" for anything else — a definition, or an untyped usage.
func declaredTypeText(sym *symbols.Symbol) string {
	if texts := declaredTypeTexts(sym); len(texts) > 0 {
		return texts[0]
	}
	return ""
}

// declaredTypeTexts is every typing a declaration writes, in order.
func declaredTypeTexts(sym *symbols.Symbol) []string {
	var rels []*ast.Relationship
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		rels = decl.Relationships
	case *ast.CrossFeatureMember:
		rels = decl.Relationships
	default:
		return nil
	}
	var texts []string
	for _, rel := range rels {
		if rel == nil || rel.Kind != ast.RelTyping || rel.Target == nil {
			continue
		}
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		if qn, ok := target.(*ast.QualifiedName); ok {
			if rel.Conjugated {
				texts = append(texts, "~"+qn.Text())
			} else {
				texts = append(texts, qn.Text())
			}
		}
	}
	return texts
}

// completionKind maps a symbol kind to the LSP completion kind, so client icons
// distinguish definitions, usages, behaviors and packages.
func completionKind(k symbols.SymbolKind) protocol.CompletionItemKind {
	switch k {
	case symbols.SymbolPackage, symbols.SymbolNamespace, symbols.SymbolDependency,
		symbols.SymbolRelationship:
		return protocol.CompletionItemKindModule
	case symbols.SymbolAlias:
		return protocol.CompletionItemKindReference
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation:
		return protocol.CompletionItemKindText

	// Definitions name types.
	case symbols.SymbolEnumerationDef:
		return protocol.CompletionItemKindEnum
	case symbols.SymbolActionDef, symbols.SymbolCalcDef,
		symbols.SymbolConstraintDef, symbols.SymbolRequirementDef,
		symbols.SymbolCaseDef, symbols.SymbolAnalysisCaseDef,
		symbols.SymbolVerificationCaseDef, symbols.SymbolUseCaseDef:
		return protocol.CompletionItemKindFunction
	case symbols.SymbolPartDef, symbols.SymbolAttributeDef, symbols.SymbolItemDef,
		symbols.SymbolOccurrenceDef, symbols.SymbolIndividualDef,
		symbols.SymbolMetadataDef, symbols.SymbolMetaclass,
		symbols.SymbolViewDef, symbols.SymbolViewpointDef, symbols.SymbolRenderingDef,
		symbols.SymbolConcernDef, symbols.SymbolConnectionDef, symbols.SymbolFlowDef,
		symbols.SymbolPortDef, symbols.SymbolInterfaceDef, symbols.SymbolAllocationDef,
		symbols.SymbolStateDef:
		return protocol.CompletionItemKindClass

	// Usages name features of an enclosing element.
	case symbols.SymbolEnumerationUsage:
		return protocol.CompletionItemKindEnumMember
	case symbols.SymbolActionUsage, symbols.SymbolAcceptActionUsage, symbols.SymbolAssignmentActionUsage,
		symbols.SymbolPerformActionUsage, symbols.SymbolIfActionUsage, symbols.SymbolWhileLoopActionUsage,
		symbols.SymbolForLoopActionUsage, symbols.SymbolTerminateActionUsage, symbols.SymbolSendActionUsage, symbols.SymbolCalcUsage,
		symbols.SymbolConstraintUsage, symbols.SymbolRequirementUsage,
		symbols.SymbolCaseUsage, symbols.SymbolAnalysisCaseUsage,
		symbols.SymbolVerificationCaseUsage, symbols.SymbolUseCaseUsage:
		return protocol.CompletionItemKindMethod
	case symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage:
		return protocol.CompletionItemKindProperty
	default:
		return protocol.CompletionItemKindField
	}
}

// memberPathBefore returns the segments of the member access ending at offset:
// `v.`, `v.wh` and `A::'b c'::` yield [v], [v] and [A, b c]. The partial name being
// typed is excluded, since the client filters on it.
func memberPathBefore(content []byte, offset int) ([]string, bool) {
	if offset > len(content) {
		offset = len(content)
	}
	i := typedNameStart(content, offset)
	var path []string
	for {
		sep := separatorBefore(content, i)
		if sep == 0 {
			break
		}
		i -= sep
		start := nameStart(content, i)
		if start == i || isDigit(content[start]) {
			// A separator with no name before it, or a numeric literal such
			// as `1.` — neither is a member access.
			return nil, false
		}
		path = append([]string{naming.Unquote(string(content[start:i]))}, path...)
		i = start
	}
	return path, len(path) > 0
}

// separatorBefore returns the length of the member separator ending at i — 2
// for `::`, 1 for `.` — or 0 when no separator ends there.
func separatorBefore(content []byte, i int) int {
	if i >= 2 && content[i-1] == ':' && content[i-2] == ':' {
		return 2
	}
	if i >= 1 && content[i-1] == '.' {
		return 1
	}
	return 0
}

// identStart returns the offset at which the identifier ending at i begins,
// or i itself when no identifier character precedes i.
func identStart(content []byte, i int) int {
	start := i
	for start > 0 && isIdentByte(content[start-1]) {
		start--
	}
	return start
}

// nameStart returns the offset at which the name ending at i begins, a quoted name
// (`'b c'`) at its opening quote, or i itself when no name ends there.
func nameStart(content []byte, i int) int {
	if open, closed := quoteOpenBefore(content, i); closed {
		return open
	}
	return identStart(content, i)
}

// typedNameStart returns the offset at which the name being typed at i begins: the
// opening quote of a quoted name not yet closed, else as nameStart.
func typedNameStart(content []byte, i int) int {
	if open, closed := quoteOpenBefore(content, i); open < i && !closed {
		return open
	}
	return nameStart(content, i)
}

// writtenName returns the span of the name the cursor at i is in or before, from the segment being
// typed to the end of the qualified name it starts: `X::e|xt` yields `ext`, `|X::ext` the whole
// name and `'a|::b'` the quoted name. It is empty at i where no name is written.
func writtenName(content []byte, i int) source.Span {
	if i > len(content) {
		i = len(content)
	}
	start := typedNameStart(content, i)
	end := writtenEnd(content, start, i)
	if end < i {
		// The quoted name before i is closed, or not closed on its line: nothing follows the cursor.
		return source.Span{Offset: start, Len: i - start}
	}
	for end > start && end+2 <= len(content) && content[end] == ':' && content[end+1] == ':' {
		next := nameEnd(content, end+2)
		if next == end+2 {
			break
		}
		end = next
	}
	return source.Span{Offset: start, Len: end - start}
}

// writtenQualifier returns the span a qualifier takes the place of at i: the first segment of the name
// there with the `::` after it (`X::` of `|X::ext`), else the quoted name i is in, else what is typed of a name
// up to i, so a member written after the cursor is kept.
func writtenQualifier(content []byte, i int) source.Span {
	if i > len(content) {
		i = len(content)
	}
	start := typedNameStart(content, i)
	end := writtenEnd(content, start, i)
	if end >= i && end > start && end+2 <= len(content) && content[end] == ':' && content[end+1] == ':' && nameEnd(content, end+2) > end+2 {
		return source.Span{Offset: start, Len: end + 2 - start}
	}
	if start < i && end >= i && content[start] == '\'' {
		// A quoted name is one segment, whatever it holds: the cursor in it is in all of it.
		return source.Span{Offset: start, Len: end - start}
	}
	return source.Span{Offset: start, Len: i - start}
}

// writtenSegment returns the span of the one segment the cursor at i is in or before: `Mod` of
// `Mod|::Motor`, and what is typed up to i where the name there does not reach it.
func writtenSegment(content []byte, i int) source.Span {
	if i > len(content) {
		i = len(content)
	}
	start := typedNameStart(content, i)
	return source.Span{Offset: start, Len: max(writtenEnd(content, start, i), i) - start}
}

// writtenEnd returns the end of the name starting at start, as nameEnd, and start where the cursor at
// i stands before a keyword there: `of |from a` writes no name yet, and `from` is not one to replace.
func writtenEnd(content []byte, start, i int) int {
	end := nameEnd(content, start)
	if i != start || !source.IsKeyword(string(content[start:end])) {
		return end
	}
	if bytes.HasSuffix(content[:start], []byte("::")) || bytes.HasPrefix(content[end:], []byte("::")) {
		// A segment of a qualified name is a name, whatever word it is.
		return end
	}
	return start
}

// beforeKeyword reports whether the cursor at i stands directly before a keyword that is no name to
// replace: `of |from a`, and not `of de| from a`, `of | from a` or `X::|default`.
func beforeKeyword(content []byte, i int) bool {
	if i > len(content) {
		i = len(content)
	}
	start := typedNameStart(content, i)
	return start == i && nameEnd(content, start) > start && writtenEnd(content, start, i) == start
}

// insideQuotedName reports whether the name typed up to the cursor at i opens with a quote: `'ca|`,
// `'cargo|::main'` and `'my part'|`, and not `|'my part'`.
func insideQuotedName(content []byte, i int) bool {
	if i > len(content) {
		i = len(content)
	}
	start := typedNameStart(content, i)
	return start < i && content[start] == '\''
}

// nameEnd returns the offset at which the name starting at i ends, a quoted name past its closing
// quote; i itself when no name starts there or its quote is not closed on the line.
func nameEnd(content []byte, i int) int {
	if i >= len(content) || content[i] != '\'' {
		end := i
		for end < len(content) && isIdentByte(content[end]) {
			end++
		}
		return end
	}
	for at := i + 1; at < len(content) && content[at] != '\n'; at++ {
		switch content[at] {
		case '\\':
			at++
		case '\'':
			return at + 1
		}
	}
	return i
}

// quoteOpenBefore returns the opening quote of the quoted name that ends at i (closed)
// or is still open there, reading i's line from its start past string literals; i when
// neither holds.
func quoteOpenBefore(content []byte, i int) (open int, closed bool) {
	line := bytes.LastIndexByte(content[:i], '\n') + 1
	for at := line; at < i; at++ {
		switch content[at] {
		case '\'', '"':
			quote, from := content[at], at
			at = quotedEnd(content, at, i)
			if quote != '\'' {
				continue
			}
			if at >= i {
				return from, false
			}
			if at == i-1 {
				return from, true
			}
		case '/':
			if at+1 < i && content[at+1] == '/' {
				return i, false
			}
			if at+1 < i && content[at+1] == '*' {
				end := bytes.Index(content[at+2:i], []byte("*/"))
				if end < 0 {
					return i, false
				}
				at += 2 + end + 1
			}
		}
	}
	return i, false
}

// quotedEnd returns the closing quote of the literal opening at from, past its
// escapes; i or more when the literal is still open at i.
func quotedEnd(content []byte, from, i int) int {
	at := from + 1
	for ; at < i && content[at] != content[from]; at++ {
		if content[at] == '\\' {
			at++
		}
	}
	return at
}

func isIdentByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || isDigit(b)
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// bodyScopeAt returns scope, or its parent when offset lies in the header of
// scope's owning declaration rather than inside its body.
func bodyScopeAt(content []byte, scope *symbols.Scope, offset int) *symbols.Scope {
	owner := scope.Owner()
	if owner == nil {
		return scope
	}
	if body, hasBody := identity.BodyOf(content, owner.DeclSpan); !hasBody || offset <= body.Offset {
		return scope.Parent()
	}
	return scope
}

// enclosingScope returns the deepest scope under root whose declaration or, for a
// body-local scope (which no symbol owns), node span contains offset; else root.
func enclosingScope(root *symbols.Scope, offset int) *symbols.Scope {
	best := root
	for _, child := range root.Children() {
		if !child.BodyLocal() || child.Node() == nil {
			continue
		}
		sp := child.Node().Span()
		if loop, isLoop := child.Node().(*ast.WhileLoopActionNode); isLoop && loop.Collection != nil {
			if seq := loop.Collection.Span(); offset >= seq.Offset && offset <= seq.End() {
				// A body expression in the sequence is a scope of its own under the sequence's.
				if sequence := child.LoopSequence(root); sequence != root {
					return enclosingScope(sequence, offset)
				}
				continue
			}
		}
		if offset >= sp.Offset && offset < sp.End() && !resolvesOutsideBody(child, offset) {
			return enclosingScope(child, offset)
		}
	}
	for _, sym := range root.Members() {
		if sym.Scope == nil {
			continue
		}
		sp := sym.DeclSpan
		if offset >= sp.Offset && offset < sp.End() {
			return enclosingScope(sym.Scope, offset)
		}
	}
	return best
}

// resolvesOutsideBody reports whether offset lies in a part of body-local scope's node the resolver
// reads in the enclosing scope: a body parameter's or `for` variable's declaration, a loop's outer guard.
func resolvesOutsideBody(scope *symbols.Scope, offset int) bool {
	within := func(n ast.Node) bool {
		return n != nil && offset >= n.Span().Offset && offset <= n.Span().End()
	}
	switch n := scope.Node().(type) {
	case *ast.BodyExpr:
		for i := range n.Params {
			if p := &n.Params[i]; offset >= p.Span.Offset && offset <= bodyParamEnd(p) {
				return true
			}
		}
	case *ast.WhileLoopActionNode:
		if n.Collection != nil && offset <= n.Collection.Span().End() {
			return true
		}
		return scope.LoopGuard() != scope && (within(n.Condition) || within(n.Until))
	}
	return false
}

// bodyParamEnd returns the offset p's declaration ends at: the furthest end of its name,
// typing, specializations, multiplicity and value.
func bodyParamEnd(p *ast.BodyParam) int {
	end := p.Span.End()
	parts := []ast.Node{p.Value}
	if p.Type != nil {
		parts = append(parts, p.Type)
	}
	if p.Multiplicity != nil {
		parts = append(parts, p.Multiplicity)
	}
	for _, rel := range p.Relationships {
		parts = append(parts, rel)
	}
	for _, part := range parts {
		if part != nil {
			end = max(end, part.Span().End())
		}
	}
	return end
}

// calcTypingPositionAt reports whether offset sits in the type position of a
// calc usage declaration: after the `:` of `calc <name> :`.
func calcTypingPositionAt(content []byte, offset int) bool {
	if offset > len(content) {
		offset = len(content)
	}
	i := identStart(content, offset)
	i = skipSpacesBefore(content, i)
	if i < 1 || content[i-1] != ':' || (i < len(content) && content[i] == '>') {
		return false
	}
	if i >= 2 && (content[i-2] == ':' || content[i-2] == '>') {
		return false // `::` is a qualifier, `>:` ends nothing
	}
	i = skipSpacesBefore(content, i-1)
	start := identStart(content, i)
	if start == i {
		return false
	}
	i = skipSpacesBefore(content, start)
	start = identStart(content, i)
	return string(content[start:i]) == "calc"
}

// memberPathStart returns the offset at which the member access ending at
// offset begins: the start of `A::B::` for an offset after it.
func memberPathStart(content []byte, offset int) int {
	if offset > len(content) {
		offset = len(content)
	}
	i := typedNameStart(content, offset)
	for {
		sep := separatorBefore(content, i)
		if sep == 0 {
			return i
		}
		i = nameStart(content, i-sep)
	}
}

// queryTypeMembers filters members to what a query type may be spelled with:
// query definitions and the namespaces qualifying one.
func queryTypeMembers(s *Server, members []*symbols.Symbol) []*symbols.Symbol {
	queries := map[*symbols.Symbol]bool{}
	for _, sym := range s.ws.QueryDefinitions(members) {
		queries[sym] = true
	}
	var out []*symbols.Symbol
	for _, sym := range members {
		if sym == nil {
			continue
		}
		if queries[sym] || sym.Kind == symbols.SymbolPackage || sym.Kind == symbols.SymbolNamespace {
			out = append(out, sym)
		}
	}
	return out
}

// skipSpacesBefore returns the offset before any run of blanks ending at i.
func skipSpacesBefore(content []byte, i int) int {
	for i > 0 && (content[i-1] == ' ' || content[i-1] == '\t' || content[i-1] == '\n' || content[i-1] == '\r') {
		i--
	}
	return i
}

// insideDocumentDefinition reports whether the scope chain sits inside a native
// document definition.
func (s *Server) insideDocumentDefinition(scope *symbols.Scope) bool {
	for sc := scope; sc != nil; sc = sc.Parent() {
		if owner := sc.Owner(); owner != nil && s.ws.IsDocumentDefinition(owner) {
			return true
		}
	}
	return false
}

// valuePositionAt reports whether offset sits after the `=` of the statement
// it is in — a value, which resolves in the enclosing scope chain rather than
// against the metadata definition's features.
func valuePositionAt(content []byte, offset int) bool {
	if offset > len(content) {
		offset = len(content)
	}
	for i := offset - 1; i >= 0; i-- {
		switch content[i] {
		case '=':
			return true
		case ';', '{', '}':
			return false
		}
	}
	return false
}

// flowAt returns the scope of the flow or message whose declaration offset sits in: scope itself, the
// flow whose payload scope is, or scope's child that holds offset or ends before it with only blanks between.
func flowAt(content []byte, scope *symbols.Scope, offset int) *symbols.Scope {
	flowOf := func(sc *symbols.Scope) *ast.Usage {
		if u, ok := sc.Node().(*ast.Usage); ok && u.Kind == ast.UsageFlow {
			return u
		}
		return nil
	}
	if flowOf(scope) != nil {
		return scope
	}
	if parent := scope.Parent(); parent != nil {
		if u := flowOf(parent); u != nil && u.FlowEnds != nil && ast.Node(u.FlowEnds.PayloadDecl) == scope.Node() {
			return parent
		}
	}
	for _, child := range scope.Children() {
		if flowOf(child) == nil {
			continue
		}
		sp := child.Node().Span()
		if sp.Offset <= offset && offset <= len(content) &&
			(offset < sp.End() || len(bytes.TrimSpace(content[sp.End():offset])) == 0) {
			return child
		}
	}
	return nil
}

// declarationTargetAt reports whether offset sits where the declaration being written names what it
// specializes, whether by a redefinition, whether it names that, or its type, for a flow's payload,
// whether the declaration is a usage rather than a definition or a KerML type, and whether offset
// sits where the declaration names anything at all: its type, or what it specializes. opening holds
// the keywords that may stand in place of that name: the clauses an unnamed flow payload opens with.
func declarationTargetAt(content []byte, offset int) (specializing, redefining, payload, usage, named bool, opening []string) {
	offset = typedNameStart(content, min(offset, len(content)))
	afterOf, inList, target, bounds, bounded, flowing, usage := false, false, false, false, false, false, true
	lx := lexer.New(source.New("", content[statementStart(content, offset):offset]))
	qualified := false
	for t := lx.Next(); t.Kind != lexer.EOF; t = lx.Next() {
		switch {
		case t.IsTrivia():
		case t.Kind == lexer.Keyword && declaresType[t.KeywordID] && !qualified:
			usage = false
		case bounds:
			bounds = t.Kind != lexer.RBracket
		case afterOf && target && !inList && t.Kind == lexer.LBracket:
			// `of [1] T`: the multiplicity may precede the payload's type.
			bounds, bounded = true, true
		case qualified:
			// A segment of a qualified name is a name, whatever word it is (`Carry::default`).
			qualified, target = false, false
		case t.Kind == lexer.ColonColon, t.Kind == lexer.Dot:
			qualified, target = true, false
		case t.Kind == lexer.Keyword && (t.KeywordID == "flow" || t.KeywordID == "message"):
			// Only these declare a payload after `of`; a binding or a featuring names a feature there.
			flowing, inList, target = true, false, false
		case t.Kind == lexer.Keyword && t.KeywordID == "of":
			// The name after `of` is the payload's type until more is written.
			afterOf, inList, target, bounded, specializing, redefining = true, false, true, false, false, false
		case afterOf && t.Kind == lexer.Keyword && (t.KeywordID == "from" || t.KeywordID == "to"):
			afterOf, inList, target = false, false, false
		case t.Kind == lexer.Eq, t.Kind == lexer.ColonEq, t.Kind == lexer.Keyword && t.KeywordID == "default":
			// A value follows: the names in it are not what the declaration specializes.
			return false, false, false, usage, false, nil
		case t.Kind == lexer.Colon:
			inList, target, specializing, redefining = true, true, false, false
		case t.Kind == lexer.ColonGt, t.Kind == lexer.ColonGtGt, t.Kind == lexer.ColonColonGt, t.Kind == lexer.EqGt,
			t.Kind == lexer.Keyword && (t.KeywordID == "subsets" || t.KeywordID == "redefines" ||
				t.KeywordID == "references" || t.KeywordID == "crosses"):
			inList, target, specializing = true, true, true
			redefining = t.Kind == lexer.ColonGtGt || t.Kind == lexer.Keyword && t.KeywordID == "redefines"
		case t.Kind == lexer.Comma:
			target = inList
		case t.Kind == lexer.Identifier, t.Kind == lexer.UnrestrictedName:
			target = false
		default:
			inList, target = false, false
		}
	}
	target = target && !bounds
	switch {
	case !target || !afterOf || !flowing || inList:
	case bounded:
		// `of [1] default …` is no payload: a value needs a specialization before it there.
		opening = payloadClauses[:len(payloadClauses)-1]
	default:
		opening = payloadClauses
	}
	return target && specializing, target && redefining, target && afterOf, usage, target, opening
}

// payloadClauses holds the keywords a flow's payload may open with where it declares no name, the
// value's last: `of redefines q`, `of default 1`. `crosses` is none: a payload is no end feature.
var payloadClauses = []string{"redefines", "references", "subsets", "default"}

// declaresType holds the keywords of a declaration that specializes types rather than features.
var declaresType = map[string]bool{
	"def": true, "type": true, "classifier": true, "class": true, "struct": true, "datatype": true,
	"assoc": true, "behavior": true, "function": true, "predicate": true, "interaction": true,
	"metaclass": true, "specialization": true, "subclassifier": true, "subtype": true,
}

// declaringAt returns the element being written in the statement offset is in: the member of one of
// scopes whose declaration opens last there, a flow's payload rather than the flow.
func declaringAt(content []byte, offset int, scopes ...*symbols.Scope) *symbols.Symbol {
	offset = identStart(content, min(offset, len(content)))
	start := statementStart(content, offset)
	var members []*symbols.Symbol
	for _, sc := range scopes {
		if sc != nil {
			members = append(members, sc.Members()...)
		}
	}
	return declaringIn(start, offset, members)
}

// declaringAmong is declaringAt over members, which may declare no name.
func declaringAmong(content []byte, offset int, members []*symbols.Symbol) *symbols.Symbol {
	offset = identStart(content, min(offset, len(content)))
	return declaringIn(statementStart(content, offset), offset, members)
}

// declaringIn returns the member whose declaration opens last in [start, offset).
func declaringIn(start, offset int, members []*symbols.Symbol) *symbols.Symbol {
	var declaring *symbols.Symbol
	for _, sym := range members {
		if sym == nil || sym.Decl == nil {
			continue
		}
		if at := sym.Decl.Span().Offset; start <= at && at < offset &&
			(declaring == nil || at > declaring.Decl.Span().Offset) {
			declaring = sym
		}
	}
	return declaring
}

// statementStart returns where the statement offset is in begins: after the last `;`, `{` or `}` token,
// one inside a comment or a quoted name being none.
func statementStart(content []byte, offset int) int {
	start := 0
	lx := lexer.New(source.New("", content[:min(offset, len(content))]))
	for t := lx.Next(); t.Kind != lexer.EOF; t = lx.Next() {
		if t.Kind == lexer.Semicolon || t.Kind == lexer.LBrace || t.Kind == lexer.RBrace {
			start = t.Span.End()
		}
	}
	return start
}
