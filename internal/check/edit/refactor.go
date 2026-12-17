package edit

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// tracked is replacement text that remembers where the source bytes it copies land in it.
type tracked struct {
	b      strings.Builder
	copies []copied
}

// copied is a source range written into replacement text: to holds, per byte, its
// offset in that text, or -1 for one the copy drops.
type copied struct {
	from source.Span
	to   []int
}

func (t *tracked) write(text string) { t.b.WriteString(text) }

// copy writes span of m's source as it is written.
func (t *tracked) copy(m Model, span source.Span) {
	to := make([]int, span.Len)
	for k := range to {
		to[k] = t.b.Len() + k
	}
	t.copies = append(t.copies, copied{from: span, to: to})
	t.b.WriteString(m.Source.Text(span))
}

// carry writes c, the re-indented notation of span.
func (t *tracked) carry(span source.Span, c carried) {
	to := make([]int, len(c.at))
	for k, at := range c.at {
		to[k] = -1
		if at >= 0 {
			to[k] = t.b.Len() + at
		}
	}
	t.copies = append(t.copies, copied{from: span, to: to})
	t.b.WriteString(c.text)
}

// relocation is a set of splices of one document whose texts carry source bytes
// to new places: the declarations a refactoring moves rather than rewrites.
type relocation struct {
	splices []splice
	copies  [][]copied
}

func (rl *relocation) add(sp splice, t *tracked) {
	sp.text = t.b.String()
	rl.splices = append(rl.splices, sp)
	rl.copies = append(rl.copies, t.copies)
}

// landed is where byte o of the source is once the splices are applied, or -1
// for a byte they drop.
func (rl *relocation) landed(o int) int {
	order := make([]int, len(rl.splices))
	for k := range order {
		order[k] = k
	}
	sort.SliceStable(order, func(a, b int) bool {
		return rl.splices[order[a]].span.Offset < rl.splices[order[b]].span.Offset
	})
	start, shifted, replaced := 0, o, false
	for _, k := range order {
		sp := rl.splices[k]
		at := sp.span.Offset + start
		for _, c := range rl.copies[k] {
			if o >= c.from.Offset && o < c.from.End() {
				if to := c.to[o-c.from.Offset]; to >= 0 {
					return at + to
				}
				return -1
			}
		}
		growth := len(sp.text) - sp.span.Len
		start += growth
		switch {
		case sp.span.End() <= o:
			shifted += growth
		case sp.span.Offset <= o:
			replaced = true
		}
	}
	if replaced {
		return -1
	}
	return shifted
}

// referencesIn resolves every name written under root, the tree of the model's
// document doc as it stands, to the element each of its segments reaches.
func referencesIn(r *resolve.Resolver, doc string, root *ast.RootNamespace, rootScope *symbols.Scope) []reference {
	seen := map[*ast.QualifiedName]bool{}
	var out []reference
	for _, ref := range resolve.References(root, rootScope) {
		if ref.QN == nil || seen[ref.QN] {
			continue
		}
		seen[ref.QN] = true
		r.ResolveReference(ref)
		reached := make([]*symbols.Symbol, len(ref.QN.Parts))
		resolved := false
		for part, seg := range ref.QN.Parts {
			sym, ok := r.PartSymbol(ref.QN, part)
			if !ok || isDeclaration(doc, seg.Span, sym) {
				continue
			}
			reached[part], resolved = sym, true
		}
		if resolved {
			out = append(out, reference{ref: ref, reached: reached})
		}
	}
	return out
}

