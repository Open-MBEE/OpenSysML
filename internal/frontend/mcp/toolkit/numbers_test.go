package toolkit

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// integers types what the cases below send: integers at every depth beside a real and an untyped value.
var integers = &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{
	"limit":    {Type: "integer"},
	"line":     {Type: "integer"},
	"column":   {Type: "integer"},
	"seed":     {Types: []string{"null", "integer"}},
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
		// One past every integer type is spelled out, for the decoder to refuse as out of range.
		{`{"limit":18446744073709551616.0}`, `{"limit":18446744073709551616}`},
		{`{"limit":-9223372036854775809.0}`, `{"limit":-9223372036854775809}`},
		{`{"limit":1e30}`, `{"limit":1000000000000000000000000000000}`},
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
		if got := string(IntegralArguments(json.RawMessage(c.in), integers)); got != c.want {
			t.Errorf("IntegralArguments(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}
