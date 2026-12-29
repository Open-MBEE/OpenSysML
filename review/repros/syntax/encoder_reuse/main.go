//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast/astcodec"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/pack"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func parse(src string) ast.Node {
	return parser.New(source.New("a.sysml", []byte(src))).ParseFile()
}

func tableCount(d *astcodec.Decoder) int {
	n := 1
	for {
		if _, ok := d.Node(uint64(n)); !ok {
			return n - 1
		}
		n++
	}
}

func main() {
	root1 := parse("package One { part def A; }")
	root2 := parse("package Two { part def B; }")
	w := pack.NewWriter()
	enc := astcodec.NewEncoder(w)
	if err := enc.Encode([]ast.Node{root1}); err != nil {
		panic(err)
	}
	if err := enc.Encode([]ast.Node{root2}); err != nil {
		panic(err)
	}
	r, err := pack.NewReader(w.Bytes())
	if err != nil {
		panic(err)
	}
	first := astcodec.NewDecoder(r)
	first.Decode()
	if err := first.Err(); err != nil {
		panic(err)
	}
	second := astcodec.NewDecoder(r)
	second.Decode()
	if err := second.Err(); err != nil {
		panic(err)
	}
	freshW := pack.NewWriter()
	freshEnc := astcodec.NewEncoder(freshW)
	if err := freshEnc.Encode([]ast.Node{root2}); err != nil {
		panic(err)
	}
	freshR, err := pack.NewReader(freshW.Bytes())
	if err != nil {
		panic(err)
	}
	freshDec := astcodec.NewDecoder(freshR)
	freshDec.Decode()
	if err := freshDec.Err(); err != nil {
		panic(err)
	}
	reusedCount := tableCount(second)
	freshCount := tableCount(freshDec)
	fmt.Printf("reused Encoder second-table node count: %d\n", reusedCount)
	fmt.Printf("fresh Encoder second-table node count:  %d\n", freshCount)
	fmt.Printf("expected fresh count == len(Reachable(root2)): %d\n", len(astcodec.Reachable(root2)))
	if reusedCount != freshCount {
		fmt.Println("BUG REPRODUCED: reusing astcodec.Encoder retains the first tree's nodes in the second table")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
