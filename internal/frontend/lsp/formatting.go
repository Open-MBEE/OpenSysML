package lsp

import (
	"bytes"
	"context"
	"errors"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/editorconfig"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// formatSource is the formatter behind both formatting requests; tests swap it
// to exercise the error paths the real one only takes on a formatter bug.
var formatSource = format.Source

// editorConfigFor resolves a document's .editorconfig settings; tests replace it.
var editorConfigFor = editorconfig.For

// Formatting lays the whole document out as one edit per changed region, so
// the editor keeps its undo history, cursor and folds.
func (s *Server) Formatting(ctx context.Context, params *protocol.DocumentFormattingParams) ([]protocol.TextEdit, error) {
	return s.formattingEdits(params.TextDocument.URI, params.Options, allLines)
}

// RangeFormatting formats the whole document as Formatting does and returns only
// the edits on the requested lines, so nothing outside them moves.
func (s *Server) RangeFormatting(ctx context.Context, params *protocol.DocumentRangeFormattingParams) ([]protocol.TextEdit, error) {
	first, last := lineSpan(params.Range)
	return s.formattingEdits(params.TextDocument.URI, params.Options, lineWindow{int(first), int(last) + 1})
}

// lineWindow is the half-open range of document lines an edit may touch.
type lineWindow struct{ from, to int }

var allLines = lineWindow{0, math.MaxInt}

func (w lineWindow) has(line int) bool { return w.from <= line && line < w.to }

// formattingEdits returns the edits within w that turn the named document into
// its formatted form, or none when there is nothing to do. A document that does
// not parse is left alone: its brace structure is unreliable, and reformatting a
// file the author is midway through editing is worse than doing nothing.
func (s *Server) formattingEdits(docURI uri.URI, opts protocol.FormattingOptions, w lineWindow) ([]protocol.TextEdit, error) {
	name := uriToName(docURI)
	doc := s.ws.Document(name)
	if doc == nil || len(doc.ParseDiagnostics) > 0 {
		return nil, nil
	}
	s.mu.Lock()
	keep := s.keepLineBreaks
	s.mu.Unlock()
	fopts := formatOptions(opts, keep)
	if _, library := libraryURIName(docURI); !library && filepath.IsAbs(name) {
		// A project's .editorconfig is the project's decision, so it wins over
		// what this editor happens to be set to. One that cannot be read
		// configures nothing.
		if settings, err := editorConfigFor(name); err == nil {
			fopts = settings.Apply(fopts)
		}
	}
	if w != allLines {
		fopts.KeptLines = w.has
	}
	out, err := formatSource(name, doc.Content, fopts)
	if errors.Is(err, format.ErrNotIdempotent) {
		// The formatter declined to rewrite the file. That is its bug, not the
		// author's, so leave the document alone rather than raise it in the editor.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if bytes.Equal(out, doc.Content) {
		return nil, nil
	}
	return formatEdits(doc.Content, out, w), nil
}

// lineSpan returns the first and last line a range touches; a range ending at
// column 0 of a later line stops before that line.
func lineSpan(r protocol.Range) (first, last uint32) {
	first, last = r.Start.Line, r.End.Line
	if last > first && r.End.Character == 0 {
		last--
	}
	if last < first {
		last = first
	}
	return first, last
}

// formatOptions maps the client's editor settings onto the formatter's: statements
// laid out one per line as `-convert sysml` writes them, unless keepLineBreaks.
func formatOptions(opts protocol.FormattingOptions, keepLineBreaks bool) format.Options {
	out := format.Options{IndentWidth: int(opts.TabSize), UseTabs: !opts.InsertSpaces, BreakStatements: !keepLineBreaks}
	if out.IndentWidth <= 0 {
		out.IndentWidth = format.DefaultOptions.IndentWidth
	}
	return out
}

// formatEdits returns the ordered, non-overlapping edits on the lines of w that
// turn content into formatted. Lines are matched on their non-whitespace text,
// since that is all the formatter preserves; each changed line becomes one edit
// — the lines a statement layout splits it into included — and each run of
// dropped lines one deletion.
func formatEdits(content, formatted []byte, w lineWindow) []protocol.TextEdit {
	oldLines, oldOffsets := cutLines(content)
	newLines, _ := cutLines(formatted)
	newLines, aligned := regroupLines(oldLines, newLines)
	table := newLineTable(content, oldOffsets)
	w.from, w.to = max(w.from, 0), min(w.to, len(oldLines))

	var edits []protocol.TextEdit
	replace := func(start, end int, text string) {
		edits = append(edits, protocol.TextEdit{
			Range:   protocol.Range{Start: table.position(start), End: table.position(end)},
			NewText: text,
		})
	}
	// afterBareCR reports whether offset follows the bare CR of a line before the window,
	// which stays: a line feed written or left there would pair with it into one CRLF.
	afterBareCR := func(offset int) bool {
		return offset > 0 && offset == oldOffsets[w.from] && content[offset-1] == '\r'
	}
	// editLine rewrites old line i into new line j where their whitespace differs.
	editLine := func(i, j int) {
		if !w.has(i) {
			return
		}
		updated := newLines[j]
		if afterBareCR(oldOffsets[i]) && strings.HasPrefix(updated, "\n") {
			updated = "\r" + updated[1:]
		}
		if start, end, text, changed := trimCommon(oldLines[i], updated); changed {
			replace(oldOffsets[i]+start, oldOffsets[i]+end, text)
		}
	}
	pairLines := func(oldFrom, oldTo, newFrom int) {
		for i, j := oldFrom, newFrom; i < oldTo; i, j = i+1, j+1 {
			editLine(i, j)
		}
	}
	hunks := formatHunks(oldLines, newLines, aligned, len(content), len(formatted))
	oldNext, newNext := 0, 0
	for _, h := range hunks {
		surplus := (h.OldEnd - h.OldStart) - (h.NewEnd - h.NewStart)
		pairLines(oldNext, h.OldStart, newNext)
		oldNext, newNext = h.OldEnd, h.NewEnd
		if surplus <= 0 {
			// As many new lines as old or more: pair in order, insert the rest after the hunk.
			pairLines(h.OldStart, h.OldEnd, h.NewStart)
			if surplus < 0 && w.has(max(h.OldEnd-1, 0)) {
				replace(oldOffsets[h.OldEnd], oldOffsets[h.OldEnd], strings.Join(newLines[h.NewStart+h.OldEnd-h.OldStart:h.NewEnd], ""))
			}
			continue
		}
		// The hunk drops lines (the formatter only ever removes blank ones). Take
		// them from the end of the window's part first, so a selection never has
		// to change a line outside it, and pair the survivors with the new lines.
		from, to := max(h.OldStart, w.from), min(h.OldEnd, w.to)
		if from >= to {
			continue
		}
		dropFrom := max(to-surplus, from)
		outside := surplus - (to - dropFrom)
		j := h.NewStart
		for i := h.OldStart; i < h.OldEnd; i++ {
			if droppedLine(i, h, from, to, dropFrom, outside) {
				continue
			}
			editLine(i, j)
			j++
		}
		if afterBareCR(oldOffsets[dropFrom]) && bytes.HasPrefix(content[oldOffsets[to]:], []byte("\n")) {
			continue
		}
		replace(oldOffsets[dropFrom], oldOffsets[to], "")
	}
	return edits
}

// formatHunks is the hunks between the old and new lines, closed by an empty one after the last line.
func formatHunks(oldLines, newLines []string, aligned bool, oldSize, newSize int) []model.Hunk {
	var hunks []model.Hunk
	if aligned {
		hunks = blankRunHunks(oldLines, newLines)
	} else {
		hunks = searchHunks(oldLines, newLines, oldSize, newSize)
	}
	return append(hunks, model.Hunk{OldStart: len(oldLines), OldEnd: len(oldLines), NewStart: len(newLines), NewEnd: len(newLines)})
}

// droppedLine reports whether old line i of a hunk that drops lines is one dropped, where the window's part
// of the hunk is from..to, dropFrom is the first line dropped inside it and outside the count dropped beyond it.
func droppedLine(i int, h model.Hunk, from, to, dropFrom, outside int) bool {
	switch {
	case i >= to:
		return h.OldEnd-i <= outside
	case i < from:
		return i-h.OldStart < outside-(h.OldEnd-to)
	default:
		return i >= dropFrom
	}
}

// blankRunHunks diffs lines whose non-blank ones pair off in order, as regroupLines
// leaves them: only the blank runs between can differ in length. One pass over both.
func blankRunHunks(oldLines, newLines []string) []model.Hunk {
	var hunks []model.Hunk
	for i, j := 0, 0; i < len(oldLines) || j < len(newLines); i, j = i+1, j+1 {
		oldRun, newRun := i, j
		for i < len(oldLines) && blank(oldLines[i]) {
			i++
		}
		for j < len(newLines) && blank(newLines[j]) {
			j++
		}
		switch kept := j - newRun; {
		case i-oldRun > kept:
			// The whole run, so any selected line of it may be the one to go.
			hunks = append(hunks, model.Hunk{OldStart: oldRun, OldEnd: i, NewStart: newRun, NewEnd: j})
		case i-oldRun < kept:
			hunks = append(hunks, model.Hunk{OldStart: i, OldEnd: i, NewStart: newRun + i - oldRun, NewEnd: j})
		}
	}
	return hunks
}

// diffLines is the shortest-edit-script search, quadratic in the lines that differ;
// tests count its calls, since formatter output must never need it.
var diffLines = model.DiffLines

// searchHunks diffs lines that do not pair off, matching them on their text with
// whitespace removed; oldSize and newSize are the two texts' lengths.
func searchHunks(oldLines, newLines []string, oldSize, newSize int) []model.Hunk {
	keys := lineKeys{ids: make(map[string]int, len(oldLines))}
	oldIDs, newIDs := keys.of(oldLines, oldSize), keys.of(newLines, newSize)
	hunks := diffLines(oldIDs, newIDs)
	oldNext := 0
	for k := range hunks {
		h := &hunks[k]
		nextStart := len(oldLines)
		if k+1 < len(hunks) {
			nextStart = hunks[k+1].OldStart
		}
		surplus := (h.OldEnd - h.OldStart) - (h.NewEnd - h.NewStart)
		if surplus > 0 && uniform(oldIDs[h.OldStart:h.OldEnd], oldIDs[h.OldStart]) && uniform(newIDs[h.NewStart:h.NewEnd], oldIDs[h.OldStart]) {
			// Dropping from a run of like lines (blanks) has no natural place; widen
			// the hunk over the run so any selected line of it may be the one to go.
			id := oldIDs[h.OldStart]
			for h.OldStart > oldNext && oldIDs[h.OldStart-1] == id {
				h.OldStart, h.NewStart = h.OldStart-1, h.NewStart-1
			}
			for h.OldEnd < nextStart && oldIDs[h.OldEnd] == id {
				h.OldEnd, h.NewEnd = h.OldEnd+1, h.NewEnd+1
			}
		}
		oldNext = h.OldEnd
	}
	return hunks
}

// regroupLines joins the formatted lines that came from one original line, so
// a split line is one edit within it; false, and newLines as given, when they do not match up.
func regroupLines(oldLines, newLines []string) ([]string, bool) {
	out := make([]string, 0, len(oldLines))
	j := 0
	for _, old := range oldLines {
		i := skipSpace(old, 0)
		if i == len(old) {
			continue
		}
		for j < len(newLines) && blank(newLines[j]) {
			out = append(out, newLines[j])
			j++
		}
		from := j
		for i < len(old) {
			if j == len(newLines) {
				return newLines, false
			}
			if i = consumeText(old, i, newLines[j]); i < 0 {
				return newLines, false
			}
			j++
		}
		if j-from == 1 {
			out = append(out, newLines[from])
		} else {
			out = append(out, strings.Join(newLines[from:j], ""))
		}
	}
	for ; j < len(newLines); j++ {
		if !blank(newLines[j]) {
			return newLines, false
		}
		out = append(out, newLines[j])
	}
	return out, true
}

// consumeText matches line's non-whitespace bytes against old from i on,
// answering the index past them and any whitespace after, or -1 on a mismatch.
func consumeText(old string, i int, line string) int {
	for k := 0; k < len(line); k++ {
		if isSpace(line[k]) {
			continue
		}
		if i == len(old) || old[i] != line[k] {
			return -1
		}
		i = skipSpace(old, i+1)
	}
	return i
}

// skipSpace is the index of the first non-whitespace byte of s at or after i.
func skipSpace(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}

func blank(line string) bool {
	return skipSpace(line, 0) == len(line)
}

func isSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\f', '\v':
		return true
	}
	return false
}

