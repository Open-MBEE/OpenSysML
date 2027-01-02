package edit

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/document"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// checkValue refuses a new value that is not one expression. Whether it names
// anything is answered by analyzing the edited model, where it has a scope.
func (m Model) checkValue(i int, op Operation) error {
	return m.checkExpression(i, "value", op.Target, op.Value)
}

func (m Model) checkExpression(i int, label, target, value string) error {
	text := strings.TrimSpace(value)
	sf := source.New("<value>", []byte(text))
	refuse := func(reason string, diags []diag.Diagnostic) error {
		return &Error{
			Failure:        FailureInvalidValue,
			OperationIndex: i,
			Diagnostics:    diags,
			Diagnosed:      sf,
			Message:        fmt.Sprintf("%s %q for %s %s", label, value, target, reason),
		}
	}
	if text == "" {
		return refuse("is empty", nil)
	}
	p := parser.New(sf)
	expr := p.ParseExpression()
	if len(p.Diagnostics) > 0 {
		return refuse("does not parse as an expression", parser.AsDiagnostics(p.Diagnostics, nil))
	}
	if expr == nil {
		return refuse("does not parse as an expression", nil)
	}
	if end := p.Offset(); end != len(text) {
		return refuse(fmt.Sprintf("is not one expression: %q is left over", text[end:]), nil)
	}
	return nil
}

// checkName refuses a new name that would not lex as the identifier it replaces.
func checkName(i int, name string) error {
	refuse := func(reason string) error {
		return &Error{
			Failure:        FailureInvalidName,
			OperationIndex: i,
			Message:        fmt.Sprintf("new name %q %s", name, reason),
		}
	}
	if problem := lexer.NameProblem(name); problem != "" {
		return refuse(problem)
	}
	return nil
}

func symbolName(name string) string {
	segments, ok := source.QualifiedNameSegments(name)
	if ok && len(segments) == 1 {
		return segments[0]
	}
	return name
}

// validate re-reads every rewritten document the way the original was read and
// refuses the edit if any carries errors its original did not: an edit never
// hands back a model that cannot be read again. The documents are judged
// together, each analyzed in an index holding the others as rewritten.
func (m Model) validate(edited rewrites) error {
	own := m.Source.Name()
	type reread struct {
		Model
		sf          *source.SourceFile
		root        *ast.RootNamespace
		editedParse []diag.Diagnostic
		before      []located
	}
	rereads := make([]*reread, 0, len(edited))
	for _, name := range edited.names(own) {
		doc, _ := m.inDocument(name)
		sf := source.NewWithKind(name, edited[name].content, doc.Source.Kind())
		p := parser.New(sf)
		rr := &reread{Model: doc, sf: sf, root: p.ParseFile(), editedParse: parser.AsDiagnostics(p.Diagnostics, p.Warnings)}
		originalParse := parser.AsDiagnostics(doc.ParseDiags, nil)
		if introduced := introduced(originalParse, errorsOnly(rr.editedParse)); len(introduced) > 0 {
			return invalidResult(own, sf, introduced, "does not parse")
		}
		rr.before = m.placedBefore(doc, errorsOnly(originalParse))
		rereads = append(rereads, rr)
	}
	if m.deferred != nil && len(m.deferred.pending)+len(m.deferred.anchored) > 0 {
		if err := m.deferred.settle(reparseModel(m, edited)); err != nil {
			return err
		}
	}
	if m.NewIndex == nil {
		return nil
	}
	if m.reindex == nil { // validated outside an Apply call
		m.reindex = newReindexer(m)
	}
	// The parse diagnostics are handed to the analysis, so a model that already
	// had syntax errors is not judged by tiers its own parse never reached, and
	// the notation passes escalate the parser's warnings as they do for every
	// other reader. The baselines are taken first: they and the edited notation
	// share one index, in which each is in turn the document under its name.
	for _, rr := range rereads {
		rr.reindex = m.reindex
		rr.before = append(m.placedBefore(rr.Model, errorsOnly(rr.baseline(rr.editedParse))), rr.before...)
	}
	var idx *symbols.Index
	rewritten := make(map[string]*source.SourceFile, len(rereads))
	for _, rr := range rereads {
		idx = m.reindex.analyzedIn(rr.sf, rr.root)
		rewritten[rr.sf.Name()] = rr.sf
	}
	text := source.TextOf(rewritten, m.Text)
	for _, rr := range rereads {
		after := errorsOnly(passes.AnalyzeWithSource(rr.sf.Name(), rr.sf.Kind(), rr.root, rr.editedParse, idx, m.Analysis, text))
		// An analysis its context stopped holds part of a report, which judges nothing.
		if err := m.Analysis.Cancelled(); err != nil {
			return err
		}
		if introduced := m.introducedBy(rr.before, m.placedAfter(idx, rr.sf.Name(), after)); len(introduced) > 0 {
			return invalidResult(own, rr.sf, introduced, "is not valid")
		}
	}
	return m.validateProseElsewhere(idx, rewritten, text)
}

