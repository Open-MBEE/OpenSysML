package edit

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// DrawioOperations turns a draw.io import's edits into operations: each annotation in the body of the view that drew
// its element (the imported one or one nested in it), or inline with inline set or where no qualified name reaches.
// An inline edit of what the view's body already states rewrites it there.
func DrawioOperations(imp *view.DrawioImport, inline bool) []Operation {
	ops := make([]Operation, 0, imp.Planned())
	for _, s := range imp.Structure {
		ops = append(ops, drawioStructureOperation(s))
	}
	sites := drawioInlineSites{in: map[string]string{}, of: map[string]string{}}
	for _, e := range imp.Edits {
		op, ok := drawioEditOperation(imp, e, sites.viewOf(imp, e, inline))
		if !ok {
			continue
		}
		op = op.DrawnWith(drawnIn(e.Copies, imp.View))
		op.Dragged, op.Drawn = e.Moved, true
		ops = append(ops, op)
	}
	return ops
}

// drawioInlineSites records the inline Layouts taken so far. A node a nested view draws again, or a member drawn under
// parts inheriting it, has one beside its declaration's and each specializing definition's: the first stated takes it.
type drawioInlineSites struct {
	in map[string]string // the view whose edit took the inline Layout of a node
	of map[string]string // the node that took the inline Layout of a member
}

// viewOf names the view whose body states the edit, or nothing where the edit is written inline.
func (s drawioInlineSites) viewOf(imp *view.DrawioImport, e view.DrawioEdit, inline bool) string {
	// A nested view reads the annotations of its own body, so that body is the one written.
	viewName := cmp.Or(e.View, imp.View)
	if !inline && e.FQN != "" {
		return viewName
	}
	member := cmp.Or(e.Declared, e.FQN)
	first, twice := s.in[e.FQN]
	node, taken := s.of[member]
	if e.Kind != view.DrawioEditLayout {
		return ""
	}
	if !twice {
		s.in[e.FQN] = viewName
	}
	if !taken {
		s.of[member] = e.FQN
	}
	if e.FQN == "" || (!twice || first == viewName) && (!e.Kept || !taken || node == e.FQN || e.Declared == "" || e.Specialized) {
		return ""
	}
	// The view that drew another states that.
	return viewName
}

// drawioEditOperation is the operation making one annotation edit of an import, stated in the body of viewName or,
// with none, inline; ok is false for a kind no operation writes.
func drawioEditOperation(imp *view.DrawioImport, e view.DrawioEdit, viewName string) (op Operation, ok bool) {
	// An inline edit of what the view states for itself rewrites the view's own, and names the view it was read from.
	placed := func(op Operation) Operation {
		if viewName != "" {
			return op
		}
		if e.FQN != "" {
			op = op.ReadFrom(cmp.Or(e.View, imp.View)).DeclaredAs(e.Declared)
		}
		return op.MovedIn(imp.View)
	}
	switch e.Kind {
	case view.DrawioEditLayout:
		return placed(drawioTargeted(e, SetLayout(e.FQN, viewName, e.Layout), SetLayoutAt(e.Origin.Span, viewName, e.Layout)).InLane(e.Within...)), true
	case view.DrawioEditRoute:
		return placed(drawioTargeted(e, SetRoute(e.FQN, viewName, e.Route), SetRouteAt(e.Origin.Span, viewName, e.Route))), true
	case view.DrawioEditStyle:
		return placed(drawioTargeted(e, SetStyle(e.FQN, viewName, e.Style), SetStyleAt(e.Origin.Span, viewName, e.Style))), true
	case view.DrawioEditCanvas:
		return SetCanvas(imp.View, e.Canvas), true
	case view.DrawioEditNote:
		return SetNoteAt(e.Origin.Span, e.Note).DeclaredIn(e.Origin.Doc), true
	case view.DrawioEditPicture:
		return SetPictureAt(e.Origin.Span, e.Picture).DeclaredIn(e.Origin.Doc), true
	case view.DrawioEditRename:
		// A rename rewrites the one declaration, whichever usage's node the file renamed.
		return Rename(cmp.Or(e.Declared, e.FQN), e.NewName).DeclaredIn(e.Origin.Doc), true
	}
	return Operation{}, false
}

// drawioStructureOperation is the operation making one structural edit of an authoring import.
func drawioStructureOperation(s view.DrawioStructure) Operation {
	switch s.Kind {
	case view.DrawioAddMember:
		// A declaration is written in the body of its owner, in whichever document declares it.
		return AddMember(s.Owner, s.MemberKind, s.Name).OwnedAnywhere()
	case view.DrawioAddConnection:
		if s.MemberKind == "transition" {
			return AddTransition(s.Owner, Transition{Name: s.Name, From: s.From, To: s.To}).OwnedAnywhere()
		}
		return AddConnection(s.Owner, s.MemberKind, s.From, s.To, s.Name).OwnedAnywhere()
	default:
		// Never a cascade: what still refers to the element refuses its deletion, which is reported.
		return Delete(s.Target, false).DeclaredIn(s.Origin.Doc)
	}
}

