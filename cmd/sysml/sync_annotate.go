//go:build !sysml_re && !sysml_nosync

package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// annotation is the model's original text with an about-form ElementId per minted id, analyzed and
// ready to write; elements no about clause can address are listed rather than annotated.
type annotation struct {
	path     string
	notation []byte
	clauses  []mintedClause
	// unnamed are the minted elements an about clause has no name for.
	unnamed []reposync.Change
	// unreached are those whose clause does not resolve to them.
	unreached []reposync.Change
}

// mintedClause is the annotation declaring one minted id. It names its type from the global
// namespace once the plain name, read in the body it is written in, proved not to reach the library's.
type mintedClause struct {
	change reposync.Change
	place  aboutPlace
	rooted bool
}

func (c mintedClause) text() string {
	about := identity.ElementIdAbout(c.place.path, c.change.MintedID)
	if c.rooted {
		return identity.Rooted(about)
	}
	return about
}

// aboutPlace is where an about clause reaches an element: path resolves to it
// in the body of within, or at the end of the file when within is empty.
type aboutPlace struct {
	path       string
	within     string // IRI
	withinPath string
}

// UnannotatableError is an apply that would mint ids the notation cannot keep: an about-form
// annotation has no name to address the elements by, or does not resolve to them.
type UnannotatableError struct {
	Unnamed   []reposync.Change
	Unreached []reposync.Change
}

func (e *UnannotatableError) Error() string {
	var ids, reasons []string
	for _, group := range []struct {
		changes []reposync.Change
		reason  string
	}{{e.Unnamed, "have no name"}, {e.Unreached, "are not what an annotation written against their name resolves to"}} {
		if len(group.changes) == 0 {
			continue
		}
		ids = ids[:0]
		for _, change := range group.changes {
			ids = append(ids, fmt.Sprintf("%s (%s)", change.ID, change.Metaclass))
		}
		reasons = append(reasons, fmt.Sprintf("because the elements %s: %s", group.reason, strings.Join(ids, ", ")))
	}
	return fmt.Sprintf("%d minted id(s) could not be written back %s; name them, declare their ids, or apply without -sync-mint-ids",
		len(e.Unnamed)+len(e.Unreached), strings.Join(reasons, "; "))
}

// prepareAnnotation builds the annotated notation and checks that it analyzes and declares each id,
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
	a := &annotation{path: path}
	for _, change := range minted {
		place, ok := aboutPlaceOf(local, change.Subject)
		if !ok {
			a.unnamed = append(a.unnamed, change)
			continue
		}
		a.clauses = append(a.clauses, mintedClause{change: change, place: place})
	}
	lines := source.NewLineIndex(data)
	bodies := bodiesOf(local, lines, data, a.clauses)
	for {
		edits := annotationEdits(data, bodies, a.clauses)
		moved := newShifts(edits)
		a.notation = diag.Resolve(data, []diag.Resolution{{Fix: diag.Fix{Edits: edits}}})
		graph, err := convert.SysMLToRDF(name, a.notation)
		if err != nil {
			return nil, fmt.Errorf("the annotated notation does not analyze: %w", err)
		}
		annotatedLines := source.NewLineIndex(a.notation)
		declared := declaredElements(graph)
		settled := true
		var kept []mintedClause
		for _, clause := range a.clauses {
			element, ok := declared[clause.change.MintedID]
			// Of two members of one name a clause names the first: the id is on the
			// element it was minted for only where that element's text now is.
			was := sourceSpan(local, lines, clause.change.Subject)
			switch {
			case ok && (was.Len == 0 || sourceSpan(graph, annotatedLines, element).Offset == moved.at(was.Offset)):
			case clause.place.within != "" && !clause.rooted:
				// A member visible in the body may hide the library package: name the type past it.
				clause.rooted, settled = true, false
			default:
				a.unreached = append(a.unreached, clause.change)
				settled = false
				continue
			}
			kept = append(kept, clause)
		}
		a.clauses = kept
		if settled {
			return a, nil
		}
	}
}

// declaredElements maps each id the graph's annotations declare onto its
// element's IRI, which in a model of several projects also names the project.
func declaredElements(graph *rdf.Graph) map[string]string {
	declared := map[string]string{}
	for _, subject := range graph.Subjects() {
		if id, ok := graph.Lexical(subject, rdf.SysML+"elementId"); ok && graph.BoolValue(subject, rdf.OpenSysML+"declaredId") {
			declared[id] = subject.Value
		}
	}
	return declared
}

// shifts is how far a set of edits moves the text behind each of them.
type shifts []shift

type shift struct{ offset, by int }

// newShifts sums the edits, which are rendered and do not overlap, in text order.
func newShifts(edits []diag.Edit) shifts {
	s := make(shifts, 0, len(edits))
	for _, edit := range edits {
		s = append(s, shift{edit.Span.Offset, len(edit.NewText) - edit.Span.Len})
	}
	slices.SortFunc(s, func(a, b shift) int { return cmp.Compare(a.offset, b.offset) })
	for i := 1; i < len(s); i++ {
		s[i].by += s[i-1].by
	}
	return s
}

