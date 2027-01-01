//go:build review_repro

package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

func main() {
	ws := model.NewWorkspace()
	for _, name := range []string{"a.sysml", "b.sysml", "c.sysml", "d.sysml", "e.sysml"} {
		ws.Open(name, []byte("package P;"), 1)
	}
	first := strings.Join(ws.DocumentNames(), ",")
	changed := false
	for i := 0; i < 1000; i++ {
		got := strings.Join(ws.DocumentNames(), ",")
		if got != first {
			fmt.Printf("DocumentNames order changed between identical calls:\n  %s\n  %s\n", first, got)
			changed = true
			break
		}
	}
	for _, name := range []string{"a.sysml", "b.sysml", "c.sysml", "d.sysml", "e.sysml"} {
		ws.Open(name, ws.Document(name).Content, 2) // still open
	}
	firstOpen := strings.Join(ws.OpenNames(), ",")
	openChanged := false
	for i := 0; i < 1000; i++ {
		got := strings.Join(ws.OpenNames(), ",")
		if got != firstOpen {
			fmt.Printf("OpenNames order changed between identical calls:\n  %s\n  %s\n", firstOpen, got)
			openChanged = true
			break
		}
	}
	if changed || openChanged {
		fmt.Println("BUG: Workspace.DocumentNames/OpenNames return randomized map order (public API used directly in LSP/MCP responses)")
		os.Exit(1)
	}
	fmt.Println("no order change observed")
}