// kept refuses the relocation when a name of the workspace would reach another element
// than it does, or none. A model analyzed in no index is judged by its syntax alone.
func (m Model) kept(i int, op Operation, verb string, rl *relocation) error {
	if m.NewIndex == nil {
		return nil
	}
	own := m.Source.Name()
	r, _ := m.resolver()
	docs := m.workspaceDocuments()
	before := make(map[string][]reference, len(docs))
	for _, doc := range docs {
		if root, scope, ok := m.documentRoot(doc); ok {
			before[doc] = referencesIn(r, doc, root, scope)
		}
	}
	if m.reindex == nil {
		m.reindex = newReindexer(m)
	}
	edited := unedited(m)
	if err := m.rewrite(edited, rl.splices); err != nil {
		return err
	}
	after := reparseModel(m, edited)
	if introduced := introduced(parser.AsDiagnostics(m.ParseDiags, nil), parser.AsDiagnostics(after.ParseDiags, nil)); len(introduced) > 0 {
		return &Error{
			Failure:        FailureResultInvalid,
			OperationIndex: i,
			Diagnostics:    introduced,
			Diagnosed:      after.Source,
			Message:        "the rewritten notation does not parse: " + introduced[0].Message,
		}
	}
	ra, _ := after.resolver()
	identityBefore := func(sym *symbols.Symbol) string {
		if sym.DocName == own {
			return strconv.Itoa(rl.landed(symbolSpan(sym).Offset))
		}
		return foreignIdentity(m.Index, sym)
	}
	identityAfter := func(sym *symbols.Symbol) string {
		if sym.DocName == own {
			return strconv.Itoa(symbolSpan(sym).Offset)
		}
		return foreignIdentity(after.Index, sym)
	}
	for _, doc := range docs {
		root, scope, ok := after.documentRoot(doc)
		if !ok {
			continue
		}
		segments := map[int]placed{}
		for _, ref := range resolve.References(root, scope) {
			if ref.QN == nil {
				continue
			}
			ra.ResolveReference(ref)
			for part, seg := range ref.QN.Parts {
				if _, done := segments[seg.Span.Offset]; !done {
					segments[seg.Span.Offset] = placed{ref: ref, part: part}
				}
			}
		}
		for _, ref := range before[doc] {
			for part, sym := range ref.reached {
				if sym == nil {
					continue
				}
				at := ref.ref.QN.Parts[part].Span.Offset
				if doc == own {
					if at = rl.landed(at); at < 0 {
						continue // a name the refactoring itself rewrites
					}
				}
				seg, ok := segments[at]
				if ok {
					reached, resolved := ra.PartSymbol(seg.ref.QN, seg.part)
					if resolved && identityAfter(reached) == identityBefore(sym) {
						continue
					}
				}
				return m.refuseRelocation(i, op, verb, doc, ref, part)
			}
		}
	}
	return nil
}

// refuseRelocation is the refusal of a refactoring that segment part of ref, written
// in doc, would not survive: it would reach another element, or none.
func (m Model) refuseRelocation(i int, op Operation, verb, doc string, ref reference, part int) error {
	name := op.Target
	if sym := ref.reached[part]; sym != nil && sym.Named() {
		name = notationName(sym)
	}
	site := docLabel(doc)
	var referrers []Referrer
	if referrer, ok := m.referrer(doc, ref.ref, ref.ref.QN.Parts[part].Span.Offset); ok {
		site = referrer.name
		referrers = []Referrer{referrer.referrer()}
	}
	return &Error{
		Failure:        FailureMoveReferenced,
		OperationIndex: i,
		Referring:      referring(m.Source.Name(), referrers),
		Referrers:      referrers,
		Message: fmt.Sprintf("%s cannot be %s: the reference to %s in %s would no longer reach it",
			op.Target, verb, name, site),
	}
}

// notRefactored refuses operation i on a declaration written in a form the refactoring does not rewrite.
func notRefactored(i int, op Operation, reason string) *Error {
	return &Error{Failure: FailureIllegalKind, OperationIndex: i, Message: op.Target + " " + reason}
}