// drawnIn names the imported view on the copies no view nested in it drew.
func drawnIn(copies []view.DrawioCopy, imported string) []view.DrawioCopy {
	out := slices.Clone(copies)
	for i := range out {
		if out[i].View == "" {
			out[i].View = imported
		}
	}
	return out
}

// drawioTargeted is the operation naming the element when the import knows its
// qualified name, else the one declaring it where the rendering found it.
func drawioTargeted(e view.DrawioEdit, named, declared Operation) Operation {
	if e.FQN != "" {
		return named
	}
	return declared.DeclaredIn(e.Origin.Doc)
}

// ImportDrawio applies an import's edits through apply, the editor of the document the view is declared in. A rename
// or structural edit the editor refuses is reported in the notices and the rest applied again; see importDrawioRefusal.
func ImportDrawio[R any](imp *view.DrawioImport, inline bool, apply func([]Operation) (R, error)) (R, error) {
	for {
		var none R
		if imp.Planned() == 0 {
			return none, nil
		}
		result, err := apply(DrawioOperations(imp, inline))
		if err == nil {
			return result, nil
		}
		structural := len(imp.Structure)
		var refusal *Error
		if !errors.As(err, &refusal) || refusal.OperationIndex < 0 {
			// The editor names no operation: the model the edits leave is not valid. A structural edit that
			// alone leaves it so is refused like any other; else the failure is the caller's.
			if i, reason, found := drawioInvalidStructure(imp, inline, apply); found {
				imp.Refuse(i, reason)
				continue
			}
			return result, err
		}
		if i := refusal.OperationIndex; i >= 0 && i < structural {
			imp.Refuse(i, refusal.Message)
			continue
		}
		i := refusal.OperationIndex - structural
		if i >= 0 && i < len(imp.Edits) && imp.Edits[i].Kind == view.DrawioEditLayout {
			// The view does not draw what the file added, so it has nowhere to place it: it is added all the same.
			if kind, authored := drawioAuthoredCell(imp, imp.Edits[i].Cell); authored {
				// A line the view draws no node for stays the line the file drew.
				if kind == view.DrawioAddMember {
					imp.Notices = append(imp.Notices, fmt.Sprintf("%s is not placed: %s", imp.Edits[i].FQN, refusal.Message))
				}
				imp.Unplace(i)
				continue
			}
		}
		if i < 0 || i >= len(imp.Edits) || imp.Edits[i].Kind != view.DrawioEditRename {
			return result, importDrawioRefusal(refusal, structural)
		}
		e := imp.Edits[i]
		imp.Notices = append(imp.Notices, fmt.Sprintf("%s: not renamed to %q: %s", e.FQN, e.NewName, refusal.Message))
		imp.Edits = append(imp.Edits[:i:i], imp.Edits[i+1:]...)
	}
}

// drawioAuthoredCell reports whether an authoring import adds the element the cell draws, and as what.
func drawioAuthoredCell(imp *view.DrawioImport, cell string) (view.DrawioStructureKind, bool) {
	at := slices.IndexFunc(imp.Structure, func(s view.DrawioStructure) bool {
		return s.Kind != view.DrawioDelete && s.Cell == cell
	})
	if at < 0 {
		return 0, false
	}
	return imp.Structure[at].Kind, true
}

// drawioInvalidStructure finds the first structural edit the editor does not apply after the ones before it,
// and why: the one to refuse when the editor fails without naming an operation.
func drawioInvalidStructure[R any](imp *view.DrawioImport, inline bool, apply func([]Operation) (R, error)) (int, string, bool) {
	for n := 1; n <= len(imp.Structure); n++ {
		probe := &view.DrawioImport{View: imp.View, Authored: true, Structure: imp.Structure[:n]}
		_, err := apply(DrawioOperations(probe, inline))
		if err == nil {
			continue
		}
		var refusal *Error
		if errors.As(err, &refusal) {
			return n - 1, refusal.Message, true
		}
		return n - 1, err.Error(), true
	}
	return 0, "", false
}

// importDrawioRefusal is a refusal that is the caller's — neither a rename nor a structural edit —
// with its OperationIndex counted in the import's Edits, as it is for a layout-only import.
func importDrawioRefusal(refusal *Error, structural int) error {
	if structural == 0 || refusal.OperationIndex < structural {
		return refusal
	}
	refused := *refusal
	refused.OperationIndex -= structural
	return &refused
}