// validateProseElsewhere refuses the edit when a prose body of a document it did not
// rewrite links what it removed or renamed: a link of another document names it too.
func (m Model) validateProseElsewhere(idx *symbols.Index, rewritten map[string]*source.SourceFile, text source.Lookup) error {
	if m.Text == nil { // no body of another document can be read
		return nil
	}
	for _, name := range m.workspaceDocuments() {
		doc, ok := m.inDocument(name)
		if rewritten[name] != nil || !ok || len(doc.ParseDiags) > 0 {
			continue
		}
		scope := idx.DocumentRoot(name)
		if scope == nil || !holdsMarkupBody(scope) {
			continue
		}
		root, ok := scope.Node().(*ast.RootNamespace)
		if !ok {
			continue
		}
		after := planErrors(passes.AnalyzeWithSource(name, doc.Source.Kind(), root, nil, idx, m.Analysis, text))
		if err := m.Analysis.Cancelled(); err != nil {
			return err
		}
		if introduced := introduced(planErrors(doc.SemDiags), after); len(introduced) > 0 {
			return invalidResult(m.Source.Name(), doc.Source, introduced, "is not valid")
		}
	}
	return nil
}

// holdsMarkupBody reports whether a document declares a textual representation in a
// markup language, the only bodies a document plan reads links from.
func holdsMarkupBody(scope *symbols.Scope) bool {
	for _, sym := range kit.Symbols(nil, scope) {
		if decl, ok := sym.Decl.(*ast.TextualRepresentation); ok {
			if _, markup := markup.For(source.StringValue(decl.Language)); markup {
				return true
			}
		}
	}
	return false
}

// planErrors keeps the errors the document plan reports.
func planErrors(diags []diag.Diagnostic) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range errorsOnly(diags) {
		if d.Source == document.PlanSource {
			out = append(out, d)
		}
	}
	return out
}

// invalidResult refuses the edit for the errors introduced into sf, named when
// it is not the edited document own.
func invalidResult(own string, sf *source.SourceFile, introduced []diag.Diagnostic, what string) error {
	where := ""
	if sf.Name() != own {
		where = " in " + sf.Name()
	}
	return &Error{
		Failure:        FailureResultInvalid,
		OperationIndex: -1,
		Diagnostics:    introduced,
		Diagnosed:      sf,
		Message:        "the edited model " + what + where + ": " + introduced[0].Message,
	}
}

// baseline is what the original was already wrong about, judged at the tiers the
// edited notation is judged at. A model that did not parse was never analyzed —
// the service analyzes a clean parse only — so its stored diagnostics say
// nothing about the tiers an edit that repairs the syntax reaches for the first
// time; the original is analyzed here instead, under the edited model's gate of
// errors and its own parse's warnings, so that both are compared at one tier.
func (m Model) baseline(gate []diag.Diagnostic) []diag.Diagnostic {
	if len(m.ParseDiags) == 0 {
		return m.SemDiags
	}
	p := parser.New(m.Source)
	root := p.ParseFile()
	idx := m.reindex.analyzedIn(m.Source, root)
	own := append(errorsOnly(gate), parser.AsDiagnostics(nil, p.Warnings)...)
	text := source.TextOf(map[string]*source.SourceFile{m.Source.Name(): m.Source}, m.Text)
	return passes.AnalyzeWithSource(m.Source.Name(), m.Source.Kind(), root, own, idx, m.Analysis, text)
}

// errorsOnly keeps the diagnostics that say the model is wrong.
func errorsOnly(diags []diag.Diagnostic) []diag.Diagnostic {
	out := make([]diag.Diagnostic, 0, len(diags))
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			out = append(out, d)
		}
	}
	return out
}

// introduced returns the diagnostics of the edited notation that the original did not
// already have, each identified by what it says: spans move when bytes are spliced.
func introduced(before, after []diag.Diagnostic) []diag.Diagnostic {
	counts := map[string]int{}
	for _, d := range before {
		counts[diagKey(d)]++
	}
	var out []diag.Diagnostic
	for _, d := range after {
		key := diagKey(d)
		if counts[key] > 0 {
			counts[key]--
			continue
		}
		out = append(out, d)
	}
	return out
}

// respelling is a name a rename operation respells, as a message quotes it, and the
// elements it respells the name in, as placed once the first since moves were made.
type respelling struct {
	from, to string
	in       [][]string
	since    int
}

