package source

import (
	"bytes"
	"slices"
	"sort"
)

// DominantNewline reports the line ending text written into content should use: CRLF only
// when content uses it more than bare LF, a bare CR only when it ends no line otherwise.
func DominantNewline(content []byte) string {
	crlf := bytes.Count(content, []byte("\r\n"))
	lf := bytes.Count(content, []byte("\n")) - crlf
	switch {
	case crlf > lf:
		return "\r\n"
	case lf == 0 && bytes.IndexByte(content, '\r') >= 0:
		return "\r"
	}
	return "\n"
}

// endsLine reports whether a line of content starts at offset i > 0: the byte before
// it closes a line terminator, `\r\n`, `\r` or `\n` (KerML 1.1 §8.2.2.1).
func endsLine(content []byte, i int) bool {
	switch content[i-1] {
	case '\n':
		return true
	case '\r':
		return i == len(content) || content[i] != '\n'
	}
	return false
}

// LineIndex maps byte offsets to 1-based line/column positions.
// lineStarts[i] is the byte offset where line (i+1) begins.
type LineIndex struct {
	content    []byte
	lineStarts []int
}

// NewLineIndex builds the index of content's line starts.
func NewLineIndex(content []byte) *LineIndex {
	starts := []int{0}
	for i := 1; i <= len(content); i++ {
		if endsLine(content, i) {
			starts = append(starts, i)
		}
	}
	return &LineIndex{content: content, lineStarts: starts}
}

// PosAt returns the 1-based line/col for a byte offset.
// Col counts bytes from the line start + 1.
func (li *LineIndex) PosAt(offset int) Pos {
	// binary search for the greatest lineStart <= offset
	lo, hi := 0, len(li.lineStarts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if li.lineStarts[mid] <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return Pos{Line: lo + 1, Col: offset - li.lineStarts[lo] + 1}
}

// OffsetAt returns the byte offset for a 1-based line/col, -1 for a line the
// content does not have or a column outside that line.
func (li *LineIndex) OffsetAt(p Pos) int {
	if li == nil || p.Line < 1 || p.Line > len(li.lineStarts) || p.Col < 1 {
		return -1
	}
	end := len(li.content)
	if p.Line < len(li.lineStarts) {
		end = li.lineStarts[p.Line] - 1
	}
	if p.Col-1 > end-li.lineStarts[p.Line-1] {
		return -1
	}
	return li.lineStarts[p.Line-1] + (p.Col - 1)
}

// Splice updates the index in place for an edit that replaced bytes [start, end) by
// inserted bytes; content is the text after it. Rebuild a shared index instead.
func (li *LineIndex) Splice(content []byte, start, end, inserted int) {
	// Whether a line starts at s is read off the bytes at s-1 and s, so the edit
	// settles the starts in [start, end] anew; the one at 0 is no terminator's.
	from := max(start, 1)
	first := sort.SearchInts(li.lineStarts, from)
	last := sort.SearchInts(li.lineStarts, end+1)
	var added []int
	for i := from; i <= start+inserted; i++ {
		if endsLine(content, i) {
			added = append(added, i)
		}
	}
	delta := inserted - (end - start)
	tail := li.lineStarts[last:]
	for i := range tail {
		tail[i] += delta
	}
	li.lineStarts = slices.Replace(li.lineStarts, first, last, added...)
	li.content = content
}
