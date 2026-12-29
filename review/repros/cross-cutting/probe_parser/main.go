//go:build review_repro

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	depth := 1000
	mode := "paren"
	if len(os.Args) > 1 {
		depth, _ = strconv.Atoi(os.Args[1])
	}
	if len(os.Args) > 2 {
		mode = os.Args[2]
	}
	var text string
	switch mode {
	case "paren":
		text = "package P { calc def f { return " + strings.Repeat("(", depth) + "1" + strings.Repeat(")", depth) + "; } }"
	case "package":
		text = strings.Repeat("package P { ", depth) + "part x;" + strings.Repeat(" }", depth)
	case "block":
		text = "package P { part def A { " + strings.Repeat("part def B { ", depth) + "attribute x;" + strings.Repeat(" } ", depth) + " } }"
	}
	p := parser.New(source.New("deep.sysml", []byte(text)))
	root := p.ParseFile()
	fmt.Printf("parsed mode=%s depth=%d bytes=%d diags=%d root=%v\n", mode, depth, len(text), len(p.Diagnostics), root != nil)
}
