package bir

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

var updateSchema = flag.Bool("update-behavior-ir-schema", false, "rewrite the published schema's structure, keeping its descriptions")

// schemaPath is the JSON Schema the reference publishes for the canonical form.
var schemaPath = birschema.SchemaPath()

const (
	schemaDialect = "https://json-schema.org/draft/2020-12/schema"
	schemaID      = birschema.SchemaID
)

// schemaEnums are the members whose value is one of a closed set this package names.
var schemaEnums = map[string][]any{
	"artifact.kind":    {KindAction, KindStateMachine},
	"unit.kind":        {KindAction, KindStateMachine},
	"vertexRef.kind":   {VertexState, VertexPseudostate, VertexTerminate},
	"connection.owner": {OwnerBehavior, OwnerObject},
	"trigger.kind":     {TriggerAccept, TriggerCall, TriggerChange, TriggerAfter, TriggerAt},
	"statement.kind": {
		StmtAssert, StmtAssign, StmtBlock, StmtDeclare, StmtDeclareUsage, StmtEffect,
		StmtIf, StmtLoop, StmtReturn, StmtSend, StmtUnsupported,
	},
}

// loweringEnums are the members whose closed set lowering names; its tests hold the
// published enumeration to that set, and this package only requires one.
var loweringEnums = []string{
	"expr.kind", "node.kind", "node.form", "objectFlow.kind",
	"feature.direction", "traits.direction", "statement.loop", "statement.effect", "statement.terminates",
}

// defName is the name a Go type's definition has in the schema.
func defName(t reflect.Type) string {
	runes := []rune(t.Name())
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// schemaBuilder derives the schema's structure from the types Encode writes.
type schemaBuilder struct {
	defs map[string]any
}

func (b *schemaBuilder) ref(t reflect.Type) map[string]any {
	name := defName(t)
	if _, ok := b.defs[name]; !ok {
		b.defs[name] = nil // reserved, so a record that contains itself ends
		b.defs[name] = b.define(t, name)
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

func (b *schemaBuilder) define(t reflect.Type, name string) map[string]any {
	if t.Kind() != reflect.Struct {
		return b.plain(t)
	}
	properties := map[string]any{}
	required := []any{}
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		member, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		prop := b.of(field.Type)
		if values, ok := schemaEnums[name+"."+member]; ok {
			prop["enum"] = values
		}
		if member == "version" {
			switch name {
			case "artifact":
				prop = map[string]any{"const": float64(Version)}
			case "model":
				prop = map[string]any{"const": float64(ModelVersion)}
			}
		}
		properties[member] = prop
		if options != "omitempty" {
			required = append(required, member)
		}
	}
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

// of is the schema of a value of type t where it stands as a member or an item.
func (b *schemaBuilder) of(t reflect.Type) map[string]any {
	if t.Kind() == reflect.Pointer {
		return b.of(t.Elem())
	}
	if t.Name() != "" && t.PkgPath() == reflect.TypeFor[Artifact]().PkgPath() {
		return b.ref(t)
	}
	return b.plain(t)
}

func (b *schemaBuilder) plain(t reflect.Type) map[string]any {
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64:
		return map[string]any{"type": "integer"}
	case reflect.Uint32:
		return map[string]any{"type": "integer", "minimum": float64(0), "maximum": float64(1<<32 - 1)}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": b.of(t.Elem())}
	case reflect.Array:
		return map[string]any{"type": "array", "items": b.of(t.Elem()), "minItems": float64(t.Len()), "maxItems": float64(t.Len())}
	}
	panic("the schema has no form for " + t.String())
}

// derivedSchema is the schema of the form Encode writes, without its prose.
func derivedSchema() map[string]any {
	b := &schemaBuilder{defs: map[string]any{}}
	root := b.ref(reflect.TypeFor[Artifact]())
	b.ref(reflect.TypeFor[Model]())
	return map[string]any{
		"$schema": schemaDialect,
		"$id":     schemaID,
		"$ref":    root["$ref"],
		"$defs":   b.defs,
	}
}

// withoutProse is v with every title and description removed. A member named
// description is kept: only a schema object's own annotation is prose.
func withoutProse(v any, properties bool) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, value := range v {
			if !properties && (key == "title" || key == "description") {
				continue
			}
			out[key] = withoutProse(value, !properties && (key == "properties" || key == "$defs"))
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = withoutProse(item, false)
		}
		return out
	}
	return v
}

