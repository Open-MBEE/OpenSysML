//go:build review_repro

package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	src := []byte("package P {\rpart def A;\r}\r")
	sf := source.New("a.sysml", src)
	pos := sf.Lines().PosAt(len(src))
	out, err := format.Source("a.sysml", src, format.DefaultOptions)
	fmt.Printf("PosAt(end)=%+v (want line 4)\nformat=%q err=%v\n", pos, out, err)
	collapsed := strings.Count(string(out), "\n") == 1 && !bytes.Contains(out, []byte("\r"))
	if pos.Line == 1 && collapsed && err == nil {
		fmt.Println("BUG REPRODUCED: bare CR line terminators are not counted by LineIndex and are collapsed by the formatter")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