// plainUsage says why usage is not one a definition is extracted from or inlined
// into, or "" when it is: a declaration by its kind keyword alone.
func plainUsage(usage *ast.Usage) string {
	switch {
	case usage.Keyword == "" || usage.PrefixKeyword != "" || usage.IsExtendedUsage():
		return "is not declared by a kind keyword of its own"
	case usage.IsVariant, usage.IsEnd, usage.IsEvent, usage.IsResult, usage.IsBodyParameter,
		usage.IsActionNode, usage.IsAccept, usage.IsTerminate, usage.DeclaresRequirement:
		return "is declared in a form that takes its meaning from where it is written"
	case len(usage.ConnectorEnds) > 0 || usage.FlowEnds != nil || usage.CrossFeature != nil:
		return "connects ends, which a definition does not carry"
	}
	return ""
}

// definitionKind is the member kind of the definition a usage keyword's usages
// are defined by in m's language, or false where it has none.
func (m Model) definitionKind(keyword string) (string, bool) {
	kind := keyword + " def"
	entry, ok := memberKinds[kind]
	return kind, ok && entry.definition && entry.languages[m.Source.Kind()]
}

// body is the span of decl's braced body, from a state's `parallel` when it has
// one, through its closing brace; false for a declaration written without one.
func (m Model) body(decl ast.Node) (source.Span, bool) {
	span, hasBody := bodyInfo(decl)
	if !hasBody {
		return source.Span{}, false
	}
	tokens := m.tokenData().tokens
	end := sort.Search(len(tokens), func(k int) bool { return tokens[k].Span.Offset >= span.End() })
	depth := 0
	for k := end - 1; k >= 0 && tokens[k].Span.Offset >= span.Offset; k-- {
		switch tokens[k].Kind {
		case lexer.RBrace:
			depth++
		case lexer.LBrace:
			depth--
		}
		if depth > 0 {
			continue
		}
		if tokens[k].Kind != lexer.LBrace || tokens[end-1].Kind != lexer.RBrace {
			break
		}
		start := tokens[k].Span.Offset
		if p := before(tokens, k); p >= 0 && m.Source.Text(tokens[p].Span) == "parallel" {
			start = tokens[p].Span.Offset
		}
		return source.Span{Offset: start, Len: tokens[end-1].Span.End() - start}, true
	}
	return source.Span{}, false
}

// before is the index of the last token ahead of tokens[k] that is no trivia, or -1.
func before(tokens []lexer.Token, k int) int {
	for k--; k >= 0 && tokens[k].IsTrivia(); k-- {
	}
	return max(k, -1)
}

// visibilityOf is the visibility keyword decl is written after, or "".
func (m Model) visibilityOf(decl source.Span) string {
	tokens := m.tokenData().tokens
	k := sort.Search(len(tokens), func(k int) bool { return tokens[k].Span.Offset >= decl.Offset })
	if k < len(tokens) && tokens[k].Kind == lexer.Keyword {
		switch tokens[k].KeywordID {
		case "public", "private", "protected":
			return tokens[k].KeywordID
		}
	}
	return ""
}

// targetList is the span of the targets of rels of kind, one comma-separated list, zero when
// there is none; false when they are not one list or one is conjugated.
func (m Model) targetList(rels []*ast.Relationship, kind ast.RelationshipKind) (source.Span, bool) {
	var list source.Span
	for _, rel := range rels {
		if rel.Kind != kind {
			continue
		}
		if rel.Conjugated {
			return source.Span{}, false
		}
		span := rel.Span()
		if list.Len == 0 {
			list = span
			continue
		}
		between := source.Span{Offset: list.End(), Len: span.Offset - list.End()}
		if between.Len < 0 || strings.TrimSpace(m.Source.Text(between)) != "," {
			return source.Span{}, false
		}
		list.Len = span.End() - list.Offset
	}
	return list, true
}

// definitionName is the name an extracted definition takes when none is asked
// for: the usage's with its initial in upper case, or false when that is no other name.
func definitionName(usage string) (string, bool) {
	first, size := utf8.DecodeRuneInString(usage)
	if size == 0 || !unicode.IsLower(first) || lexer.NameProblem(usage) != "" {
		return "", false
	}
	return string(unicode.ToUpper(first)) + usage[size:], true
}

