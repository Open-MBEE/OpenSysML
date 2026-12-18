package repl

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	sedit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const importDiagramUsage = "usage: %import-diagram <file> [view <name>] [inline] [structure] [dry-run]"

// DiagramImportOptions are how ImportDiagram reads its file: the page to take, whether placements are written
// on the elements, whether the file authors the model, and whether the model is left as it was.
type DiagramImportOptions struct {
	View      string
	Inline    bool
	Structure bool
	DryRun    bool
}

// ImportDiagram reads a draw.io file rendered from a view of the session and
// edited since, and writes what moved back into the session's model as one edit.
func (s *Session) ImportDiagram(path string, opts DiagramImportOptions) Verdict {
	defer s.enter()()
	return s.importDiagram(path, opts)
}

func (s *Session) doImportDiagram(tail string) ([]string, bool, error) {
	args := parseArgs(strings.TrimSpace(tail))
	if len(args) == 0 {
		return s.usage(importDiagramUsage), false, nil
	}
	var opts DiagramImportOptions
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "dry-run":
			opts.DryRun = true
		case "inline":
			opts.Inline = true
		case "structure":
			opts.Structure = true
		case "view":
			if i+1 >= len(args) {
				return []string{errPrefix + "view names the page's view", importDiagramUsage}, false, nil
			}
			opts.View = nameText(args[i+1])
			i++
		default:
			return []string{errPrefix + "unexpected " + args[i], importDiagramUsage}, false, nil
		}
	}
	return s.importDiagram(nameText(args[0]), opts).Lines, false, nil
}

// importDiagram plans the file's edits against the view's current rendering,
// as the CLI's -import-diagram does, and commits them to the snippets they rewrite.
func (s *Session) importDiagram(path string, opts DiagramImportOptions) Verdict {
	fail := func(err error) Verdict {
		return Verdict{Subject: path, Status: VerdictFails, Lines: []string{errPrefix + err.Error(), "  the model was left unchanged"}}
	}
	if err := s.guardFiles([]string{expandHome(path)}, false); err != nil {
		return fail(err)
	}
	data, err := view.LoadDrawio(expandHome(path))
	if err != nil {
		return fail(err)
	}
	readFile := view.ReadDrawio
	if opts.Structure {
		readFile = view.ReadDrawioAuthoring
	}
	file, err := readFile(data, opts.View)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", path, err))
	}
	rendering, err := s.viewRendering(file.View, "", 0)
	if err != nil {
		return fail(err)
	}
	renderer, err := s.viewRenderer()
	if err != nil {
		return fail(err)
	}
	read := rendering.ImportDrawio
	if opts.Structure {
		read = rendering.AuthorDrawio
	}
	imp, err := read(file, view.Options{Links: view.Links{Sites: renderer.Sites(s.sessionLocator(true))}})
	if err != nil {
		return fail(fmt.Errorf("%s: %w", path, err))
	}
	doc := s.importDocument()
	for _, e := range imp.Edits {
		if e.Origin.Located() {
			doc = e.Origin.Doc
			break
		}
	}
	result, err := sedit.ImportDrawio(imp, opts.Inline, func(ops []sedit.Operation) (*model.EditResult, error) {
		res, _, ok, applyErr := s.ws.ApplyEdit(doc, ops, nil)
		if applyErr == nil && !ok {
			applyErr = fmt.Errorf("%s is not a document of the session", doc)
		}
		return res, applyErr
	})
	left := diagramImportLeft(imp)
	if imp.Planned() == 0 {
		head := fmt.Sprintf("✓ %s: nothing differs from the rendering of %s; nothing to import", path, imp.View)
		return Verdict{Subject: path, Status: VerdictHolds, Lines: append([]string{head}, left...)}
	}
	if err != nil {
		var refusal *sedit.Error
		if errors.As(err, &refusal) {
			if i := refusal.OperationIndex; i >= 0 && i < len(imp.Edits) {
				return fail(fmt.Errorf("%s is not imported: %s", diagramEditTarget(imp.Edits[i]), refusal.Message))
			}
			return fail(errors.New("not imported: " + refusal.Message))
		}
		return fail(err)
	}
	edited, err := s.diagramSnippets(result.Documents)
	if err != nil {
		return fail(err)
	}
	head := fmt.Sprintf("✓ imported %s into %s from %s", countOf(imp.Planned(), "edit", "edits"), imp.View, path)
	if opts.DryRun {
		head = fmt.Sprintf("dry run: would import %s into %s from %s; the model is unchanged", countOf(imp.Planned(), "edit", "edits"), imp.View, path)
	} else if err := s.commitImport(edited); err != nil {
		return fail(err)
	}
	lines := []string{head}
	for _, e := range imp.Structure {
		lines = append(lines, "  "+e.String())
	}
	for _, e := range imp.Edits {
		if e.Kind == view.DrawioEditRename {
			lines = append(lines, fmt.Sprintf("  %s %s to %s", e.Kind, diagramEditTarget(e), e.NewName))
			continue
		}
		lines = append(lines, fmt.Sprintf("  %s about %s", e.Kind, diagramEditTarget(e)))
	}
	return Verdict{Subject: path, Status: VerdictHolds, Lines: append(lines, left...)}
}

