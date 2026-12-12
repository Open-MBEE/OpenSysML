package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A quoted name holding `::` is one name: GetSymbol reports its element under the quoted
// spelling, and a path of that spelling names the nested element or nothing.
func TestGetSymbolTellsAQuotedNameFromAPath(t *testing.T) {
	t.Parallel()
	const quoted, path = "Far::'pkg::T'", "Far::pkg::T"
	for _, tc := range []struct {
		name, src string
		// nested is the name of what the path reads, "" for nothing.
		nested string
	}{
		{"alone", `package Far { part def <Spare> 'pkg::T'; }`, ""},
		{"beside a path of the spelling", `package Far { part def <Spare> 'pkg::T'; package pkg { part def T; } }`, "T"},
		{"through an import", `package Lib { part def <Spare> 'pkg::T'; } package Far { public import Lib::*; }`, ""},
		{"below a quoted name", `package 'Far::pkg' { part def T; } package Far { part def <Spare> 'pkg::T'; }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			hash := mustVerifyModel(t, srv, tc.src, "quoted-name-symbol")
			get := func(id string, lookup pb.LookupKind, resolve bool) *pb.SymbolInfo {
				resp, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{
					ModelHash: hash, SymbolId: id, Lookup: lookup, ResolveName: resolve,
				})
				if err != nil {
					t.Fatalf("GetSymbol(%s): %v", id, err)
				}
				return resp.GetSymbol()
			}
			var reported string
			for _, read := range []struct {
				lookup  pb.LookupKind
				resolve bool
			}{
				{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, false},
				{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, true},
				{pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, false},
			} {
				for _, id := range []string{quoted, "Far::Spare"} {
					sym := get(id, read.lookup, read.resolve)
					if sym == nil || sym.Name != "pkg::T" {
						t.Fatalf("%v resolve=%v: %s reads %v, want the quoted name's element", read.lookup, read.resolve, id, sym)
					}
					reported = sym.Id
				}
				got := ""
				if sym := get(path, read.lookup, read.resolve); sym != nil {
					got = sym.Name
				}
				if got != tc.nested {
					t.Errorf("%v resolve=%v: %s reads %q, want %q", read.lookup, read.resolve, path, got, tc.nested)
				}
			}
			if !strings.HasSuffix(reported, "::'pkg::T'") {
				t.Errorf("the quoted name's element is reported as %s, a path", reported)
			}
			if sym := get(reported, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, false); sym == nil || sym.Name != "pkg::T" {
				t.Errorf("the reported id %s reads %v, want the element it was reported for", reported, sym)
			}
			if tc.nested == "" {
				return
			}
			nested := get(path, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, false)
			if nested == nil || nested.Name != tc.nested || nested.Id != path {
				t.Errorf("the id %s reads %v, want the nested element", path, nested)
			}
		})
	}
}

// Whatever GetSymbol and GetElementProperties report an element as reads that element
// back, in a package whose own name needs quoting or not; and a quoted name holding
// `::` and the path of its spelling stay two elements under every spelling.
func TestReportedNamesOfAQuotedNameReadBack(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"My Pkg", "MyPkg"} {
		t.Run(pkg, func(t *testing.T) {
			srv := mustNewService(t, 10)
			hash := mustVerifyModel(t, srv, `
				package '`+pkg+`' {
					part def 'a::b' { attribute whole = 1; }
					package a { part def b { attribute nested = 1; } }
				}
				package Use {
					part p : '`+pkg+`'::'a::b';
					part q : '`+pkg+`'::a::b;
					attribute pw = p.whole;
					attribute qn = q.nested;
				}
			`, "quoted-name-read-back")
			get := func(id string, resolve bool) *pb.SymbolInfo {
				resp, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: hash, SymbolId: id, ResolveName: resolve})
				if err != nil {
					t.Fatalf("GetSymbol(%s): %v", id, err)
				}
				return resp.GetSymbol()
			}
			for _, tc := range []struct{ id, name, qualified string }{
				{"'" + pkg + "'::'a::b'", "a::b", "::'a::b'"},
				{pkg + "::'a::b'", "a::b", "::'a::b'"},
				{"'" + pkg + "'::a::b", "b", "::a::b"},
				{pkg + "::a::b", "b", "::a::b"},
			} {
				for _, resolve := range []bool{false, true} {
					sym := get(tc.id, resolve)
					if sym == nil || sym.Name != tc.name {
						t.Errorf("resolve=%v: %s reads %v, want the element named %s", resolve, tc.id, sym, tc.name)
						continue
					}
					if back := get(sym.Id, resolve); back == nil || back.Id != sym.Id || back.Name != tc.name {
						t.Errorf("resolve=%v: %s is reported as %s, which reads %v", resolve, tc.id, sym.Id, back)
					}
				}
				props, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
					ModelHash: hash, ElementId: tc.id, Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME,
				})
				if err != nil {
					t.Errorf("GetElementProperties(%s): %v", tc.id, err)
					continue
				}
				qualified := props.GetElement().GetQualifiedName()
				if !strings.HasSuffix(qualified, tc.qualified) {
					t.Errorf("%s has the qualified name %s, want one ending in %s", tc.id, qualified, tc.qualified)
				}
				if back := get(qualified, true); back == nil || back.Name != tc.name {
					t.Errorf("%s has the qualified name %s, which reads %v", tc.id, qualified, back)
				}
			}
		})
	}
}