// introducedBy is introduced under the renames of the Apply call: an error of the
// original the edited model words with the new name is that error respelled, not a new one.
func (m Model) introducedBy(before, after []located) []diag.Diagnostic {
	added := introducedAt(before, after)
	if renames := m.places.respellings(); len(added) > 0 && len(renames) > 0 {
		for _, l := range introducedAt(after, before) { // the original's errors the edit no longer words so
			if m.places.rewritten(l.place) {
				continue
			}
			// The renames that wrote in the element word it; failing that, in an edit of
			// renames alone, every rename does, for a message that names what the element
			// reaches without spelling it.
			written, named := l, l
			for _, r := range renames {
				named.Message = respellName(named.Message, r)
				if m.places.respelledIn(r, l.place) {
					written.Message = respellName(written.Message, r)
				}
			}
			if rest := introducedAt([]located{written}, added); len(rest) < len(added) {
				added = rest
				continue
			}
			if !m.places.mixed {
				added = introducedAt([]located{named}, added)
			}
		}
	}
	out := make([]diag.Diagnostic, len(added))
	for i, l := range added {
		out[i] = l.Diagnostic
	}
	return out
}

// respellName rewrites the whole-name occurrences of r.from in message.
func respellName(message string, r respelling) string {
	var b strings.Builder
	rest := message
	for {
		at := strings.Index(rest, r.from)
		if at < 0 {
			break
		}
		end := at + len(r.from)
		before, _ := utf8.DecodeLastRuneInString(rest[:at])
		after, _ := utf8.DecodeRuneInString(rest[end:])
		b.WriteString(rest[:at])
		if (at > 0 && nameRune(before)) || (end < len(rest) && nameRune(after)) {
			b.WriteString(r.from)
		} else {
			b.WriteString(r.to)
		}
		rest = rest[end:]
	}
	b.WriteString(rest)
	return b.String()
}

// nameRune reports whether c continues a basic name.
func nameRune(c rune) bool {
	return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c)
}

func diagKey(d diag.Diagnostic) string {
	return d.Source + "\x00" + d.Code + "\x00" + d.Message
}

// located is a diagnostic and the element it is reported in, outermost name first.
type located struct {
	diag.Diagnostic
	place string
}

// introducedAt is introduced over located diagnostics: one is the original's only in the same element.
func introducedAt(before, after []located) []located {
	key := func(l located) string { return diagKey(l.Diagnostic) + "\x00" + l.place }
	counts := map[string]int{}
	for _, l := range before {
		counts[key(l)]++
	}
	var out []located
	for _, l := range after {
		if k := key(l); counts[k] > 0 {
			counts[k]--
			continue
		}
		out = append(out, l)
	}
	return out
}

// rewritten is an element another operation than a rename or a move wrote in, as placed
// once the first since moves were made; within is set where it rewrote the element itself.
type rewritten struct {
	place  []string
	since  int
	within bool
}

// rehomed is an element an operation renames or moves, as its names before and after.
type rehomed struct{ from, to []string }

// relocations are the elements the operations of an Apply call rename or move, in order.
type relocations struct {
	moved   []rehomed
	renames []respelling
	written []rewritten
	kinds   []OpKind
	// unplaced is set where an operation relocates an element its names do not follow, and
	// mixed where one is not a rename: together an error is told by what it says alone.
	unplaced, mixed bool
}

// relocationsOf prepares to follow the elements ops rename or move.
func relocationsOf(ops []Operation) *relocations {
	out := &relocations{}
	for _, op := range ops {
		out.kinds = append(out.kinds, op.Kind)
		out.mixed = out.mixed || op.Kind != OpRename
		out.unplaced = out.unplaced || op.Kind == OpExtractDefinition || op.Kind == OpInlineDefinition
	}
	return out
}

// operation adds op, numbered i, to the operations followed.
func (r *relocations) operation(i int, op Operation) {
	for len(r.kinds) <= i {
		r.kinds = append(r.kinds, op.Kind)
	}
	r.mixed = r.mixed || op.Kind != OpRename
	r.unplaced = r.unplaced || op.Kind == OpExtractDefinition || op.Kind == OpInlineDefinition
}

// renamed records that sym, declared and quoted by name, is now named to in the elements in.
func (r *relocations) renamed(sym *symbols.Symbol, name, to string, in [][]string) {
	if r == nil {
		return
	}
	to = symbolName(to)
	r.renames = append(r.renames, respelling{from: name, to: to, in: in, since: len(r.moved)})
	from := symbols.NameChain(sym)
	r.moved = append(r.moved, rehomed{from: from, to: append(slices.Clone(from[:len(from)-1]), to)})
}

