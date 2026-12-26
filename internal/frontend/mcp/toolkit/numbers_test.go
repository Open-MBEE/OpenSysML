package toolkit

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// integers types what the cases below send: integers at every depth beside a real and an untyped value.
var integers = &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{
	"limit":    {Type: "integer"},
	"line":     {Type: "integer"},
	"column":   {Type: "integer"},
	"seed":     {Types: []string{"null", "integer"}, Minimum: new(float64)},
	"name":     {Type: "string"},
	"ratio":    {Type: "number"},
	"position": {Type: "object", Properties: map[string]*jsonschema.Schema{"line": {Type: "integer"}}},
	"ranges":   {Type: "array", Items: &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Type: "integer"}}},
	"counts":   {Type: "object", AdditionalProperties: &jsonschema.Schema{Type: "integer"}},
	"inputs":   {Type: "object", AdditionalProperties: &jsonschema.Schema{Type: "object"}},
	"steps":    {Ref: "#/$defs/steps"},
}, Defs: map[string]*jsonschema.Schema{
	"steps": {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/step"}},
	"step":  {Type: "object", Properties: map[string]*jsonschema.Schema{"line": {Type: "integer"}, "ratio": {Type: "number"}, "body": {Ref: "#/$defs/steps"}}},
}}

func TestIntegralArgumentsRewritesWholeNumbersOnly(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"line":6.0,"column":24.0}`, `{"column":24,"line":6}`},
		{`{"limit":1e0}`, `{"limit":1}`},
		{`{"limit":1E2}`, `{"limit":100}`},
		{`{"limit":1.5e+1}`, `{"limit":15}`},
		{`{"limit":120e-1}`, `{"limit":12}`},
		{`{"limit":0.0}`, `{"limit":0}`},
		{`{"limit":0e99}`, `{"limit":0}`},
		{`{"limit":-3.00}`, `{"limit":-3}`},
		{`{"limit":-0.0}`, `{"limit":0}`},
		{`{"ranges":[[1.0,2e0],[3.5]],"position":{"line":4.0,"name":"3.0"},"counts":{"a":7.0}}`, `{"counts":{"a":7},"position":{"line":4,"name":"3.0"},"ranges":[[1,2],[3.5]]}`},
		{`{"limit":-9223372036854775808.0}`, `{"limit":-9223372036854775808}`},
		{`{"limit":0.00000000000000000001e21}`, `{"limit":10}`},
		{`{"limit":0e9223372036854775807}`, `{"limit":0}`},
		// Past 2^53 a float64 skips integers, so the digits are kept exactly.
		{`{"seed":9007199254740993.0}`, `{"seed":9007199254740993}`},
		{`{"seed":9.007199254740993e15}`, `{"seed":9007199254740993}`},
		{`{"seed":-9007199254740993.0}`, `{"seed":-9007199254740993}`},
		{`{"seed":9223372036854775807.0}`, `{"seed":9223372036854775807}`},
		{`{"seed":9223372036854775808.0}`, `{"seed":9223372036854775808}`},
		{`{"seed":18446744073709551615.0}`, `{"seed":18446744073709551615}`},
		{`{"seed":1.8446744073709551615e19}`, `{"seed":18446744073709551615}`},
		{`{"seed":1e19}`, `{"seed":10000000000000000000}`},
		// Whole as the float64 the number parses to, whatever its digits say.
		{`{"limit":6.0000000000000001}`, `{"limit":6}`},
		{`{"limit":2.00000000000000001}`, `{"limit":2}`},
		{`{"limit":5.9999999999999999999}`, `{"limit":6}`},
		{`{"limit":1e-999999999}`, `{"limit":0}`},
		// Left exactly as written: not whole, past an int64, or nothing to rewrite.
		{`{"limit":6.5}`, `{"limit":6.5}`},
		{`{"limit":1e-1}`, `{"limit":1e-1}`},
		{`{"limit":6.000000000000001}`, `{"limit":6.000000000000001}`},
		{`{"limit":9223372036854775808.5}`, `{"limit":9223372036854775808.5}`},
		{`{"limit":9007199254740993.5}`, `{"limit":9007199254740993.5}`},
		{`{"limit":9007199254740992.0000000000000001}`, `{"limit":9007199254740992.0000000000000001}`},
		{`{"limit":1e999999999999999999999}`, `{"limit":1e999999999999999999999}`},
		{`{"limit":1e9223372036854775807}`, `{"limit":1e9223372036854775807}`},
		{`{"limit":10e9223372036854775807}`, `{"limit":10e9223372036854775807}`},
		{`{"steps":[{"line":1.0,"ratio":1.0,"body":[{"line":2e0}]}]}`, `{"steps":[{"body":[{"line":2}],"line":1,"ratio":1.0}]}`},
		// Only an integer's spelling is touched: a real and an untyped value keep theirs.
		{`{"ratio":-0.0,"limit":6}`, `{"ratio":-0.0,"limit":6}`},
		{`{"ratio":5.0,"limit":6.0}`, `{"limit":6,"ratio":5.0}`},
		{`{"inputs":{"x":{"realValue":-0.0}},"limit":6.0}`, `{"inputs":{"x":{"realValue":-0.0}},"limit":6}`},
		{`{"unknown":6.0,"limit":6.0}`, `{"limit":6,"unknown":6.0}`},
		{`{"limit":"6.0"}`, `{"limit":"6.0"}`},
		{`{ "limit" : 6 , "name" : "v1.0e" }`, `{ "limit" : 6 , "name" : "v1.0e" }`},
		{`{"limit":6.0`, `{"limit":6.0`},
		{`{"limit":6.0} {"limit":7.0}`, `{"limit":6.0} {"limit":7.0}`},
		{``, ``},
	} {
		got, err := IntegralArguments(json.RawMessage(c.in), integers)
		if err != nil || string(got) != c.want {
			t.Errorf("IntegralArguments(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}

// An integer past its 64-bit field is refused here, plain or not: the decoder behind lets some wrap.
func TestIntegralArgumentsRefusesIntegersOutOfRange(t *testing.T) {
	for _, in := range []string{
		`{"limit":9223372036854775808}`,
		`{"limit":9223372036854775808.0}`,
		`{"limit":-9223372036854775809.0}`,
		`{"limit":3e19}`,
		`{"limit":30000000000000000000}`,
		`{"limit":1e30}`,
		`{"seed":18446744073709551616}`,
		`{"seed":18446744073709551616.0}`,
		`{"seed":3e19}`,
		`{"seed":30000000000000000000}`,
		`{"seed":1e30}`,
		`{"ranges":[[1,3e19]]}`,
		`{"steps":[{"body":[{"line":3e19}]}]}`,
	} {
		if got, err := IntegralArguments(json.RawMessage(in), integers); err == nil {
			t.Errorf("IntegralArguments(%s) = %s, want an out-of-range error", in, got)
		}
	}
	// What the schema's own bounds refuse is left to them, and a real has no such range.
	for _, in := range []string{`{"seed":-1.0}`, `{"ratio":3e19,"unknown":3e19}`, `{"limit":-9223372036854775808,"seed":18446744073709551615}`} {
		if _, err := IntegralArguments(json.RawMessage(in), integers); err != nil {
			t.Errorf("IntegralArguments(%s): %v", in, err)
		}
	}
}

// A tool reads -0.0 as the negative zero the call wrote, in a real field and an untyped one,
// a member the call leaves out keeps its schema default, and of a repeated member only the last is read.
func TestAddToolReadsRealsAsWritten(t *testing.T) {
	type in struct {
		Ratio float64        `json:"ratio,omitempty"`
		Value map[string]any `json:"value,omitempty"`
		Count int64          `json:"count,omitempty"`
		Limit int64          `json:"limit,omitempty"`
		Steps []struct {
			Name string `json:"name"`
			Deep bool   `json:"deep,omitempty"`
		} `json:"steps,omitempty"`
	}
	schema, err := jsonschema.For[in](nil)
	if err != nil {
		t.Fatal(err)
	}
	schema.Properties["limit"].Default = json.RawMessage("7")
	ctx := context.Background()
	srv := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	AddTool(srv, &mcp.Tool{Name: "echo", InputSchema: schema}, func(_ context.Context, _ *mcp.CallToolRequest, a in) (*mcp.CallToolResult, any, error) {
		text := fmt.Sprintf("ratio=%g real=%v count=%d limit=%d", a.Ratio, a.Value["realValue"], a.Count, a.Limit)
		if a.Steps != nil {
			text += fmt.Sprintf(" steps=%v", a.Steps)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	for _, c := range []struct {
		args, want string
		refused    bool
	}{
		{args: `{"ratio":-0.0,"value":{"realValue":-0.0},"count":3}`, want: "ratio=-0 real=-0 count=3 limit=7"},
		{args: `{"ratio":-0e0,"value":{"realValue":-0},"limit":2}`, want: "ratio=-0 real=-0 count=0 limit=2"},
		{args: `{"ratio":4.0,"value":{"realValue":1e2}}`, want: "ratio=4 real=100 count=0 limit=7"},
		{args: `{"ratio":0.0,"value":{"realValue":0.0}}`, want: "ratio=0 real=0 count=0 limit=7"},
		{args: `null`, want: "ratio=0 real=<nil> count=0 limit=7"},
		{args: `{"steps":[{"name":"a","deep":true},{"name":"b"}],"steps":[{"name":"c"}]}`, want: "ratio=0 real=<nil> count=0 limit=7 steps=[{c false}]"},
		{args: `{"value":{"realValue":-0.0},"value":{"other":1},"ratio":1,"ratio":-0.0}`, want: "ratio=-0 real=<nil> count=0 limit=7"},
		{args: `{"Ratio":-0.0}`, refused: true},
		{args: `{"count":3.5}`, refused: true},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: json.RawMessage(c.args)})
		if err != nil {
			t.Fatalf("%s: %v", c.args, err)
		}
		got := res.Content[0].(*mcp.TextContent).Text
		if res.IsError != c.refused || (!c.refused && got != c.want) {
			t.Errorf("%s: refused=%v %q, want refused=%v %q", c.args, res.IsError, got, c.refused, c.want)
		}
	}
}
