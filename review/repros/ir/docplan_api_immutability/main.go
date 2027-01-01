//go:build review_repro

// Reproducer: docplan exposes mutable internals through DiagramRef.Shown(), and
// pointer-receiver Plan accessors panic on a nil *Plan while Compiled() guards nil.
package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func main() {
	const content = `
package Observatory {
	private import DocumentQueries::*;
	private import KerML::Root::Element;
	private import ScalarValues::*;
	private import Views::*;
	private import StandardViewDefinitions::*;
	part def Camera;
	part def Report :> Document {
		attribute redefines title = "Report";
		part imaging : Diagram {
			attribute redefines kind = "interconnection";
			ref redefines source = Camera;
			attribute redefines show = "all";
		}
	}
}
`
	idx := libs.NewModelIndex()
	sf := source.New("doc.sysml", []byte(content))
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		fmt.Println("parse diagnostics:", p.Diagnostics)
		os.Exit(2)
	}
	idx.AddDocument("doc.sysml", root)
	idx.ExpandWildcardImports()
	resolver := resolve.New(idx)
	model := semantics.NewModel(resolver)
	model.SetSourceText(func(doc string, span source.Span) string {
		if doc != "doc.sysml" {
			return ""
		}
		return sf.Text(span)
	})
	matches := symbols.PreferDeclared(idx.LookupQualified("Observatory::Report"))
	if len(matches) != 1 {
		fmt.Println("Report symbol not found:", len(matches))
		os.Exit(2)
	}
	plan, err := docplan.Compile(idx, model, resolver, matches[0])
	if err != nil {
		fmt.Println("Compile:", err)
		os.Exit(2)
	}
	ref := plan.Content()[0].Diagram()
	if ref == nil {
		fmt.Println("no diagram reference")
		os.Exit(2)
	}
	shown := ref.Shown()
	if shown == nil {
		fmt.Println("diagram states no show")
		os.Exit(2)
	}
	shown[view.ElementKeywords] = false
	shared := !ref.Shown()[view.ElementKeywords]
	fmt.Printf("DiagramRef.Shown() aliases the plan's map: %v\n", shared)

	nilPanics := false
	func() {
		defer func() {
			if recover() != nil {
				nilPanics = true
			}
		}()
		var nilPlan *docplan.Plan
		fmt.Println("nil Plan.Compiled():", nilPlan.Compiled())
		_ = nilPlan.Name()
	}()
	fmt.Printf("(*Plan)(nil).Name() panics: %v\n", nilPanics)
	if shared && nilPanics {
		fmt.Println("FAIL: mutable Shown alias and nil *Plan panic reproduced")
		os.Exit(1)
	}
	fmt.Println("PASS")
}