// extractSplices rewrites a usage as a definition carrying its types and body, followed by
// the usage defined by it: `part e : A { … }` becomes `part def E :> A { … }` and `part e : E;`.
func (m Model) extractSplices(i int, op Operation) ([]splice, error) {
	sym, err := m.target(i, op)
	if err != nil {
		return nil, err
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return nil, notRefactored(i, op, "is a "+sym.Notation()+", not a usage a definition is extracted from")
	}
	if reason := plainUsage(usage); reason != "" {
		return nil, notRefactored(i, op, reason+", so no definition is extracted from it")
	}
	kind, ok := m.definitionKind(usage.Keyword)
	if !ok {
		return nil, notRefactored(i, op, "is a "+usage.Keyword+", which no definition of its own kind defines")
	}
	if usage.Ident.Name == "" || usage.Ident.NameSpan.Len == 0 {
		return nil, &Error{Failure: FailureNotNamed, OperationIndex: i,
			Message: op.Target + " declares no name for a definition to be extracted under"}
	}
	name := op.NewName
	if name == "" {
		if name, ok = definitionName(usage.Ident.Name); !ok {
			return nil, &Error{Failure: FailureInvalidName, OperationIndex: i,
				Message: fmt.Sprintf("no definition name follows from %q; name the definition", usage.Ident.Name)}
		}
	}
	if err := checkName(i, name); err != nil {
		return nil, err
	}
	owner := sym.OwnerScope.Node()
	if owner == nil {
		owner = m.Root
	}
	if owner != m.Root && !parser.BodyAdmitsMember(owner, kind) {
		return nil, notRefactored(i, op, fmt.Sprintf("is declared in a body that admits no %s", kind))
	}
	if nameTaken(sym.OwnerScope, name) {
		return nil, &Error{Failure: FailureMemberNameTaken, OperationIndex: i,
			Message: fmt.Sprintf("%s already declares %q", m.namespaceName(m.Source.Name(), sym.OwnerScope), symbolName(name))}
	}
	types, ok := m.targetList(usage.Relationships, ast.RelTyping)
	if !ok {
		return nil, notRefactored(i, op, "is typed by a conjugated type or in more than one clause, which a definition does not specialize")
	}

	decl := symbolSpan(sym)
	header := &tracked{}
	if visibility := m.visibilityOf(decl); visibility != "" {
		header.write(visibility + " ")
	}
	header.write(kind + " " + name)
	if types.Len > 0 {
		header.write(" :> ")
		header.copy(m, types)
	}
	// defined writes the usage's own notation through end with the definition as its type.
	defined := func(t *tracked, end int) {
		if types.Len > 0 {
			t.copy(m, source.Span{Offset: decl.Offset, Len: types.Offset - decl.Offset})
			t.write(name)
			t.copy(m, source.Span{Offset: types.End(), Len: end - types.End()})
			return
		}
		named := usage.Ident.NameSpan.End()
		t.copy(m, source.Span{Offset: decl.Offset, Len: named - decl.Offset})
		t.write(" : " + name)
		t.copy(m, source.Span{Offset: named, Len: end - named})
	}
	rl := &relocation{}
	// The usage goes on a line of its own below the definition, or beside it
	// when the declaration shares its line with what precedes it.
	indent := lineIndent(m.Source.Bytes(), decl.Offset)
	between := source.DominantNewline(m.Source.Bytes()) + indent
	if !onlyWhitespace(m.Source.Bytes()[decl.Offset-len(indent) : decl.Offset]) {
		between = " "
	}
	if body, hasBody := m.body(usage); hasBody {
		end := body.Offset
		for end > decl.Offset && isSpace(m.Source.Bytes()[end-1]) {
			end--
		}
		header.write(" ")
		rl.add(splice{span: source.Span{Offset: decl.Offset, Len: body.Offset - decl.Offset}, opIndex: i, target: op.Target}, header)
		rest := &tracked{}
		rest.write(between)
		defined(rest, end)
		rest.write(";")
		rl.add(splice{span: source.Span{Offset: body.End()}, opIndex: i, target: op.Target}, rest)
	} else {
		semi, ok := m.terminator(usage)
		if !ok {
			return nil, notRefactored(i, op, "is not terminated by a `;` or a body")
		}
		header.write(";" + between)
		defined(header, semi.Offset)
		rl.add(splice{span: source.Span{Offset: decl.Offset, Len: semi.Offset - decl.Offset}, opIndex: i, target: op.Target}, header)
	}
	if err := m.kept(i, op, "extracted into a definition", rl); err != nil {
		return nil, err
	}
	return rl.splices, nil
}

