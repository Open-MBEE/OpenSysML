// Package birschema validates a canonical behavior IR form against the JSON Schema the
// reference publishes for it. It is for tests only and is linked into no command.
package birschema

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// SchemaID is the identifier the published schema states for itself.
const SchemaID = "https://open-mbee.github.io/OpenSysML/reference/behavior-ir.schema.json"

// SchemaPath is where the repository keeps the published schema.
func SchemaPath() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "docs", "reference", "behavior-ir.schema.json")
}

var compiled = sync.OnceValues(func() (*jsonschema.Schema, error) {
	raw, err := os.ReadFile(SchemaPath())
	if err != nil {
		return nil, fmt.Errorf("the reference publishes no schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("published schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(SchemaID, doc); err != nil {
		return nil, err
	}
	schema, err := c.Compile(SchemaID)
	if err != nil {
		return nil, fmt.Errorf("published schema: %w", err)
	}
	return schema, nil
})

// Validate reports why form is not a canonical form the published schema admits, or nil.
func Validate(form []byte) error {
	schema, err := compiled()
	if err != nil {
		return err
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(form))
	if err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	if err := schema.Validate(instance); err != nil {
		return fmt.Errorf("not a behavior IR form: %w", err)
	}
	return nil
}