// withProse is the derived structure carrying the prose the published schema states for
// the same definitions and members.
func withProse(derived, published any, properties bool) any {
	d, ok := derived.(map[string]any)
	p, _ := published.(map[string]any)
	if !ok {
		return derived
	}
	out := map[string]any{}
	for key, value := range d {
		out[key] = withProse(value, p[key], !properties && (key == "properties" || key == "$defs"))
	}
	if !properties {
		for _, key := range []string{"title", "description"} {
			if text, ok := p[key].(string); ok {
				out[key] = text
			}
		}
		if values, ok := p["enum"]; ok && d["enum"] == nil {
			out["enum"] = values
		}
	}
	return out
}

func readPublishedSchema(t *testing.T) (raw []byte, doc map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("the reference publishes no schema: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", schemaPath, err)
	}
	return raw, doc
}

// The published schema states exactly the members, types and closed sets of the form
// Encode writes: a member added to a record without a schema entry fails here.
func TestPublishedSchemaStatesTheForm(t *testing.T) {
	derived := derivedSchema()
	if *updateSchema {
		var published map[string]any
		if raw, err := os.ReadFile(schemaPath); err == nil {
			if err := json.Unmarshal(raw, &published); err != nil {
				t.Fatalf("%s: %v", schemaPath, err)
			}
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(withProse(derived, published, false)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(schemaPath, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, published := readPublishedSchema(t)
	want := derived["$defs"].(map[string]any)
	got, _ := withoutProse(published, false).(map[string]any)
	gotDefs, _ := got["$defs"].(map[string]any)
	names := map[string]bool{}
	for name := range want {
		names[name] = true
	}
	for name := range gotDefs {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, member := range loweringEnums {
		def, name, _ := strings.Cut(member, ".")
		properties, _ := gotDefs[def].(map[string]any)["properties"].(map[string]any)
		prop, _ := properties[name].(map[string]any)
		if _, ok := prop["enum"]; !ok {
			t.Errorf("$defs.%s.%s enumerates no values", def, name)
		}
		delete(prop, "enum")
	}
	for _, name := range sorted {
		if !reflect.DeepEqual(want[name], gotDefs[name]) {
			w, _ := json.MarshalIndent(want[name], "", "  ")
			g, _ := json.MarshalIndent(gotDefs[name], "", "  ")
			t.Errorf("$defs.%s is not the form's (run with -update-behavior-ir-schema):\npublished %s\nthe form  %s", name, g, w)
		}
	}
	for _, key := range []string{"$schema", "$id", "$ref"} {
		if got[key] != derived[key] {
			t.Errorf("%s is %v, want %v", key, got[key], derived[key])
		}
	}
}

// Every definition and every member of the published schema says what it is.
func TestPublishedSchemaDescribesEveryMember(t *testing.T) {
	_, published := readPublishedSchema(t)
	for _, key := range []string{"title", "description"} {
		if text, _ := published[key].(string); text == "" {
			t.Errorf("the schema has no %s", key)
		}
	}
	defs, _ := published["$defs"].(map[string]any)
	for name, def := range defs {
		def, _ := def.(map[string]any)
		if text, _ := def["description"].(string); text == "" {
			t.Errorf("$defs.%s has no description", name)
		}
		properties, _ := def["properties"].(map[string]any)
		for member, prop := range properties {
			prop, _ := prop.(map[string]any)
			if text, _ := prop["description"].(string); text == "" {
				t.Errorf("$defs.%s.%s has no description", name, member)
			}
		}
	}
}

// The published schema admits what Encode writes and refuses what Decode refuses by shape.
func TestPublishedSchemaAdmitsTheForm(t *testing.T) {
	for _, art := range []*Artifact{sampleAction(), sampleMachine()} {
		form, err := Encode(art)
		if err != nil {
			t.Fatal(err)
		}
		if err := birschema.Validate(form); err != nil {
			t.Errorf("%s: %v", art.Kind, err)
		}
	}
	form, err := Encode(sampleAction())
	if err != nil {
		t.Fatal(err)
	}
	versionMember := fmt.Sprintf(`"version": %d`, Version)
	refused := map[string]string{
		"a later version":       strings.Replace(string(form), versionMember, fmt.Sprintf(`"version": %d`, Version+1), 1),
		"an unknown kind":       strings.Replace(string(form), `"kind": "action"`, `"kind": "calculation"`, 1),
		"a misspelled member":   strings.Replace(string(form), `"root"`, `"ROOT"`, 1),
		"a member not the form": strings.Replace(string(form), versionMember+",", versionMember+`, "extra": true,`, 1),
		"a missing table":       strings.Replace(string(form), `"scopes"`, `"scope"`, 1),
		"a negative reference":  strings.Replace(string(form), `"root": 1`, `"root": -1`, 1),
	}
	for name, text := range refused {
		if text == string(form) {
			t.Fatalf("%s: the form was not changed", name)
		}
		if err := birschema.Validate([]byte(text)); err == nil {
			t.Errorf("the schema admits %s", name)
		}
	}
}
