package toolkit

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// IntegralArguments is a tool call's arguments with every whole number that schema types an integer and
// that is written with a fraction or exponent (6.0, 6e0) rewritten as the integer it is (6); raw otherwise.
func IntegralArguments(raw json.RawMessage, schema *jsonschema.Schema) json.RawMessage {
	if schema == nil || !bytes.ContainsAny(raw, ".eE") {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return raw
	}
	v, changed := integralNumbers(v, schema, schema.Defs)
	if !changed {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

// integralNumbers rewrites in place the numbers of v that schema types an integer; a number
// under any other schema, a real's included, keeps the spelling it came in.
func integralNumbers(v any, schema *jsonschema.Schema, defs map[string]*jsonschema.Schema) (any, bool) {
	// A reference is followed to its definition; a definition that is only a reference is not one.
	if name, ok := strings.CutPrefix(schemaRef(schema), "#/$defs/"); ok {
		if schema = defs[name]; schemaRef(schema) != "" {
			return v, false
		}
	}
	if schema == nil {
		return v, false
	}
	changed := false
	switch v := v.(type) {
	case json.Number:
		if schema.Type != "integer" && !slices.Contains(schema.Types, "integer") {
			return v, false
		}
		if n, ok := integerLiteral(v.String()); ok {
			return json.Number(n), true
		}
	case map[string]any:
		for k, e := range v {
			member := schema.Properties[k]
			if member == nil {
				member = schema.AdditionalProperties
			}
			if c, ok := integralNumbers(e, member, defs); ok {
				v[k], changed = c, true
			}
		}
	case []any:
		for i, e := range v {
			if c, ok := integralNumbers(e, schema.Items, defs); ok {
				v[i], changed = c, true
			}
		}
	}
	return v, changed
}

// schemaRef is the reference schema stands for, empty when it is a schema of its own or absent.
func schemaRef(schema *jsonschema.Schema) string {
	if schema == nil {
		return ""
	}
	return schema.Ref
}

// integerLiteral is the integer spelling of a whole JSON number written with a fraction or exponent.
// One past every integer type is spelled out too, so the decoder refuses it as out of range.
func integerLiteral(lit string) (string, bool) {
	if !strings.ContainsAny(lit, ".eE") {
		return "", false
	}
	// A number past a float64 is an error here, so it stays as written.
	f, err := strconv.ParseFloat(lit, 64)
	if err != nil || f != math.Trunc(f) {
		return "", false
	}
	if math.Abs(f) < 1<<53 {
		return strconv.FormatInt(int64(f), 10), true
	}
	// From here a float64 skips integers, so the digits decide and nothing is rounded.
	r, ok := new(big.Rat).SetString(lit)
	if !ok || !r.IsInt() {
		return "", false
	}
	return r.Num().String(), true
}
