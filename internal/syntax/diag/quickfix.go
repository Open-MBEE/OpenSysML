package diag

import "github.com/Open-MBEE/OpenSysML/internal/syntax/source"

// Edit replaces the text a span covers. A zero-length span is an insertion at
// its offset.
type Edit struct {
	Span    source.Span
	NewText string
	// OwnLine makes the edit a whole line inserted before Span.Offset, indented
	// like the line that offset sits on (see Render).
	OwnLine bool
}

// Fix is one unambiguous way to resolve a diagnostic, within the document that
// diagnostic belongs to. Preferred marks a fix an editor may apply unprompted.
type Fix struct {
	Title     string
	Edits     []Edit
	Preferred bool
}

// Insert returns an insertion of text at offset.
func Insert(offset int, text string) Edit {
	return Edit{Span: source.Span{Offset: offset}, NewText: text}
}

// Replace returns a replacement of the text span covers with text.
func Replace(span source.Span, text string) Edit {
	return Edit{Span: span, NewText: text}
}

// InsertLine returns an insertion of text as its own line before offset.
func InsertLine(offset int, text string) Edit {
	return Edit{Span: source.Span{Offset: offset}, NewText: text, OwnLine: true}
}

// Render resolves an edit against its document, returning the span to replace, cut back
// to the document, and the replacement, which an own-line edit ends in its line ending.
func (e Edit) Render(content []byte) (source.Span, string) {
	newline := ""
	if e.OwnLine {
		newline = source.DominantNewline(content)
	}
	return e.render(content, newline)
}

// RenderIn resolves an edit against a source file, reusing its cached line ending.
func (e Edit) RenderIn(sf *source.SourceFile) (source.Span, string) {
	newline := ""
	if e.OwnLine {
		newline = sf.Newline()
	}
	return e.render(sf.Bytes(), newline)
}

func (e Edit) render(content []byte, newline string) (source.Span, string) {
	span := within(e.Span, len(content))
	if !e.OwnLine {
		return span, e.NewText
	}
	return span, e.NewText + newline + indentAt(content, span.Offset)
}

// within is span cut back to a document of size bytes.
func within(span source.Span, size int) source.Span {
	span.Offset = min(max(span.Offset, 0), size)
	span.Len = min(max(span.Len, 0), size-span.Offset)
	return span
}

// indentAt returns the leading whitespace of the line offset sits on.
func indentAt(content []byte, offset int) string {
	if offset < 0 || offset > len(content) {
		return ""
	}
	start := offset
	for start > 0 && content[start-1] != '\n' && content[start-1] != '\r' {
		start--
	}
	end := start
	for end < len(content) && (content[end] == ' ' || content[end] == '\t') {
		end++
	}
	if end > offset {
		end = offset
	}
	return string(content[start:end])
}
