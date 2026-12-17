package diag

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func span(offset, length int) source.Span { return source.Span{Offset: offset, Len: length} }

func TestResolutionsApplyTheUnpromptedFixesTogether(t *testing.T) {
	content := []byte("aa bb cc dd\n")
	diags := []Diagnostic{
		{Span: span(6, 2), Message: "cc", Fixes: []Fix{{Title: "upper", Edits: []Edit{Replace(span(6, 2), "CC")}}}},
		{Span: span(0, 2), Message: "aa", Fixes: []Fix{
			{Title: "drop", Edits: []Edit{Replace(span(0, 3), "")}},
			{Title: "upper", Edits: []Edit{Replace(span(0, 2), "AA"), Insert(11, "!")}, Preferred: true},
		}},
		{Span: span(3, 2), Message: "two ways", Fixes: []Fix{
			{Title: "one", Edits: []Edit{Replace(span(3, 2), "B1")}},
			{Title: "other", Edits: []Edit{Replace(span(3, 2), "B2")}},
		}},
		{Span: span(9, 2), Message: "no fix"},
	}
	chosen := Resolutions(content, diags)
	if len(chosen) != 2 || chosen[0].Diagnostic.Message != "aa" || chosen[0].Fix.Title != "upper" || chosen[1].Diagnostic.Message != "cc" {
		t.Fatalf("resolutions = %+v, want the preferred fix of aa, then the only fix of cc", chosen)
	}
	if got := string(Resolve(content, chosen)); got != "AA bb CC dd!\n" {
		t.Fatalf("resolved = %q", got)
	}
}

func TestResolutionsLeaveOutAFixTouchingAnEarlierOne(t *testing.T) {
	content := []byte("abcdef")
	fix := func(edits ...Edit) []Fix { return []Fix{{Edits: edits}} }
	diags := []Diagnostic{
		{Span: span(0, 1), Message: "first", Fixes: fix(Replace(span(0, 3), "X"))},
		{Span: span(1, 1), Message: "overlaps", Fixes: fix(Replace(span(2, 2), "Y"))},
		{Span: span(2, 1), Message: "inserts at its end", Fixes: fix(Insert(3, "Z"))},
		{Span: span(4, 1), Message: "apart", Fixes: fix(Replace(span(4, 1), "E"))},
		{Span: span(5, 1), Message: "collides with itself", Fixes: fix(Insert(6, "1"), Insert(6, "2"))},
	}
	chosen := Resolutions(content, diags)
	if len(chosen) != 2 || chosen[0].Diagnostic.Message != "first" || chosen[1].Diagnostic.Message != "apart" {
		t.Fatalf("resolutions = %+v, want first and apart", chosen)
	}
	if got := string(Resolve(content, chosen)); got != "XdEf" {
		t.Fatalf("resolved = %q", got)
	}
}

func TestResolveRendersOwnLineEdits(t *testing.T) {
	content := []byte("a {\n    b;\n}\n")
	chosen := Resolutions(content, []Diagnostic{{Span: span(8, 1), Fixes: []Fix{{Edits: []Edit{InsertLine(8, "c;")}}}}})
	if got := string(Resolve(content, chosen)); got != "a {\n    c;\n    b;\n}\n" {
		t.Fatalf("resolved = %q", got)
	}
}