// uniform reports whether every id is the given one.
func uniform(ids []int, id int) bool {
	for _, other := range ids {
		if other != id {
			return false
		}
	}
	return true
}

// cutLines splits text after each `\r\n`, `\r` or `\n`, keeping terminators so the lines
// concatenate back to text; offsets[i] is where lines[i] starts, offsets[len(lines)] is len(text).
func cutLines(text []byte) (lines []string, offsets []int) {
	s := string(text)
	offsets = append(offsets, 0)
	for start := 0; start < len(s); {
		end := strings.IndexAny(s[start:], "\r\n")
		if end < 0 {
			end = len(s)
		} else if end += start + 1; s[end-1] == '\r' && end < len(s) && s[end] == '\n' {
			end++
		}
		lines = append(lines, s[start:end])
		offsets = append(offsets, end)
		start = end
	}
	return lines, offsets
}

// lineKeys numbers lines by their text with whitespace removed: two lines get
// the same id exactly when they differ only in whitespace.
type lineKeys struct {
	ids map[string]int
}

// of returns the ids of lines, whose total length is size.
func (k *lineKeys) of(lines []string, size int) []int {
	// Strip every line into one buffer, then intern substrings of it.
	var stripped strings.Builder
	stripped.Grow(size)
	ends := make([]int, len(lines))
	for i, line := range lines {
		for j := 0; j < len(line); j++ {
			if !isSpace(line[j]) {
				stripped.WriteByte(line[j])
			}
		}
		ends[i] = stripped.Len()
	}
	all := stripped.String()
	out := make([]int, len(lines))
	start := 0
	for i, end := range ends {
		key := all[start:end]
		start = end
		id, ok := k.ids[key]
		if !ok {
			id = len(k.ids)
			k.ids[key] = id
		}
		out[i] = id
	}
	return out
}

