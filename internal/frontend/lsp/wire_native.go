//go:build !wasm

package lsp

import "go.lsp.dev/protocol"

// lspMarshal encodes v with the protocol library's generated encoders.
func lspMarshal(v any) ([]byte, error) { return protocol.Marshal(v) }
