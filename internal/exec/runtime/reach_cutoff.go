package runtime

import (
	"fmt"
	"strings"
)

// The codes of the warnings a cut traversal is reported under, one per reason.
const (
	CodeGraphObjectBound   = "graph-object-bound"
	CodeGraphDepthBound    = "graph-depth-bound"
	CodeGraphRecursiveType = "graph-recursive-type"
)

// maxCutoffReferences is how many references one cutoff note spells out; the
// rest are counted.
const maxCutoffReferences = 8

// CutoffNote is what a traversal says about the objects one reason left out.
type CutoffNote struct {
	Reason  CutoffReason
	Code    string
	Message string
}

// CutoffNotes are one note per reason for a traversal cut short under bounds,
// each naming its references (`wheels[2].hub -> #7`) and ending with hint's text.
func (r Reached) CutoffNotes(bounds TraversalBounds, hint func(CutoffReason) string) []CutoffNote {
	var out []CutoffNote
	for _, reason := range []CutoffReason{CutObjects, CutDepth, CutRecursiveType} {
		var refs []string
		count := 0
		for _, cut := range r.Cutoffs {
			if cut.Reason != reason {
				continue
			}
			count++
			if count > maxCutoffReferences {
				continue
			}
			ref := fmt.Sprintf("%s -> #%d", cut.Reach.Path(), cut.ID)
			if reason == CutRecursiveType && cut.Reach.Object != nil && cut.Reach.Object.Type != nil {
				ref += fmt.Sprintf(" (a %s within a %s)", cut.Reach.Object.Type.Name, cut.Reach.Object.Type.Name)
			}
			refs = append(refs, ref)
		}
		if count == 0 {
			continue
		}
		note := CutoffNote{Reason: reason}
		var what string
		switch reason {
		case CutObjects:
			note.Code, what = CodeGraphObjectBound, fmt.Sprintf("graph truncated at %d objects", bounds.Objects)
		case CutDepth:
			note.Code, what = CodeGraphDepthBound, fmt.Sprintf("graph cut at depth %d", bounds.Depth)
		default:
			note.Code, what = CodeGraphRecursiveType, "graph stops at a recursive type"
		}
		objects := "objects"
		if count == 1 {
			objects = "object"
		}
		note.Message = fmt.Sprintf("%s: %d %s not expanded: %s", what, count, objects, strings.Join(refs, ", "))
		if count > len(refs) {
			note.Message += fmt.Sprintf(", and %d more", count-len(refs))
		}
		if hint != nil {
			if h := hint(reason); h != "" {
				note.Message += "; " + h
			}
		}
		out = append(out, note)
	}
	return out
}
