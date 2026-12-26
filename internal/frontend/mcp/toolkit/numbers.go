package toolkit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IntegralArguments is a tool call's arguments with each whole number that schema types an integer
// written as that integer (6.0 and 6e0 as 6). One past its 64-bit field is an error: the decoder lets some wrap.
func IntegralArguments(raw json.RawMessage, schema *jsonschema.Schema) (json.RawMessage, error) {
	if schema == nil {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return raw, nil
	}
	v, changed, err := integralNumbers(v, schema, schema.Defs, "")
	if err != nil || !changed {
		return raw, err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, nil
	}
	return out, nil
}

// integralNumbers rewrites in place the numbers of v that schema types an integer; a number
// under any other schema, a real's included, keeps the spelling it came in.
func integralNumbers(v any, schema *jsonschema.Schema, defs map[string]*jsonschema.Schema, path string) (any, bool, error) {
	// A reference is followed to its definition; a definition that is only a reference is not one.
	if name, ok := strings.CutPrefix(schemaRef(schema), "#/$defs/"); ok {
		if schema = defs[name]; schemaRef(schema) != "" {
			return v, false, nil
		}
	}
	if schema == nil {
		return v, false, nil
	}
	changed := false
	switch v := v.(type) {
	case json.Number:
		if schema.Type != "integer" && !slices.Contains(schema.Types, "integer") {
			return v, false, nil
		}
		n, ok := integerLiteral(v.String())
		if !ok {
			return v, false, nil
		}
		if err := inRange(n, schema, path); err != nil {
			return v, false, err
		}
		return json.Number(n), n != v.String(), nil
	case map[string]any:
		for k, e := range v {
			member := schema.Properties[k]
			if member == nil {
				member = schema.AdditionalProperties
			}
			c, ok, err := integralNumbers(e, member, defs, path+"/"+k)
			if err != nil {
				return v, false, err
			}
			if ok {
				v[k], changed = c, true
			}
		}
	case []any:
		for i, e := range v {
			c, ok, err := integralNumbers(e, schema.Items, defs, path+"/"+strconv.Itoa(i))
			if err != nil {
				return v, false, err
			}
			if ok {
				v[i], changed = c, true
			}
		}
	}
	return v, changed, nil
}

// inRange refuses the integer n when the 64-bit field schema describes cannot hold it:
// an unsigned one where the schema's minimum is zero or more, a signed one otherwise.
func inRange(n string, schema *jsonschema.Schema, path string) error {
	if schema.Minimum != nil && *schema.Minimum >= 0 {
		if _, err := strconv.ParseUint(n, 10, 64); err != nil && !strings.HasPrefix(n, "-") {
			return fmt.Errorf("%s: %s is out of range: an unsigned 64-bit integer is at most %d", path, n, uint64(math.MaxUint64))
		}
		return nil
	}
	if _, err := strconv.ParseInt(n, 10, 64); err != nil {
		return fmt.Errorf("%s: %s is out of range: a 64-bit integer is from %d to %d", path, n, math.MinInt64, math.MaxInt64)
	}
	return nil
}

// schemaRef is the reference schema stands for, empty when it is a schema of its own or absent.
func schemaRef(schema *jsonschema.Schema) string {
	if schema == nil {
		return ""
	}
	return schema.Ref
}

// integerLiteral is the integer spelling of a whole JSON number, whatever its size: the number
// itself when it is written as an integer, its digits when it has a fraction or exponent.
func integerLiteral(lit string) (string, bool) {
	if !strings.ContainsAny(lit, ".eE") {
		return lit, true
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

// AddTool registers a typed tool whose input reads its numbers from the arguments as the call
// carries them: the SDK's validated copy spells a whole real as an integer, so -0.0 arrives as 0.
func AddTool[In, Out any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	mcp.AddTool(s, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		raw, err := lastMembers(req.Params.Arguments)
		if err != nil {
			return nil, zero, fmt.Errorf("reading arguments: %w", err)
		}
		// Decoding over the validated input keeps the schema defaults of members the call left out.
		if raw != nil {
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, zero, fmt.Errorf("reading arguments: %w", err)
			}
		}
		return h(ctx, req, in)
	})
}

// lastMembers is raw with a member an object repeats written once, as its last occurrence and as
// the SDK validated it, each number as written; nil for no arguments. A decoder would merge the repeats.
func lastMembers(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
