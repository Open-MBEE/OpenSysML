package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestUserLibraryBindingCheck(t *testing.T) {
	dir := t.TempDir()
	for name, contents := range map[string]string{
		"devices.sysml":    "package Devices { public import Foundation::*; part def Device :> Base; }",
		"foundation.sysml": "package Foundation { part def Base { attribute size : ScalarValues::Integer; } }",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := NewService(10, "test", WithUserLibraryPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	check := bindingCheckForTest(t, srv)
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
	check := bindingCheckForTest(t, userLibraryService(t, "library.sysml", "library package Lib0 { part def Base; }"))

	// A suffix read must still see a declaration, but not a private import.
	check.segments["Base"] = true
	check.baseline[0].reads = append(check.baseline[0].reads, &resolve.Reads{Segments: []string{"Base"}})
	project := bindingCheckDocument(t, "project.sysml", "package Project0 { private import Lib0::*; part def Separate :> Base; }")
	if reusable, err := check.canReuse(ctx, []*CachedDocument{project}); err != nil || !reusable {
		t.Fatalf("expected disjoint namespace to reuse the library analysis, got %v, %v", reusable, err)
	}
	visible := bindingCheckDocument(t, "project.sysml", "package Project0 { part def Base; }")
	if reusable, err := check.canReuse(ctx, []*CachedDocument{visible}); err != nil || reusable {
		t.Fatalf("visible suffix failed to trigger comparison: %v, %v", reusable, err)
	}
}

func TestUserLibraryBindingCheckNamespaceIsolationBoundaries(t *testing.T) {
	check := bindingCheckForTest(t, userLibraryService(t, "library.sysml", "library package Lib0 { part def Base; }"))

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

func bindingCheckForTest(t *testing.T, srv *Service) *userLibraryBindingCheck {
	t.Helper()
	analysis := srv.userLibrary.analyses[diag.ConformanceDefault]
	if analysis.bindings == nil {
		t.Fatalf("invalid library: %v", analysis.model.Documents[0].Diagnostics)
	}
	return analysis.bindings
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

func TestUserLibraryBindingCheckRepeatedLocalNames(t *testing.T) {
	const library = `library package Lib {
  private import ScalarValues::*;
  part def Base { attribute count : Integer; }
  constraint def Limit { in actual : Real; in limit : Real; actual >= limit }
  requirement def Need {
   subject unit : Base;
   require constraint { Limit(actual = unit.count, limit = 1) }
  }
 }`
	srv := userLibraryService(t, "lib.sysml", library)
	for _, analysis := range srv.userLibrary.analyses {
		check := analysis.bindings
		if check == nil {
			t.Fatalf("invalid library: %v", analysis.model.Documents[0].Diagnostics)
		}
		project := bindingCheckDocument(t, "project.sysml", strings.Replace(library, "library package Lib", "package Project", 1))
		docs := []*CachedDocument{project}
		if ok, err := check.canReuse(context.Background(), docs); err != nil || !ok {
			t.Fatalf("repeated local names should reuse the analysis: %v, %v", ok, err)
		}
		if findings, err := check.compare(context.Background(), docs, nil); err != nil || len(findings) != 0 {
			t.Fatalf("full comparison disagrees: %v, %v", findings, err)
		}
	}
}

func TestUserLibraryQueryMetadataAmbiguity(t *testing.T) {
	const library = `package Lib {
    private import DocumentQueries::*;
    private import KerML::Root::Element;
    private import ScalarValues::*;
    metadata def ReviewTag { attribute tag : String; }
    calc def Tags :> Query {
        in root : Element;
        Project(source = Descendants(source = root, maxDepth = 1),
                columns = (Column(name = "tag", path = "ReviewTag::tag")))
    }
 }`
	check := bindingCheckForTest(t, userLibraryService(t, "lib.sysml", library))
	project := bindingCheckDocument(t, "project.sysml", "package Project { metadata def ReviewTag; }")
	docs := []*CachedDocument{project}
	ctx := context.Background()
	full, err := check.compare(ctx, docs, nil)
	if err != nil || len(full) != 1 || full[0].Code != userLibraryBindingChanged {
		t.Fatalf("full comparison missed ambiguity: %v, %v", full, err)
	}
	got, err := check.check(ctx, docs, nil)
	if err != nil || len(got) != 1 || got[0].Message != full[0].Message {
		t.Fatalf("expected %v, got %v, %v", full, got, err)
	}
}
