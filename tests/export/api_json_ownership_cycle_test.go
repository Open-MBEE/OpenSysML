package export_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// An element form whose memberships make two elements each other's owner is refused by name:
// placing members under a named `if` walks each element's owners, which a cycle never ends.
func TestOwnershipCycleInInterchangeIsRefused(t *testing.T) {
	t.Parallel()
	model := "package P {\n    action def D {\n        attribute x : ScalarValues::Integer;\n        action q;\n" +
		"        action a if x > 1 { perform q; }\n        action m { action k; }\n    }\n}\n"
	document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON,
		convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	named := func(name string) map[string]any {
		for _, element := range elements {
			if element["declaredName"] == name {
				return element
			}
		}
		t.Fatalf("no element named %s", name)
		return nil
	}
	id := func(value any) string {
		reference, _ := value.(map[string]any)
		text, _ := reference["@id"].(string)
		return text
	}
	definition, outer, inner := named("D"), named("m"), named("k")
	var membership map[string]any
	for _, element := range elements {
		if element["@id"] == id(outer["owningMembership"]) {
			membership = element
		}
	}
	if membership == nil {
		t.Fatal("m has no owning membership")
	}
	// Move m, with the membership owning it, from D to k, the member m itself owns.
	moved := map[any]bool{membership["@id"]: true, outer["@id"]: true}
	for key, value := range definition {
		list, ok := value.([]any)
		if !ok {
			continue
		}
		kept := list[:0]
		for _, entry := range list {
			if !moved[any(id(entry))] {
				kept = append(kept, entry)
			}
		}
		definition[key] = kept
	}
	for _, element := range []map[string]any{membership, outer} {
		for key, value := range element {
			if id(value) == definition["@id"] {
				element[key] = map[string]any{"@id": inner["@id"]}
			}
		}
	}
	appendTo := func(key string, target any) {
		list, _ := inner[key].([]any)
		inner[key] = append(list, map[string]any{"@id": target})
	}
	for _, key := range []string{"ownedRelationship", "ownedMembership", "ownedFeatureMembership"} {
		appendTo(key, membership["@id"])
	}
	for _, key := range []string{"ownedMember", "ownedFeature", "ownedElement"} {
		appendTo(key, outer["@id"])
	}
	cyclic, err := json.Marshal(elements)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := convert.Convert("m.json", cyclic, convert.FormatAPIJSON, convert.FormatSysML)
		done <- err
	}()
	select {
	case err = <-done:
	case <-time.After(2 * time.Minute):
		t.Fatal("reading the cyclic document back did not end")
	}
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("expected an UnsupportedError, got %v", err)
	}
	for _, want := range []string{"form a cycle", outer["@id"].(string), inner["@id"].(string)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal should state %q: %v", want, err)
		}
	}
}
