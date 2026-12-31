//go:build review_repro

// Reproducer: ExprTable.Intern mutates entries/interned without synchronization.
// Two goroutines interning the same expression concurrently on one table race on
// the entries slice and panic deterministically in this environment (observed
// on every run), because one goroutine indexes the slice while the other appends.
package main

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
)

func main() {
	text := strings.Repeat("1+", 4000) + "1"
	node, ok := parser.ParseOneExpression("p.sysml", text)
	if !ok {
		fmt.Println("parse failed")
		os.Exit(2)
	}
	for iter := 0; iter < 500; iter++ {
		table := lower.NewExprTable(nil)
		start := make(chan struct{})
		ids := make([]uint32, 2)
		var wg sync.WaitGroup
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				<-start
				ids[j] = uint32(table.Intern(node, nil))
			}(j)
		}
		close(start)
		wg.Wait()
		if ids[0] != ids[1] {
			fmt.Printf("iter %d: same expression interned to different ids %d and %d\n", iter, ids[0], ids[1])
			fmt.Println("FAIL: ExprTable.Intern is not safe for concurrent use")
			os.Exit(1)
		}
	}
	fmt.Println("no duplicate id observed")
}
