package diag

import (
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Resolution is a diagnostic with the fix that resolves it unprompted.
type Resolution struct {
	Diagnostic Diagnostic
	Fix        Fix
}

// unprompted is the fix of d that needs no choosing: the one marked preferred,
// or the only one it has.
func unprompted(d Diagnostic) (Fix, bool) {
	var preferred []Fix
	for _, fix := range d.Fixes {
		if fix.Preferred {
			preferred = append(preferred, fix)
		}
	}
	switch {
	case len(preferred) == 1:
		return preferred[0], true
	case len(preferred) == 0 && len(d.Fixes) == 1:
		return d.Fixes[0], true
	}
	return Fix{}, false
}

// Resolutions chooses, for the diagnostics of the document content, the fixes that
// apply together: each diagnostic's unprompted fix, in the order of the diagnostics,
// less any whose edits touch text an earlier one rewrites. The fixes left out
// are found again by analyzing the fixed document.
func Resolutions(content []byte, diags []Diagnostic) []Resolution {
	ordered := append([]Diagnostic(nil), diags...)
	sort.SliceStable(ordered, func(a, b int) bool { return ordered[a].Span.Offset < ordered[b].Span.Offset })
	var out []Resolution
	var taken []source.Span
	for _, d := range ordered {
		fix, ok := unprompted(d)
		if !ok || len(fix.Edits) == 0 {
			continue
		}
		spans := make([]source.Span, len(fix.Edits))
		for i, edit := range fix.Edits {
			spans[i], _ = edit.Render(content)
		}
		if collides(spans, taken) {
			continue
		}
		taken = append(taken, spans...)
		out = append(out, Resolution{Diagnostic: d, Fix: fix})
	}
	return out
}

// collides reports whether any of spans overlaps one of taken or another of spans,
// or is an insertion where one starts or ends, which nothing orders.
func collides(spans, taken []source.Span) bool {
	for i, span := range spans {
		for _, other := range append(taken[:len(taken):len(taken)], spans[:i]...) {
			overlap := span.Offset < other.End() && other.Offset < span.End()
			touch := span.Offset <= other.End() && other.Offset <= span.End()
			if overlap || (touch && (span.Len == 0 || other.Len == 0)) {
				return true
			}
		}
	}
	return false
}

// Resolve applies the fixes of resolutions, as Resolutions chose them over content.
func Resolve(content []byte, resolutions []Resolution) []byte {
	type rendered struct {
		span source.Span
		text string
	}
	var edits []rendered
	for _, r := range resolutions {
		for _, edit := range r.Fix.Edits {
			span, text := edit.Render(content)
			edits = append(edits, rendered{span, text})
		}
	}
	sort.SliceStable(edits, func(a, b int) bool { return edits[a].span.Offset < edits[b].span.Offset })
	out := make([]byte, 0, len(content))
	at := 0
	for _, edit := range edits {
		out = append(out, content[at:edit.span.Offset]...)
		out = append(out, edit.text...)
		at = edit.span.End()
	}
	return append(out, content[at:]...)
}
