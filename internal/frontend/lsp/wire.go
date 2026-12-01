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

// marshalReflected encodes v through the protocol library's reflection path, which writes the JSON of the
// generated append encoders and keeps them out of a WebAssembly build, where their size outweighs their speed.
func marshalReflected(v any) ([]byte, error) {
	return json.Marshal(v, wireOptions)
}