// inlineSplices is the inverse of extractSplices: the one usage a definition defines takes
// its generals as its types and its body, and the definition is removed.
func (m Model) inlineSplices(i int, op Operation) ([]splice, error) {
	sym, err := m.target(i, op)
	if err != nil {
		return nil, err
	}
	def, ok := sym.Decl.(*ast.Definition)
	if !ok {
		return nil, notRefactored(i, op, "is a "+sym.Notation()+", not a definition to inline into its usage")
	}
	switch {
	case !def.HasDefKeyword:
		return nil, notRefactored(i, op, "is a "+def.Keyword+", which no usage of its own kind takes the place of")
	case def.IsAbstract, def.IsVariation, def.IsIndividual, def.IsAll, def.IsConstant, def.IsEvent,
		def.Multiplicity != nil, len(def.Prefixes) > 0:
		return nil, notRefactored(i, op, "is declared with modifiers its usage would not carry")
	}
	generals, ok := m.targetList(def.Relationships, ast.RelSpecializes)
	for _, rel := range def.Relationships {
		ok = ok && rel.Kind == ast.RelSpecializes
	}
	if !ok {
		return nil, notRefactored(i, op, "states relationships a usage does not write as its types")
	}
	usage, typing, err := m.onlyUsage(i, op, sym)
	if err != nil {
		return nil, err
	}

	rl := &relocation{}
	types := &tracked{}
	typed := typing.Span()
	if generals.Len > 0 {
		types.copy(m, generals)
	} else {
		typed = m.typingClause(typed)
	}
	rl.add(splice{span: typed, opIndex: i, target: op.Target}, types)
	if body, hasBody := m.body(def); hasBody {
		semi, ok := m.terminator(usage)
		if !ok {
			return nil, notRefactored(i, op, "defines a usage that is not terminated by a `;`")
		}
		carriedBody := &tracked{}
		carriedBody.write(" ")
		carriedBody.carry(body, m.carried(body, def.Span().Offset, lineIndent(m.Source.Bytes(), usage.Span().Offset)))
		rl.add(splice{span: semi, opIndex: i, target: op.Target}, carriedBody)
	}
	rl.add(splice{span: m.ownLines(symbolSpan(sym)), opIndex: i, target: op.Target}, &tracked{})
	if err := checkOverlap(rl.splices); err != nil {
		return nil, err
	}
	if err := m.kept(i, op, "inlined", rl); err != nil {
		return nil, err
	}
	return rl.splices, nil
}

