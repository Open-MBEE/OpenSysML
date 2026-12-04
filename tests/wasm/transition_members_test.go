package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/combined"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/core"
	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

const transitionMembersModel = `package P {
    action def Guarded {
        action a1;
        decide d;
        succession g first d if true then a1;
    }
    attribute def Sig;
    state def Machine {
        state s1;
        state s2;
        transition t first s1 accept Sig then s2;
        transition n first s2 accept s : Sig then s1;
    }
}`

// symbolWireParity loads documents into sysml-core and sysml-wasm and into the gRPC service, and runs
// check per WebAssembly service with a symbol reader that fails on any answer differing from gRPC's.
func symbolWireParity(t *testing.T, documents []map[string]string, check func(t *testing.T, symbol func(id, lookup string) []string)) {
	t.Helper()
	ctx := context.Background()
	svc, err := sysmlgrpc.NewService(16, "symbol-wire-parity-test")
	if err != nil {
		t.Fatalf("grpc.NewService: %v", err)
	}
	coreServer, err := core.New()
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	combinedServer, err := combined.New("symbol-wire-parity-test")
	if err != nil {
		t.Fatalf("combined.New: %v", err)
	}
	encoded, err := json.Marshal(map[string]any{"documents": documents})
	if err != nil {
		t.Fatalf("encoding ParseSources params: %v", err)
	}
	parseParams := string(encoded)

	for _, backend := range []struct {
		name string
		call func(ctx context.Context, method string, params []byte) ([]byte, error)
	}{
		{"sysml-core", coreServer.Call},
		{"sysml-wasm", combinedServer.Call},
	} {
		t.Run(backend.name, func(t *testing.T) {
			body, err := backend.call(ctx, "ParseSources", []byte(parseParams))
			if err != nil {
				t.Fatalf("ParseSources: %v", err)
			}
			var parsed struct {
				ModelHash string `json:"modelHash"`
			}
			if err := json.Unmarshal(body, &parsed); err != nil || parsed.ModelHash == "" {
				t.Fatalf("ParseSources answered %s (%v)", body, err)
			}
			if _, err := svc.ParseSources(ctx, mustUnmarshal[pb.ParseSourcesRequest](t, parseParams)); err != nil {
				t.Fatalf("grpc ParseSources: %v", err)
			}
			// symbol answers one id from both sides and returns the service's children.
			symbol := func(id, lookup string) []string {
				t.Helper()
				params := fmt.Sprintf(`{"modelHash":%q,"symbolId":%q,"lookup":%q}`, parsed.ModelHash, id, lookup)
				got, err := backend.call(ctx, "GetSymbol", []byte(params))
				if err != nil {
					t.Fatalf("GetSymbol(%s): %v", id, err)
				}
				response, err := svc.GetSymbol(ctx, mustUnmarshal[pb.GetSymbolRequest](t, params))
				if err != nil {
					t.Fatalf("grpc GetSymbol(%s): %v", id, err)
				}
				want := mustMarshal(t, response)
				var gotJSON, wantJSON any
				if err := json.Unmarshal(got, &gotJSON); err != nil {
					t.Fatalf("decoding GetSymbol(%s): %v\n%s", id, err, got)
				}
				if err := json.Unmarshal(want, &wantJSON); err != nil {
					t.Fatalf("decoding grpc GetSymbol(%s): %v\n%s", id, err, want)
				}
				if !reflect.DeepEqual(gotJSON, wantJSON) {
					t.Errorf("GetSymbol(%s) mismatch:\n%s: %s\ngrpc: %s", id, backend.name, got, want)
				}
				if response.GetSymbol() == nil {
					t.Fatalf("grpc GetSymbol(%s) found no symbol", id)
				}
				return response.GetSymbol().GetChildIds()
			}
			check(t, symbol)
		})
	}
}

