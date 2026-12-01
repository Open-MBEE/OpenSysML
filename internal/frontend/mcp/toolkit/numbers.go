package toolkit

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// IntegralArguments is a tool call's arguments with every whole number written with a fraction or
// exponent (6.0, 6e0) rewritten as the integer it is (6); raw itself when there is none or it is not JSON.
func IntegralArguments(raw json.RawMessage) json.RawMessage {
	if !bytes.ContainsAny(raw, ".eE") {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return raw
	}
	v, changed := integralNumbers(v)
	if !changed {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

// integralNumbers is v with its whole numbers in integer form, and whether any changed.
func integralNumbers(v any) (any, bool) {
	changed := false
	switch v := v.(type) {
	case json.Number:
		if n, ok := integerLiteral(v.String()); ok {
			return json.Number(n), true
		}
	case map[string]any:
		for k, e := range v {
			if c, ok := integralNumbers(e); ok {
				v[k], changed = c, true
			}
		}
	case []any:
		for i, e := range v {
			if c, ok := integralNumbers(e); ok {
				v[i], changed = c, true
			}
		}
	}
	return v, changed
}

// integerLiteral is the integer spelling of a JSON number written with a fraction or exponent,
// when it is a whole number that an int64 or a uint64 holds.
func integerLiteral(lit string) (string, bool) {
	if !strings.ContainsAny(lit, ".eE") {
		return "", false
	}
	// A number past a float64 is an error here, so it stays as written.
	f, err := strconv.ParseFloat(lit, 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) > 1<<64 {
		return "", false
	}
	if math.Abs(f) < 1<<53 {
		return strconv.FormatInt(int64(f), 10), true
	}
	// From here a float64 skips integers, so the digits decide and nothing is rounded.
	r, ok := new(big.Rat).SetString(lit)
	if !ok || !r.IsInt() || !(r.Num().IsInt64() || r.Num().IsUint64()) {
		return "", false
	}
	return r.Num().String(), true
}
