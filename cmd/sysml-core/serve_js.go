//go:build js

package main

import (
	"github.com/Open-MBEE/OpenSysML/internal/frontend/core"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// serve installs globalThis.sysmlCore and blocks forever, unless -stdio asks for
// the pipe protocol instead.
func serve(c *core.Core, useStdio bool) int {
	if useStdio {
		return serveStdio(c)
	}
	jsonrpc.InstallJS("sysmlCore", Version, c.Call)
	select {}
}
