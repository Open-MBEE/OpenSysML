//go:build wasm

package lsp

// lspMarshal encodes v through the reflection path, whose smaller output is
// what keeps the generated append encoders out of a WebAssembly build.
func lspMarshal(v any) ([]byte, error) { return marshalReflected(v) }
