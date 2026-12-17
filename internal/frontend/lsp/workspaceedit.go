package lsp

import (
	"fmt"
	"math"
	"strings"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// documentChange is the versioned edit turning one document into its rewrite,
// computed from the content the rewrite was made of; no edits when the two are
// the same. A document read from disk has no client version, which the null
// version says.
func documentChange(edited model.DocumentEdit) (protocol.TextDocumentEdit, error) {
	change := protocol.TextDocumentEdit{
		TextDocument: protocol.OptionalVersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: nameToURI(edited.Name)},
		},
		Edits: editElements(textEdits(edited.Original, edited.Content)),
	}
	if !edited.Open {
		return change, nil
	}
	if edited.Version > math.MaxInt32 {
		return protocol.TextDocumentEdit{}, fmt.Errorf("%s: document version %d exceeds int32", edited.Name, edited.Version)
	}
	v := int32(edited.Version) // #nosec G115 -- bounds checked above; the client sent it as int32.
	change.TextDocument.Version = &v
	return change, nil
}

// textEdits returns the edits turning content into edited, one per run of
// changed lines, so an insertion into a body is one edit at the body's end and
// a rename is one edit per line it touched.
func textEdits(content, edited []byte) []protocol.TextEdit {
	oldLines, oldOffsets := cutLines(content)
	newLines, _ := cutLines(edited)
	table := newLineTable(content, oldOffsets)
	ids := map[string]int{}
	intern := func(lines []string) []int {
		out := make([]int, len(lines))
		for i, line := range lines {
			id, ok := ids[line]
			if !ok {
				id = len(ids)
				ids[line] = id
			}
			out[i] = id
		}
		return out
	}
	edits := []protocol.TextEdit{}
	for _, h := range model.DiffLines(intern(oldLines), intern(newLines)) {
		start, end := oldOffsets[h.OldStart], oldOffsets[h.OldEnd]
		text := strings.Join(newLines[h.NewStart:h.NewEnd], "")
		if h.OldEnd-h.OldStart == 1 && h.NewEnd-h.NewStart == 1 {
			from, to, replacement, _ := trimCommon(oldLines[h.OldStart], newLines[h.NewStart])
			start, end, text = start+from, start+to, replacement
		}
		edits = append(edits, protocol.TextEdit{
			Range:   protocol.Range{Start: table.position(start), End: table.position(end)},
			NewText: text,
		})
	}
	return edits
}

// editElements lists plain text edits as the elements a TextDocumentEdit holds.
func editElements(edits []protocol.TextEdit) []protocol.TextDocumentEditElement {
	out := make([]protocol.TextDocumentEditElement, len(edits))
	for i := range edits {
		out[i] = &edits[i]
	}
	return out
}
