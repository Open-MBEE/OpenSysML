//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	for _, text := range []string{"a b", "1x", "a/b", "Foo::Bar Baz"} {
		segs, ok := source.QualifiedNameSegments(text)
		fmt.Printf("QualifiedNameSegments(%q) = %q, %v\n", text, segs, ok)
	}
	if segs, ok := source.QualifiedNameSegments("a b"); ok {
		fmt.Printf("BUG REPRODUCED: malformed qualified name accepted as %q\n", segs)
	} else {
		os.Exit(1)
	}
}
