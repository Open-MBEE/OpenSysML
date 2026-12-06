//go:build js

package main

import (
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/syntax"
)

// serve installs globalThis.sysmlSyntax and blocks forever, unless -stdio asks for
// the pipe protocol instead.
func serve(useStdio bool) int {
	if useStdio {
		return serveStdio()
	}
	jsonrpc.InstallJS("sysmlSyntax", Version, syntax.Call)
	select {}
}
