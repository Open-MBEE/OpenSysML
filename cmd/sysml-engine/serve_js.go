//go:build js

package main

import (
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// serve installs globalThis.sysmlEngine and blocks forever, unless -stdio asks for
// the pipe protocol instead.
func serve(eng *engine.Engine, useStdio bool) int {
	if useStdio {
		return serveStdio(eng)
	}
	jsonrpc.InstallJS("sysmlEngine", Version, eng.Call)
	select {}
}
