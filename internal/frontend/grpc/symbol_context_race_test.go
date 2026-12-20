package grpc

import (
	"context"
	"fmt"
	"sync"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// TestSymbolContextSharedAcrossRequests reads one cached model from concurrent requests that each
// name elements through its shared symbol context: a metaobject converted for Evaluate, a symbol
// described for GetSymbol, and elements addressed for GetElementProperties. The context memoizes
// without locking, so each must hold its lock; under -race an unlocked one fails the test.
func TestSymbolContextSharedAcrossRequests(t *testing.T) {
	srv, err := NewService(64, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ctx := context.Background()
	// A fresh model per round: the race is on the first, memoizing, read of each relation.
	for round := range 20 {
		model := fmt.Sprintf(`
package M {
  private import ScalarValues::*;
  part def V;
  part outer : V { part : V; part named : V; part : V; attribute a%d : Integer; }
  part other_x : V { part : V; }
  attribute features [*] = (outer meta KerML::Type).ownedFeature;
}
`, round)
		parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
		if err != nil {
			t.Fatal(err)
		}
		hash := parsed.ModelHash
		requests := []func(){
			func() {
				resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{ModelHash: hash, Expression: "M::features"})
				if err != nil || resp.GetError() != "" {
					t.Errorf("Evaluate: %v %v", err, resp.GetError())
				}
			},
			func() {
				for _, id := range []string{"M::outer", "M::other_x", "M"} {
					resp, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: hash, SymbolId: id})
					if err != nil || resp.GetSymbol() == nil {
						t.Errorf("GetSymbol %s: %v %v", id, err, resp)
					}
				}
			},
			func() {
				for _, id := range []string{"M::outer", "M::other_x", "M::features"} {
					resp, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: hash, ElementId: id})
					if err != nil || resp.GetError() != "" {
						t.Errorf("GetElementProperties %s: %v %v", id, err, resp.GetError())
					}
				}
			},
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, request := range requests {
			wg.Go(func() {
				<-start
				request()
			})
		}
		close(start)
		wg.Wait()
	}
}
