package repl

import (
	"errors"
	"fmt"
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

// transcriptSnippets splits the transcript's rewrite along the snippets' lines:
// the snippets are joined by newlines, so each owns a run of the document's lines.
func (s *Session) transcriptSnippets(d model.DocumentEdit, out map[int]string) error {
	if typed, _ := s.transcript(); typed != string(d.Original) {
		return errors.New("the session changed while the diagram was imported")
	}
	oldLines, newLines := strings.Split(string(d.Original), "\n"), strings.Split(string(d.Content), "\n")
	ids := map[string]int{}
	intern := func(lines []string) []int {
		list := make([]int, len(lines))
		for i, line := range lines {
			id, ok := ids[line]
			if !ok {
				id = len(ids)
				ids[line] = id
			}
			list[i] = id
		}
		return list
	}
	hunks := s.snippetHunks(model.DiffLines(intern(oldLines), intern(newLines)), oldLines, newLines)
	first, h := 0, 0
	for i, sn := range s.snippets {
		end := first + strings.Count(sn.src, "\n") + 1
		last := i == len(s.snippets)-1
		var lines []string
		at := first
		for ; h < len(hunks) && (hunks[h].OldStart < end || last); h++ {
			hunk := hunks[h]
			if hunk.OldEnd > end || sn.origin != "" || sn.open {
				return errors.New("the import changed the session outside the declarations it edits")
			}
			lines = append(lines, oldLines[at:hunk.OldStart]...)
			lines = append(lines, newLines[hunk.NewStart:hunk.NewEnd]...)
			at = hunk.OldEnd
		}
		if at != first || lines != nil {
			out[i] = strings.Join(append(lines, oldLines[at:end]...), "\n")
		}
		first = end
	}
	return nil
}

// snippetHunks cuts a hunk at each snippet's end it runs over: a rename rewriting the last line of
// one snippet and the first of the next is one hunk, as is an edit to each of two one-line snippets.
func (s *Session) snippetHunks(hunks []model.Hunk, oldLines, newLines []string) []model.Hunk {
	var out []model.Hunk
	end, i := 0, 0
	for _, h := range hunks {
		for {
			for i < len(s.snippets) && end <= h.OldStart {
				end += strings.Count(s.snippets[i].src, "\n") + 1
				i++
			}
			if end <= h.OldStart || end >= h.OldEnd {
				break
			}
			cut, ok := h.NewStart+end-h.OldStart, h.OldEnd-h.OldStart == h.NewEnd-h.NewStart
			if !ok {
				cut, ok = snippetCut(h, end, oldLines, newLines)
			}
			if !ok {
				break
			}
			if head := (model.Hunk{OldStart: h.OldStart, OldEnd: end, NewStart: h.NewStart, NewEnd: cut}); !slices.Equal(
				oldLines[head.OldStart:head.OldEnd], newLines[head.NewStart:head.NewEnd]) {
				out = append(out, head)
			}
			h.OldStart, h.NewStart = end, cut
		}
		if !slices.Equal(oldLines[h.OldStart:h.OldEnd], newLines[h.NewStart:h.NewEnd]) {
			out = append(out, h)
		}
	}
	return out
}

// snippetCut finds the new line that old line end of a hunk becomes, when the line break before it
// survives the rewrite: the hunk's text is compared byte by byte, as its lines all differ.
func snippetCut(h model.Hunk, end int, oldLines, newLines []string) (int, bool) {
	before := strings.Join(oldLines[h.OldStart:h.OldEnd], "\n")
	after := strings.Join(newLines[h.NewStart:h.NewEnd], "\n")
	at := len(strings.Join(oldLines[h.OldStart:end], "\n"))
	ids := func(text string) []int {
		list := make([]int, len(text))
		for i := range len(text) {
			list[i] = int(text[i])
		}
		return list
	}
	moved := 0
	for _, b := range model.DiffLines(ids(before), ids(after)) {
		if b.OldStart > at {
			break
		}
		if b.OldEnd > at {
			return 0, false
		}
		moved += (b.NewEnd - b.NewStart) - (b.OldEnd - b.OldStart)
	}
	return h.NewStart + strings.Count(after[:at+moved], "\n") + 1, true
}
