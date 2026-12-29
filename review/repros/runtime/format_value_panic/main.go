//go:build review_repro

// Demonstrates that FormatValue panics on a Value whose Kind has no payload,
// e.g. the zero-payload Value{Kind: ValArray}; several kind arms dereference a
// nil getter result without a guard.
package main

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func main() {
	defer func() { fmt.Printf("recovered panic: %v\n", recover()) }()
	fmt.Println(runtime.FormatValue(runtime.Value{Kind: runtime.ValArray}))
}
