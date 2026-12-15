package grpc

import (
	"context"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestUserLibraryBindingCheck(t *testing.T) {
	standard := symbols.NewIndex()
	scalars := bindingCheckDocument(t, "standard.sysml", "package ScalarValues { attribute def Integer; }")
	standard.AddDocument(scalars.Source.Name(), scalars.Root)
	standard.MarkLibraryDocument(scalars.Source.Name(), symbols.LibraryDocument{Tier: symbols.TierSystems})
	standard.Freeze()

	library := []*CachedDocument{
		bindingCheckDocument(t, "devices.sysml", "package Devices { public import Foundation::*; part def Device :> Base; }"),
		bindingCheckDocument(t, "foundation.sysml", "package Foundation { part def Base { attribute size : ScalarValues::Integer; } }"),
	}
	combined := symbols.NewIndex()
	combined.AddDocument(scalars.Source.Name(), scalars.Root)
	combined.MarkLibraryDocument(scalars.Source.Name(), symbols.LibraryDocument{Tier: symbols.TierSystems})
	for _, doc := range library {
		combined.AddDocument(doc.Source.Name(), doc.Root)
	}
	combined.Freeze()
	check, err := newUserLibraryBindingCheck(context.Background(), standard, library, diag.ConformanceDefault, nil, combined)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		text     string
		conflict string
	}{
		{name: "inherits", text: "package Project { part def Extended :> Devices::Device; }"},
		{name: "unrelated name", text: "package Project { part def Unrelated; }"},
		{name: "shadows standard package", text: "package ScalarValues { attribute def Integer; }", conflict: "foundation.sysml"},
		{name: "changes wildcard import", text: "package Foundation { part def Shared; }", conflict: "devices.sysml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := bindingCheckDocument(t, "project.sysml", tc.text)
			diags, err := check.check(context.Background(), []*CachedDocument{project}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.conflict == "" {
				if len(diags) != 0 {
					t.Fatalf("unexpected conflict: %v", diags)
				}
				return
			}
			if len(diags) != 1 || diags[0].Code != userLibraryBindingChanged || !strings.Contains(diags[0].Message, tc.conflict) || diags[0].Span.Len == 0 {
				t.Fatalf("expected a located conflict in %s, got %v", tc.conflict, diags)
			}
		})
	}
}

func TestUserLibraryBindingCheckReusesDisjointNamespace(t *testing.T) {
	ctx := context.Background()
	standard := symbols.NewIndex()
	standard.Freeze()
	library := bindingCheckDocument(t, "library.sysml", "library package Lib0 { part def Base; }")
	combined := symbols.NewIndex()
	combined.AddDocument(library.Source.Name(), library.Root)
	combined.Freeze()
	check, err := newUserLibraryBindingCheck(ctx, standard, []*CachedDocument{library}, diag.ConformanceDefault, nil, combined)
	if err != nil {
		t.Fatal(err)
	}
	project := bindingCheckDocument(t, "project.sysml", "package Project0 { private import Lib0::*; part def Separate :> Base; }")
	if reusable, err := check.canReuse(ctx, []*CachedDocument{project}); err != nil || !reusable {
		t.Fatalf("expected disjoint namespace to reuse the library analysis, got %v, %v", reusable, err)
	}
}

func TestUserLibraryBindingCheckNamespaceIsolationBoundaries(t *testing.T) {
	ctx := context.Background()
	standard := symbols.NewIndex()
	standard.Freeze()
	library := bindingCheckDocument(t, "library.sysml", "library package Lib0 { part def Base; }")
	combined := symbols.NewIndex()
	combined.AddDocument(library.Source.Name(), library.Root)
	combined.Freeze()
	check, err := newUserLibraryBindingCheck(ctx, standard, []*CachedDocument{library}, diag.ConformanceDefault, nil, combined)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, notation string }{
		{"existing namespace", "package Lib0 { part def Other; }"},
		{"multiple roots", "package Project0; package Project1;"},
		{"root import", "private import Lib0::*; package Project0;"},
		{"public re-export", "package Project0 { public import Lib0::*; }"},
		{"global reference", "package Project0 { part def Other :> $::Lib0::Base; }"},
		{"outside annotation", "package Project0 { comment about Lib0::Base /* external */ }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := bindingCheckDocument(t, "project.sysml", tc.notation)
			if roots := check.separateProjectNamespaces([]*CachedDocument{project}); roots != nil {
				t.Fatalf("expected general comparison for %s, got %v", tc.name, roots)
			}
		})
	}
}

func bindingCheckDocument(t *testing.T, name, notation string) *CachedDocument {
	t.Helper()
	sf := source.New(name, []byte(notation))
	parsed := parseSourceFile(sf)
	if len(parsed.diagnostics) != 0 {
		t.Fatalf("%s parse: %v", name, parsed.diagnostics)
	}
	return newCachedDocument(parsed.root, sf, parsed.diagnostics, parser.AsDiagnostics(parsed.diagnostics, parsed.warnings), nil)
}
