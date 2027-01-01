//go:build review_repro

package repro

import (
	"context"
	"sync"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

const unnamedMetaobjectModel = `
package M {
  private import ScalarValues::*;
  part def V;
  part outer : V { part : V; part named : V; }
  attribute features [*] = (outer meta KerML::Type).ownedFeature;
}
`

// Run with -race where the toolchain supports it. Evaluate crosses unnamed
// metaobjects through cached.SymbolContext() as ElementIdentities without
// holding its Lock while another request uses the same context under Lock.
func TestConcurrentMetaobjectAndLookupRace(t *testing.T) {
	srv, err := grpc.NewService(8, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: unnamedMetaobjectModel}})
	if err != nil {
		t.Fatal(err)
	}
	hash := parsed.ModelHash
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "M::features"})
				if err != nil || resp.GetError() != "" {
					t.Errorf("Evaluate: %v %v", err, resp.GetError())
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				resp, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: hash, SymbolId: "M::outer"})
				if err != nil || resp.GetSymbol() == nil {
					t.Errorf("GetSymbol: %v %v", err, resp)
					return
				}
			}
		}()
	}
	wg.Wait()
}
