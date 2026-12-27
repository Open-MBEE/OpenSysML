package export

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The writer lays an element out as json.Indent lays out its compact form: the
// file an export writes is the same byte for byte.
func TestIndentedElementMatchesIndentOfItsCompactForm(t *testing.T) {
	element := apiJSONObject{
		{key: "@type", value: "Feature"},
		{key: "@id", value: "0b1c"},
		{key: "name", value: "a<b> & \"c\"\\d\u00e9\n\u2028"},
		{key: "que\"ry", value: nil},
		{key: "isAbstract", value: false},
		{key: "count", value: 3},
		{key: "ratio", value: 1.5},
		{key: "owner", value: APIJSONReference{ID: "9f"}},
		{key: "escaped", value: APIJSONReference{ID: "a>b"}},
		{key: "none", value: []any{}},
		{key: "unset", value: []any(nil)},
		{key: "empty", value: apiJSONObject{}},
		{key: "member", value: []any{APIJSONReference{ID: "1"}, "two", []any{3, []any{}}, apiJSONObject{{key: "k", value: []any{true}}}}},
		{key: "names", value: []string{"x", "y"}},
		{key: "noNames", value: []string{}},
		{key: "map", value: map[string]any{"b": 1, "a": []int{1, 2}}},
		{key: "noMap", value: map[string]any{}},
		{key: "references", value: []APIJSONReference{{ID: "r"}}},
	}
	var compact, want, got bytes.Buffer
	if err := (apiJSONWriter{buf: &compact, enc: json.NewEncoder(&compact)}).object(element); err != nil {
		t.Fatal(err)
	}
	if err := json.Indent(&want, compact.Bytes(), "  ", "  "); err != nil {
		t.Fatal(err)
	}
	if err := (apiJSONWriter{buf: &got, enc: json.NewEncoder(&got)}).indented(element, 1); err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Fatalf("indented element differs from json.Indent of its compact form\ngot:\n%s\nwant:\n%s", got.String(), want.String())
	}
}

func TestIndentedElementRefusesAnUnresolvedNameReference(t *testing.T) {
	var out bytes.Buffer
	w := apiJSONWriter{buf: &out, enc: json.NewEncoder(&out)}
	if err := w.indented(apiJSONObject{{key: "type", value: []any{apiJSONNameReference{name: "T"}}}}, 1); err == nil {
		t.Fatal("an unresolved name reference was written")
	}
}
