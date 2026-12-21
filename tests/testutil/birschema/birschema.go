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

// compiled is the published schema compiled at its root, an artifact, and at a model.
var compiled = sync.OnceValues(func() (roots [2]*jsonschema.Schema, err error) {
	raw, err := os.ReadFile(SchemaPath())
	if err != nil {
		return roots, fmt.Errorf("the reference publishes no schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return roots, fmt.Errorf("published schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(SchemaID, doc); err != nil {
		return roots, err
	}
	for i, at := range [2]string{SchemaID, SchemaID + "#/$defs/model"} {
		if roots[i], err = c.Compile(at); err != nil {
			return roots, fmt.Errorf("published schema: %w", err)
		}
	}
	return roots, nil
})

// Validate reports why form is not an artifact's canonical form the published schema admits, or nil.
func Validate(form []byte) error {
	return validate(form, 0, "a behavior IR artifact")
}

// ValidateModel reports why form is not a model's canonical form the published schema admits, or nil.
func ValidateModel(form []byte) error {
	return validate(form, 1, "a behavior IR model")
}

func validate(form []byte, root int, what string) error {
	roots, err := compiled()
	if err != nil {
		return err
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(form))
	if err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	if err := roots[root].Validate(instance); err != nil {
		return fmt.Errorf("not %s: %w", what, err)
	}
	return nil
}