// rewrote records the elements the splices of an operation that is no rename or move write in.
func (r *relocations) rewrote(m Model, splices []splice) {
	if r == nil || m.Index == nil {
		return
	}
	for _, sp := range splices {
		if i := sp.opIndex; i < 0 || i >= len(r.kinds) || r.kinds[i] == OpRename || r.kinds[i] == OpMove {
			continue
		}
		doc := sp.document(m.Source.Name())
		in, ok := m.inDocument(doc)
		if !ok {
			continue // rewrite refuses the edit
		}
		place := placeOf(m.Index, doc, writtenAt(in.Source.Bytes(), sp.span))
		within := sp.span.Len > 0
		r.written = append(r.written, rewritten{place: place, since: len(r.moved), within: within})
	}
}

// since is place once the moves made after the first n are made.
func (r *relocations) since(n int, place []string) []string {
	for _, mv := range r.moved[n:] {
		place = mv.after(place)
	}
	return place
}

// writtenAt is the offset whose element a splice writes in: the first token the span
// replaces past the notes and comments before a declaration, or the one before an insertion.
func writtenAt(text []byte, span source.Span) int {
	if span.Len == 0 {
		return max(span.Offset-1, 0)
	}
	lx := lexer.New(source.New("<span>", text[span.Offset:min(span.End(), len(text))]))
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if !tok.IsTrivia() && tok.Kind != lexer.RegularComment {
			return span.Offset + tok.Span.Offset
		}
	}
	return span.Offset
}

// rewritten reports whether an operation that is no rename or move wrote in the element at
// place: the edit worded an error there itself.
func (r *relocations) rewritten(place string) bool {
	if !r.placed() {
		return false
	}
	for _, w := range r.written {
		at := strings.Join(r.since(w.since, w.place), "\x00")
		if place == at || (w.within && strings.HasPrefix(place, at+"\x00")) {
			return true
		}
	}
	return false
}

// respelledIn reports whether rename wrote its new name in the element at place.
func (r *relocations) respelledIn(rename respelling, place string) bool {
	if !r.placed() {
		return true
	}
	for _, in := range rename.in {
		if strings.Join(r.since(rename.since, in), "\x00") == place {
			return true
		}
	}
	return false
}

// rehomedTo records that sym is now declared in scope.
func (r *relocations) rehomedTo(sym *symbols.Symbol, scope *symbols.Scope) {
	if r == nil {
		return
	}
	if !sym.Named() || scope == nil {
		r.unplaced = true // its errors are placed in its owner, as its siblings' are
		return
	}
	r.moved = append(r.moved, rehomed{from: symbols.NameChain(sym), to: append(scopeNames(scope), sym.Name)})
}

// scopeNames names the declaration opening scope, outermost first.
func scopeNames(scope *symbols.Scope) []string {
	var names []string
	for ; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		if owner := scope.Owner(); owner.Named() {
			names = append(names, owner.Name)
		}
	}
	slices.Reverse(names)
	return names
}

// placed reports whether an error is identified by the element it is reported in.
func (r *relocations) placed() bool { return r != nil && !r.unplaced }

// respellings are the renames an original error may be reworded by: none where another
// operation may have removed it and the errors are not placed to tell.
func (r *relocations) respellings() []respelling {
	if r == nil || (r.mixed && r.unplaced) {
		return nil
	}
	return r.renames
}

// after is the place the operations leave the element at place.
func (r *relocations) after(place []string) []string {
	for _, mv := range r.moved {
		place = mv.after(place)
	}
	return place
}

// after is place once the element is rehomed: its own, or one inside it.
func (mv rehomed) after(place []string) []string {
	if len(place) >= len(mv.from) && slices.Equal(place[:len(mv.from)], mv.from) {
		return append(slices.Clone(mv.to), place[len(mv.from):]...)
	}
	return place
}

// placeOf names the innermost declaration of the document covering offset, outermost first.
func placeOf(idx *symbols.Index, document string, offset int) []string {
	scope := idx.DocumentRoot(document)
	if scope == nil {
		return nil
	}
	for next := childCovering(scope, offset); next != nil; next = childCovering(scope, offset) {
		scope = next
	}
	return scopeNames(scope)
}

// placedBefore locates the original's errors where the operations leave their elements.
func (m Model) placedBefore(doc Model, diags []diag.Diagnostic) []located {
	out := make([]located, len(diags))
	for i, d := range diags {
		out[i].Diagnostic = d
		if m.places.placed() && doc.Index != nil {
			place := m.places.after(placeOf(doc.Index, doc.Source.Name(), d.Span.Offset))
			out[i].place = strings.Join(place, "\x00")
		}
	}
	return out
}

// placedAfter locates the edited document's errors in the elements they are reported in.
func (m Model) placedAfter(idx *symbols.Index, document string, diags []diag.Diagnostic) []located {
	out := make([]located, len(diags))
	for i, d := range diags {
		out[i].Diagnostic = d
		if m.places.placed() {
			out[i].place = strings.Join(placeOf(idx, document, d.Span.Offset), "\x00")
		}
	}
	return out
}