// onlyUsage is the one usage the definition sym defines and the typing that says
// so, or the refusal of an inline: a definition named anywhere else stays.
func (m Model) onlyUsage(i int, op Operation, sym *symbols.Symbol) (*ast.Usage, *ast.Relationship, error) {
	own := m.Source.Name()
	r, _ := m.resolver()
	var uses []*ast.QualifiedName
	var elsewhere []Referrer
	for _, doc := range m.workspaceDocuments() {
		root, scope, ok := m.documentRoot(doc)
		if !ok {
			continue
		}
		for _, ref := range referencesIn(r, doc, root, scope) {
			for part, reached := range ref.reached {
				if !symbols.SameElement(reached, sym) {
					continue
				}
				if doc == own && part == len(ref.reached)-1 {
					uses = append(uses, ref.ref.QN)
				} else if referrer, ok := m.referrer(doc, ref.ref, ref.ref.QN.Parts[part].Span.Offset); ok {
					elsewhere = append(elsewhere, referrer.referrer())
				} else {
					elsewhere = append(elsewhere, Referrer{Name: docLabel(doc), Document: doc})
				}
			}
		}
	}
	var usage *ast.Usage
	var typing *ast.Relationship
	typings := 0
	ast.Inspect(m.Root, func(n ast.Node) bool {
		u, ok := n.(*ast.Usage)
		if !ok {
			return true
		}
		for _, rel := range u.Relationships {
			qn, _ := rel.Target.(*ast.QualifiedName)
			if rel.Kind != ast.RelTyping || qn == nil {
				continue
			}
			for _, use := range uses {
				if use == qn {
					usage, typing = u, rel
					typings++
				}
			}
		}
		return true
	})
	if len(elsewhere) > 0 || len(uses) != 1 || typings != 1 {
		sortReferrers(elsewhere)
		names := referring(own, elsewhere)
		reason := fmt.Sprintf("is named in %d places", len(uses)+len(elsewhere))
		if len(uses)+len(elsewhere) == 0 {
			reason = "defines no usage"
		} else if len(uses)+len(elsewhere) == 1 {
			reason = "is named by something other than the type of a usage"
		}
		return nil, nil, &Error{Failure: FailureIllegalKind, OperationIndex: i, Referring: names, Referrers: elsewhere,
			Message: op.Target + " " + reason + "; a definition is inlined into the one usage it defines"}
	}
	def := sym.Decl.(*ast.Definition)
	switch reason := plainUsage(usage); {
	case reason != "":
		return nil, nil, notRefactored(i, op, "defines a usage that "+reason)
	case usage.Keyword != def.Keyword:
		return nil, nil, notRefactored(i, op, fmt.Sprintf("is a %s def and defines a %s, which its body may not suit", def.Keyword, usage.Keyword))
	case usage.HasBody:
		return nil, nil, notRefactored(i, op, "defines a usage with a body of its own")
	case typing.Conjugated:
		return nil, nil, notRefactored(i, op, "defines a usage by its conjugate")
	}
	for _, rel := range usage.Relationships {
		if rel.Kind == ast.RelTyping && rel != typing {
			return nil, nil, notRefactored(i, op, "defines a usage that has other types as well")
		}
	}
	return usage, typing, nil
}

// typingClause widens the span of a usage's only type to the `:`, `typed by` or
// `defined by` it follows and the space before that, so removing it leaves no clause.
func (m Model) typingClause(target source.Span) source.Span {
	tokens := m.tokenData().tokens
	k := before(tokens, sort.Search(len(tokens), func(k int) bool { return tokens[k].Span.Offset >= target.Offset }))
	if k >= 0 && tokens[k].Kind == lexer.Keyword && tokens[k].KeywordID == "by" {
		k = before(tokens, k)
	}
	if k = before(tokens, k); k < 0 {
		return target
	}
	start := tokens[k].Span.End()
	return source.Span{Offset: start, Len: target.End() - start}
}

// ownLines widens the span of a declaration to the whole lines it has to itself,
// or to the blanks after it; the comments above it are left where they are.
func (m Model) ownLines(span source.Span) source.Span {
	content := m.Source.Bytes()
	start, end := span.Offset, span.End()
	for start > 0 && content[start-1] != '\n' {
		start--
	}
	for end < len(content) && content[end] != '\n' {
		end++
	}
	if !onlyWhitespace(content[start:span.Offset]) || !onlyWhitespace(content[span.End():end]) {
		// Sharing its line, it takes the blanks after it along.
		for end = span.End(); end < len(content) && (content[end] == ' ' || content[end] == '\t'); end++ {
		}
		return source.Span{Offset: span.Offset, Len: end - span.Offset}
	}
	if end < len(content) {
		end++
	}
	return source.Span{Offset: start, Len: end - start}
}