// trimCommon strips the shared prefix and suffix and reports the byte range of
// old that remains and the text replacing it. The range never splits a rune or
// a CRLF: a position between its CR and LF is not addressable in the protocol.
func trimCommon(old, updated string) (start, end int, text string, changed bool) {
	if old == updated {
		return 0, 0, "", false
	}
	start = 0
	for start < len(old) && start < len(updated) && old[start] == updated[start] {
		start++
	}
	for start > 0 && (splits(old, start) || splits(updated, start)) {
		start--
	}
	end, newEnd := len(old), len(updated)
	for end > start && newEnd > start && old[end-1] == updated[newEnd-1] {
		end--
		newEnd--
	}
	for splits(old, end) || splits(updated, newEnd) {
		end++
		newEnd++
	}
	return start, end, updated[start:newEnd], true
}

// splits reports whether cutting s at i lands inside a rune or between a CR and its LF.
func splits(s string, i int) bool {
	if i <= 0 || i >= len(s) {
		return false
	}
	return !utf8.RuneStart(s[i]) || (s[i] == '\n' && s[i-1] == '\r')
}

// lineTable converts byte offsets to protocol positions in O(log lines) each.
type lineTable struct {
	content []byte
	starts  []int // byte offset of each line start
}

func newLineTable(content []byte, offsets []int) lineTable {
	starts := offsets
	if n := len(content); n > 0 && content[n-1] != '\n' && content[n-1] != '\r' {
		starts = offsets[:len(offsets)-1]
	}
	return lineTable{content: content, starts: starts}
}

// position converts a byte offset to a position exactly as offsetToPosition does.
func (t lineTable) position(offset int) protocol.Position {
	line := sort.SearchInts(t.starts, offset+1) - 1
	if line < 0 {
		line = 0
	}
	return protocol.Position{
		Line:      uint32Clamp(line),
		Character: uint32Clamp(utf16Len(t.content[t.starts[line]:offset])),
	}
}
