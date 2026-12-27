package edit

import (
	"fmt"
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
		before      []diag.Diagnostic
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
		rr.before = errorsOnly(originalParse)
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
		rr.before = append(errorsOnly(rr.baseline(rr.editedParse)), rr.before...)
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
		if introduced := m.introducedBy(rr.before, after); len(introduced) > 0 {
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

// introduced returns the diagnostics of the edited notation that the original
// did not already have. Spans move when bytes are spliced, so a diagnostic is
// identified by what it says rather than by where it says it.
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

// respelling is a name a rename operation respells.
type respelling struct{ from, to string }

// renamesOf lists the names ops rename, each as a message quotes it; none when another kind
// of operation is among them, which may remove an error rather than respell it.
func renamesOf(ops []Operation) []respelling {
	var out []respelling
	for _, op := range ops {
		if op.Kind != OpRename {
			return nil
		}
		segments, ok := source.QualifiedNameSegments(op.Target)
		if !ok || len(segments) == 0 {
			continue
		}
		if from, to := segments[len(segments)-1], symbolName(op.NewName); from != to {
			out = append(out, respelling{from: from, to: to})
		}
	}
	return out
}

// introducedBy is introduced under the renames of the Apply call: an error of the
// original the edited model words with the new name is that error respelled, not a new one.
func (m Model) introducedBy(before, after []diag.Diagnostic) []diag.Diagnostic {
	added := introduced(before, after)
	if len(added) == 0 || len(m.renames) == 0 {
		return added
	}
	var respelled []diag.Diagnostic
	for _, d := range introduced(after, before) { // the original's errors the edit no longer words so
		for _, r := range m.renames {
			d.Message = respellName(d.Message, r)
		}
		respelled = append(respelled, d)
	}
	return introduced(respelled, added)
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
