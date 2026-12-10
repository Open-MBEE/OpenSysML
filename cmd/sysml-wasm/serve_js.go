//go:build js

package main

import (
	"github.com/Open-MBEE/OpenSysML/internal/frontend/combined"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// serve installs globalThis.sysmlWasm and blocks forever, unless -stdio asks for
// the pipe protocol instead.
func serve(server *combined.Server, useStdio bool) int {
	if useStdio {
		return serveStdio(server)
	}
	jsonrpc.InstallJS("sysmlWasm", Version, server.Call)
	select {}
}
