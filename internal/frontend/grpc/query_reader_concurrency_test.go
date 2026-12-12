package grpc

import (
	"context"
	"sync"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A query row naming a library feature files its symbol in the reader GetElementProperties
// shares; run with -race, the two calls must not read the memoizing model at once.
func TestQueryAndGetElementPropertiesShareTheReaderUnderItsLock(t *testing.T) {
	t.Parallel()
	// The symbol is filed once per held model, so each round reads a fresh one.
	for range 8 {
		srv := mustNewService(t, 10)
		parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: absentPropertyModel},
		})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				resp, err := srv.Query(context.Background(), &pb.QueryRequest{
					ModelHash: parsed.ModelHash,
					Query:     &pb.Query{Select: []string{"inheritedFeature"}},
				})
				if err != nil {
					t.Errorf("Query: %v", err)
					return
				}
				for _, element := range resp.Elements {
					if element.Id == "Demo::vehicle" && element.Properties["inheritedFeature"] == "" {
						t.Errorf("Demo::vehicle answers no inheritedFeature")
					}
				}
			}()
			go func() {
				defer wg.Done()
				for _, id := range []string{"Demo::vehicle", "Demo::Watch::wait", "Demo::safe"} {
					if _, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: id}); err != nil {
						t.Errorf("GetElementProperties %s: %v", id, err)
					}
				}
			}()
		}
		wg.Wait()
	}
}