// importDocument names the document a page-only import is applied through:
// the transcript, else the first loaded file of a session that typed nothing.
func (s *Session) importDocument() string {
	if _, typed := s.transcript(); typed {
		return docName
	}
	for _, sn := range s.snippets {
		if sn.origin != "" && !sn.open {
			return sn.origin
		}
	}
	return docName
}

// diagramEditTarget names what an edit is about: the page, the edge's ends, the element or its label.
func diagramEditTarget(e view.DrawioEdit) string {
	switch {
	case e.Kind == view.DrawioEditCanvas:
		return "the page"
	case e.Edge != nil:
		return e.Edge.String()
	case e.FQN != "":
		return e.FQN
	}
	return strings.ReplaceAll(e.Label, "\n", " ")
}

// diagramImportLeft lists what an import leaves alone and why.
func diagramImportLeft(imp *view.DrawioImport) []string {
	var lines []string
	for _, name := range imp.Unmatched {
		lines = append(lines, fmt.Sprintf("  %s is not in the rendering; its cell is not imported", name))
	}
	for _, cell := range imp.Unknown {
		lines = append(lines, fmt.Sprintf("  cell %s names no element; it is not imported", cell.ID))
	}
	for _, name := range imp.Deleted {
		lines = append(lines, fmt.Sprintf("  %s was deleted from the file; the element stays in the model", name))
	}
	for _, notice := range imp.Notices {
		lines = append(lines, "  "+notice)
	}
	return lines
}

// diagramSnippets carries each rewritten document into the snippets holding it
// and returns each edited snippet's new text.
func (s *Session) diagramSnippets(documents []model.DocumentEdit) (map[int]string, error) {
	out := map[int]string{}
	for _, d := range documents {
		if string(d.Original) == string(d.Content) {
			continue
		}
		if d.Name != docName {
			i, _ := s.importSnippet(d.Name, 0)
			if i < 0 {
				return nil, fmt.Errorf("%s is not a session document", d.Name)
			}
			out[i] = string(d.Content)
			continue
		}
		if err := s.transcriptSnippets(d, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// transcriptSnippets carries the transcript's rewrite into the snippets: they are joined by newlines,
// so each owns a span of the document, and every replacement the edit made falls inside one of them.
func (s *Session) transcriptSnippets(d model.DocumentEdit, out map[int]string) error {
	if typed, _ := s.transcript(); typed != string(d.Original) {
		return errors.New("the session changed while the diagram was imported")
	}
	texts, err := s.replaySnippets(d)
	if err != nil {
		return err
	}
	maps.Copy(out, texts)
	return nil
}

// replaySnippets applies a document's replacements, each operation's placed in the text that operation
// saw, and returns the texts of the snippets they change; one reaching outside a typed snippet is an error.
func (s *Session) replaySnippets(d model.DocumentEdit) (map[int]string, error) {
	outside := errors.New("the import changed the session outside the declarations it edits")
	text := string(d.Original)
	starts := make([]int, len(s.snippets)+1)
	for i, sn := range s.snippets {
		starts[i+1] = starts[i] + len(sn.src) + 1
	}
	edited, emptied := map[int]bool{}, map[int]bool{}
	for from := 0; from < len(d.Applied); {
		to := from + 1
		for to < len(d.Applied) && d.Applied[to].OperationIndex == d.Applied[from].OperationIndex {
			to++
		}
		group := slices.Clone(d.Applied[from:to])
		slices.SortStableFunc(group, func(a, b sedit.Applied) int { return a.Span.Offset - b.Span.Offset })
		for _, r := range slices.Backward(group) {
			if r.Span.Offset < 0 || r.Span.End() > len(text) || text[r.Span.Offset:r.Span.End()] != r.OldText {
				return nil, outside
			}
			i, _ := slices.BinarySearch(starts, r.Span.Offset+1)
			i--
			// A declaration removed with its line takes the newline after it, which
			// at the end of a submission is the one joining it to the next.
			joint := r.Span.End() == starts[i+1] && i+1 < len(s.snippets) && r.NewText == "" && strings.HasSuffix(r.OldText, "\n") &&
				(r.Span.Offset == starts[i] || text[r.Span.Offset-1] == '\n')
			if sn := s.snippets[i]; (r.Span.End() >= starts[i+1] && !joint) || sn.origin != "" || sn.open {
				return nil, outside
			}
			if joint && r.Span.Offset == starts[i] {
				emptied[i] = true
			}
			edited[i] = true
			text = text[:r.Span.Offset] + r.NewText + text[r.Span.End():]
			for j := i + 1; j < len(starts); j++ {
				starts[j] += len(r.NewText) - len(r.OldText)
			}
		}
		from = to
	}
	if text != string(d.Content) {
		return nil, outside
	}
	texts := map[int]string{}
	for i := range edited {
		if emptied[i] {
			texts[i] = ""
			continue
		}
		texts[i] = text[starts[i] : starts[i+1]-1]
	}
	return texts, nil
}