// at is where the text at offset, which no edit covers, stands after the edits.
func (s shifts) at(offset int) int {
	behind := sort.Search(len(s), func(i int) bool { return s[i].offset > offset })
	if behind == 0 {
		return offset
	}
	return offset + s[behind-1].by
}

// bodiesOf spans the body of each owner the clauses are written in, by its IRI;
// an owner whose body the text does not show has none.
func bodiesOf(local *rdf.Graph, lines *source.LineIndex, data []byte, clauses []mintedClause) map[string]source.Span {
	bodies := map[string]source.Span{}
	seen := map[string]bool{"": true}
	for _, clause := range clauses {
		owner := clause.place.within
		if seen[owner] {
			continue
		}
		seen[owner] = true
		if body, ok := identity.BodyOf(data, sourceSpan(local, lines, owner)); ok {
			bodies[owner] = body
		}
	}
	return bodies
}

// annotationEdits writes each clause at its place in the model's text: at the head of the body it
// resolves in, or appended. A clause whose owner has no body is left out. The edits are rendered.
func annotationEdits(data []byte, bodies map[string]source.Span, clauses []mintedClause) []diag.Edit {
	var appended strings.Builder
	var order []source.Span
	inBody := map[source.Span][]string{}
	for _, clause := range clauses {
		if clause.place.within == "" {
			appended.WriteString(clause.text() + "\n")
			continue
		}
		body, ok := bodies[clause.place.within]
		if !ok {
			continue
		}
		if _, seen := inBody[body]; !seen {
			order = append(order, body)
		}
		inBody[body] = append(inBody[body], clause.text())
	}
	file := source.New("", data)
	var edits []diag.Edit
	for _, body := range order {
		for _, edit := range identity.InsertInBody(data, body, inBody[body]) {
			edits = append(edits, diag.Replace(edit.RenderIn(file)))
		}
	}
	if text := appended.String(); text != "" {
		if len(data) > 0 && data[len(data)-1] != '\n' {
			text = "\n" + text
		}
		edits = append(edits, diag.Insert(len(data), text))
	}
	return edits
}

// sourceSpan is the text a subject's declaration was read from, empty when the
// graph does not say.
func sourceSpan(g *rdf.Graph, lines *source.LineIndex, subject string) source.Span {
	at := func(line, col string) int {
		var pos source.Pos
		for property, value := range map[string]*int{line: &pos.Line, col: &pos.Col} {
			text, _ := g.Lexical(rdf.IRI(subject), rdf.OpenSysML+property)
			*value, _ = strconv.Atoi(text)
		}
		return lines.OffsetAt(pos)
	}
	start, end := at("sourceLine", "sourceColumn"), at("sourceEndLine", "sourceEndColumn")
	if start < 0 || end < start {
		return source.Span{}
	}
	return source.Span{Offset: start, Len: end - start}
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
	landed := slices.DeleteFunc(slices.Clone(a.clauses), func(clause mintedClause) bool { return !held[clause.change.MintedID] })
	if len(landed) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "declare the ids the repository now holds by hand so the next sync finds these elements again:")
	for _, clause := range landed {
		in := ""
		if clause.place.withinPath != "" {
			in = fmt.Sprintf(" (in the body of %s)", clause.place.withinPath)
		}
		fmt.Fprintf(os.Stderr, "  %s%s\n", clause.text(), in)
	}
}

// aboutPlaceOf names a subject by its ownership chain's declared or short names, false when a step has
// neither, from inside the owner of the innermost private or protected member, the only place it resolves.
func aboutPlaceOf(g *rdf.Graph, subject string) (aboutPlace, bool) {
	var segments []string
	var place aboutPlace
	hidden := -1 // segments below the innermost hidden member's owner
	seen := make(map[string]bool)
	for current := subject; current != "" && !seen[current]; {
		seen[current] = true
		term := rdf.IRI(current)
		name, ok := g.Lexical(term, rdf.SysML+"declaredName")
		if !ok {
			if name, ok = g.Lexical(term, rdf.SysML+"declaredShortName"); !ok {
				return aboutPlace{}, false
			}
		}
		segments = append(segments, source.NameText(name))
		owner, ok := g.Object(term, rdf.SysML+"owningNamespace")
		if !ok {
			break
		}
		if hidden < 0 && hiddenMember(g, term) {
			hidden, place.within = len(segments), owner.Value
		}
		current = owner.Value
	}
	path := func(segments []string) string {
		outward := slices.Clone(segments)
		slices.Reverse(outward)
		return strings.Join(outward, "::")
	}
	if hidden < 0 {
		hidden = len(segments)
	}
	place.path, place.withinPath = path(segments[:hidden]), path(segments[hidden:])
	return place, true
}

// hiddenMember reports whether the membership owning an element gives it a
// visibility its owner's qualified name does not reach it through.
func hiddenMember(g *rdf.Graph, element rdf.Term) bool {
	membership, ok := g.Object(element, rdf.SysML+"owningMembership")
	if !ok {
		return false
	}
	visibility, _ := g.Lexical(membership, rdf.SysML+"visibility")
	return visibility == "private" || visibility == "protected"
}
