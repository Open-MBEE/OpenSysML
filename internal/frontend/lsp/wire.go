package lsp

import (
	json "github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
)

// wireOptions are the relaxed options the protocol package encodes with.
var wireOptions = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.AllowInvalidUTF8(true),
)

// marshalReflected encodes v through the protocol library's reflection path.
// The generated append encoders write the same JSON; this drops them from a
// WebAssembly build, where their size outweighs the encoding speed.
func marshalReflected(v any) ([]byte, error) {
	return json.Marshal(v, wireOptions)
}
