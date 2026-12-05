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
	// A node a nested view draws again, or a member drawn under parts inheriting it, has one inline Layout beside its
	// declaration's and each specializing definition's: the first stated takes it, the view that drew another states that.
	inlineIn, inlineOf := map[string]string{}, map[string]string{}
	for _, e := range imp.Edits {
		viewName := imp.View
		if e.View != "" {
			// A nested view reads the annotations of its own body, so that body is the one written.
			viewName = e.View
		}
		if inline || e.FQN == "" {
			member := cmp.Or(e.Declared, e.FQN)
			first, twice := inlineIn[e.FQN]
			node, taken := inlineOf[member]
			if e.Kind == view.DrawioEditLayout && !twice {
				inlineIn[e.FQN] = viewName
			}
			if e.Kind == view.DrawioEditLayout && !taken {
				inlineOf[member] = e.FQN
			}
			if e.Kind != view.DrawioEditLayout || e.FQN == "" || (!twice || first == viewName) && (!e.Kept || !taken || node == e.FQN || e.Declared == "" || e.Specialized) {
				viewName = ""
			}
		}
		// An inline edit of what the view states for itself rewrites the view's own.
		read := func(op Operation) Operation {
			if viewName != "" || e.FQN == "" {
				return op
			}
			if e.View != "" {
				return op.ReadFrom(e.View).DeclaredAs(e.Declared)
			}
			return op.ReadFrom(imp.View).DeclaredAs(e.Declared)
		}
		// An inline operation names the view it was read from, whose own statement it rewrites.
		readIn := func(op Operation) Operation {
			if viewName == "" {
				return op.MovedIn(imp.View)
			}
			return op
		}
		var op Operation
		switch e.Kind {
		case view.DrawioEditLayout:
			op = readIn(read(drawioTargeted(e, SetLayout(e.FQN, viewName, e.Layout), SetLayoutAt(e.Origin.Span, viewName, e.Layout)).InLane(e.Within...)))
		case view.DrawioEditRoute:
			op = readIn(read(drawioTargeted(e, SetRoute(e.FQN, viewName, e.Route), SetRouteAt(e.Origin.Span, viewName, e.Route))))
		case view.DrawioEditStyle:
			op = readIn(read(drawioTargeted(e, SetStyle(e.FQN, viewName, e.Style), SetStyleAt(e.Origin.Span, viewName, e.Style))))
		case view.DrawioEditCanvas:
			op = SetCanvas(imp.View, e.Canvas)
		case view.DrawioEditNote:
			op = SetNoteAt(e.Origin.Span, e.Note).DeclaredIn(e.Origin.Doc)
		case view.DrawioEditPicture:
			op = SetPictureAt(e.Origin.Span, e.Picture).DeclaredIn(e.Origin.Doc)
		case view.DrawioEditRename:
			// A rename rewrites the one declaration, whichever usage's node the file renamed.
			op = Rename(cmp.Or(e.Declared, e.FQN), e.NewName).DeclaredIn(e.Origin.Doc)
		default:
			continue
		}
		op = op.DrawnWith(drawnIn(e.Copies, imp.View))
		op.Dragged, op.Drawn = e.Moved, true
		ops = append(ops, op)
	}
	return ops
}

// drawioStructureOperation is the operation making one structural edit of an authoring import.
func drawioStructureOperation(s view.DrawioStructure) Operation {
	switch s.Kind {
	case view.DrawioAddMember:
		return AddMember(s.Owner, s.MemberKind, s.Name)
	case view.DrawioAddConnection:
		if s.MemberKind == "transition" {
			return AddTransition(s.Owner, Transition{Name: s.Name, From: s.From, To: s.To})
		}
		return AddConnection(s.Owner, s.MemberKind, s.From, s.To, s.Name)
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
		var refusal *Error
		if !errors.As(err, &refusal) {
			return result, err
		}
		structural := len(imp.Structure)
		if i := refusal.OperationIndex; i >= 0 && i < structural {
			imp.Notices = append(imp.Notices, fmt.Sprintf("not imported: %s: %s", imp.Structure[i], refusal.Message))
			imp.Structure = slices.Delete(imp.Structure, i, i+1)
			continue
		}
		i := refusal.OperationIndex - structural
		if i < 0 || i >= len(imp.Edits) || imp.Edits[i].Kind != view.DrawioEditRename {
			return result, importDrawioRefusal(refusal, structural)
		}
		e := imp.Edits[i]
		imp.Notices = append(imp.Notices, fmt.Sprintf("%s: not renamed to %q: %s", e.FQN, e.NewName, refusal.Message))
		imp.Edits = append(imp.Edits[:i:i], imp.Edits[i+1:]...)
	}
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
