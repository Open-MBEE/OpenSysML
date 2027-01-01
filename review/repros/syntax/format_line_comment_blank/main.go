//go:build review_repro

package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
)

func main() {
	single := "package P {\n// c\n\npart a;\n}\n"
	double := "package P {\n// c\n\n\npart a;\n}\n"
	oneA, e1 := format.Source("a.sysml", []byte(single), format.DefaultOptions)
	oneB, e2 := format.Source("a.sysml", []byte(double), format.DefaultOptions)
	twoB, e3 := format.Source("a.sysml", oneB, format.DefaultOptions)
	fmt.Printf("single-blank src=%q\n  out=%q (expected a blank line after // c)\n", single, oneA)
	fmt.Printf("double-blank src=%q\n  out1=%q\n  out2=%q\n", double, oneB, twoB)
	lostBlank := !strings.Contains(string(oneA), "// c\n\n")
	nonIdempotent := string(oneB) != string(twoB)
	fmt.Printf("lostBlank=%v nonIdempotent=%v errs=%v,%v,%v\n", lostBlank, nonIdempotent, e1, e2, e3)
	if lostBlank && nonIdempotent && e1 == nil && e2 == nil && e3 == nil {
		fmt.Println("BUG REPRODUCED: blank line after a // comment is dropped and formatting is not idempotent")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
