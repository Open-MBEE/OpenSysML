//go:build js

package jsonrpc

import (
	"context"
	"syscall/js"
)

// InstallJS sets globalThis[name] to the JS host surface of one server: its
// version, and call(method, paramsJSON) answering the JSON-RPC response body,
// synchronous on the JS thread.
func InstallJS(name, version string, call Handler) {
	js.Global().Set(name, map[string]any{
		"version": version,
		"call": js.FuncOf(func(_ js.Value, args []js.Value) any {
			method := ""
			if len(args) > 0 {
				method = args[0].String()
			}
			var params []byte
			if len(args) > 1 && args[1].String() != "" {
				params = []byte(args[1].String())
			}
			return Envelope(call(context.Background(), method, params))
		}),
	})
}
