//go:build review_repro

// Demonstrates that exported simresults helpers panic on nil receivers or an
// out-of-range index rather than returning an error or empty result.
package main

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/simresults"
	"github.com/Open-MBEE/OpenSysML/internal/exec/sweep"
)

func try(name string, fn func()) {
	defer func() { fmt.Printf("%s: %v\n", name, recover()) }()
	fn()
	fmt.Printf("%s: no panic\n", name)
}

func main() {
	try("Compare(nil)", func() { simresults.Compare(nil, sweep.SweepTable{}, nil) })
	try("StoredDistribution(nil)", func() { simresults.StoredDistribution(nil, "x") })
	try("Results.Repeats(-1)", func() { (&simresults.Results{}).Repeats(-1) })
}
