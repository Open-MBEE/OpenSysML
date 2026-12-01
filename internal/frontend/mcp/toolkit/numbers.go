package toolkit

import (
	"bytes"
	"encoding/json"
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

// integerLiteral is the integer spelling of a JSON number written with a fraction
// or exponent, when its value is a whole number an int64 holds; the test is exact.
func integerLiteral(lit string) (string, bool) {
	mantissa, exponent, hasExp := strings.Cut(strings.ToLower(lit), "e")
	whole, frac, hasFrac := strings.Cut(mantissa, ".")
	if !hasExp && !hasFrac {
		return "", false
	}
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	digits := strings.TrimLeft(whole+frac, "0")
	if digits == "" {
		return sign + "0", true
	}
	shift := 0
	if hasExp {
		var err error
		// Past these bounds the value has no integer part or more digits than an int64.
		if shift, err = strconv.Atoi(exponent); err != nil || shift < -len(whole) || shift > len(frac)+19 {
			return "", false
		}
	}
	if shift -= len(frac); shift >= 0 {
		// An int64 has at most 19 digits.
		if len(digits)+shift > 19 {
			return "", false
		}
		digits += strings.Repeat("0", shift)
	} else {
		cut := len(digits) + shift
		if cut <= 0 || strings.Trim(digits[cut:], "0") != "" {
			return "", false
		}
		digits = digits[:cut]
	}
	if _, err := strconv.ParseInt(sign+digits, 10, 64); err != nil {
		return "", false
	}
	return sign + digits, true
}
