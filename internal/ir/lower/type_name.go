package lower

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TypeName is the name a record names a type by, as written and unresolved: the
// zero TypeName is none written. Two names sharing Parts are one name of one record.
type TypeName struct {
	// Parts are the name's segments in order; nil where none was written.
	Parts []NamePart
	// Global reports a name rooted at the global namespace (`$::A`).
	Global bool
}

// NamePart is one segment of a written name.
type NamePart struct {
	// Text is the segment, quotes dropped.
	Text string
	// Chained reports a segment written after `.` rather than `::`.
	Chained bool
}

// typeNameOf is the name qn writes, the zero TypeName for nil.
func typeNameOf(qn *ast.QualifiedName) TypeName {
	if qn == nil {
		return TypeName{}
	}
	name := TypeName{Parts: make([]NamePart, len(qn.Parts)), Global: qn.Global}
	for i, part := range qn.Parts {
		name.Parts[i] = NamePart{Text: part.Text, Chained: part.Chained}
	}
	return name
}

// Reference is the name as a reference a resolver reads, of no document; nil for none written.
func (n TypeName) Reference() *ast.QualifiedName {
	if !n.Written() {
		return nil
	}
	qn := &ast.QualifiedName{Global: n.Global, Parts: make([]ast.NameSegment, len(n.Parts))}
	for i, part := range n.Parts {
		qn.Parts[i] = ast.NameSegment{Text: part.Text, Chained: part.Chained}
	}
	return qn
}

// Written reports whether the record was written with a type name at all.
func (n TypeName) Written() bool { return n.Parts != nil }

// Named reports a written name of at least one segment.
func (n TypeName) Named() bool { return len(n.Parts) > 0 }

// Text is the name's segments joined by `::` (`A::B`), "" for none.
func (n TypeName) Text() string { return n.join("::") }

// Qualified is Text with `$::` before a global name (`$::A::B`).
func (n TypeName) Qualified() string {
	if n.Named() && n.Global {
		return "$::" + n.Text()
	}
	return n.Text()
}

// Notation is the name as the notation spells it: `$::` before a global one, each
// segment quoted where it needs quoting, a chained one after `.`; "" for none written.
func (n TypeName) Notation() string {
	if !n.Written() {
		return ""
	}
	var sb strings.Builder
	if n.Global {
		sb.WriteString("$::")
	}
	for i, part := range n.Parts {
		switch {
		case i == 0:
		case part.Chained:
			sb.WriteString(".")
		default:
			sb.WriteString("::")
		}
		sb.WriteString(source.NameText(part.Text))
	}
	return sb.String()
}

// Last is the name's last segment, "" for none.
func (n TypeName) Last() string {
	if !n.Named() {
		return ""
	}
	return n.Parts[len(n.Parts)-1].Text
}

// Path is the name as a feature path (`A.B`), "" for none or one with an empty segment.
func (n TypeName) Path() string {
	for _, part := range n.Parts {
		if part.Text == "" {
			return ""
		}
	}
	return n.join(".")
}

func (n TypeName) join(separator string) string {
	parts := make([]string, len(n.Parts))
	for i, part := range n.Parts {
		parts[i] = part.Text
	}
	return strings.Join(parts, separator)
}