// A transition lists the members it owns, and its succession the two ends, in the WebAssembly
// services as in the gRPC service.
func TestTransitionMembersWireParity(t *testing.T) {
	wantChildren := map[string][]string{
		"P::Guarded::g": {"P__Guarded__g_linkparam", "P__Guarded__g_pguard", "P__Guarded__g_succession", "P__Guarded__g_transitionlink"},
		"P::Machine::t": {"P__Machine__t_linkparam", "P__Machine__t_triggerparam", "P__Machine__t___40trigger", "P__Machine__t_succession", "P__Machine__t_transitionlink"},
		"P::Machine::n": {"P__Machine__n_linkparam", "P__Machine__n_triggerparam", "P__Machine__n___40trigger", "P__Machine__n_succession", "P__Machine__n_transitionlink"},
	}
	documents := []map[string]string{{"name": "transitions.sysml", "content": transitionMembersModel}}
	symbolWireParity(t, documents, func(t *testing.T, symbol func(id, lookup string) []string) {
		for id, want := range wantChildren {
			children := symbol(id, "LOOKUP_KIND_QUALIFIED_NAME")
			if !slices.Equal(children, want) {
				t.Errorf("grpc children of %s = %v, want %v", id, children, want)
			}
			for _, child := range children {
				symbol(child, "LOOKUP_KIND_ELEMENT_ID")
			}
			if ends := symbol(want[len(want)-2], "LOOKUP_KIND_ELEMENT_ID"); len(ends) != 2 {
				t.Errorf("succession of %s lists %v, want its two ends", id, ends)
			}
		}
	})
}

// A connector lists its two unnamed ends, and each listed id finds its end, in the WebAssembly
// services as in the gRPC service: whether its short name differs from its name, and in a model
// another document of which has a syntax error, where a library element's normative id is still read.
func TestConnectorEndsWireParity(t *testing.T) {
	for _, tc := range []struct {
		name       string
		documents  []map[string]string
		connectors []string
		libraryIDs []string
	}{
		{
			name: "short name differing from the name",
			documents: []map[string]string{{"name": "identified.sysml", "content": `package P {
    part a;
    part b;
    connection <cid> c connect a to b;
    connection <only> connect a to b;
    part def D { part x; part y; connection <did> d connect x to y; }
}`}},
			connectors: []string{"P::c", "P::cid", "P::only", "P::D::d", "P::D::did"},
		},
		{
			name: "another document with a syntax error",
			documents: []map[string]string{
				{"name": "clean.sysml", "content": `package P { part a; part b; connection c connect a to b; }`},
				{"name": "broken.sysml", "content": `package Q { part def {{{`},
			},
			connectors: []string{"P::c"},
			// ScalarValues::Real, as the standard library's catalog states it.
			libraryIDs: []string{"14c0aa22-5489-59b5-b438-ded26e83ba31"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symbolWireParity(t, tc.documents, func(t *testing.T, symbol func(id, lookup string) []string) {
				for _, id := range tc.connectors {
					ends := symbol(id, "LOOKUP_KIND_QUALIFIED_NAME")
					if len(ends) != 2 {
						t.Errorf("%s lists %v, want its two ends", id, ends)
					}
					for _, end := range ends {
						symbol(end, "LOOKUP_KIND_ELEMENT_ID")
						symbol(end, "LOOKUP_KIND_UNSPECIFIED")
					}
				}
				for _, id := range tc.libraryIDs {
					symbol(id, "LOOKUP_KIND_ELEMENT_ID")
					symbol(id, "LOOKUP_KIND_UNSPECIFIED")
				}
			})
		})
	}
}

// Every id a symbol lists as a child finds a symbol by ELEMENT_ID, in the WebAssembly services as in
// the gRPC service: also below a package declared twice, which the element form writes by position.
func TestListedChildIDsResolveByElementID(t *testing.T) {
	documents := []map[string]string{{"name": "duplicated.sysml", "content": `package Col { part def W { part a; part b; part { part inner; } part '@2' { part named; } } }
package Col__V__c_pend0 { part marker; }
package Col { port def P; part def V { port q : P; port r : P; connection c connect q to r; } }
package Quoted { part '\'q\''; part q; }`}}
	symbolWireParity(t, documents, func(t *testing.T, symbol func(id, lookup string) []string) {
		ends := symbol("Col::V::c", "LOOKUP_KIND_QUALIFIED_NAME")
		if len(ends) != 2 {
			t.Errorf("Col::V::c lists %v, want its two ends", ends)
		}
		for _, end := range ends {
			if children := symbol(end, "LOOKUP_KIND_ELEMENT_ID"); len(children) != 0 {
				t.Errorf("%s found a symbol listing %v, want a connector end", end, children)
			}
		}
		seen := map[string]bool{}
		var walk func(ids []string)
		walk = func(ids []string) {
			for _, id := range ids {
				if seen[id] {
					continue
				}
				seen[id] = true
				walk(symbol(id, "LOOKUP_KIND_ELEMENT_ID"))
			}
		}
		for _, root := range []string{"Col", "Col__V__c_pend0", "Quoted"} {
			walk(symbol(root, "LOOKUP_KIND_QUALIFIED_NAME"))
		}
		if len(seen) < 12 {
			t.Errorf("walked %d listed ids, want every declaration of the model", len(seen))
		}
	})
}
