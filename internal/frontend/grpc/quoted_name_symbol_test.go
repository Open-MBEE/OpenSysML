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
