package grpc

import (
	"connectrpc.com/connect"
	"sync"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// One principal's Query reads no other principal's runtime: the property table the
// model's queries share is settled while another principal instantiates.
func TestHeldObjects_QueryReadsNoOtherPrincipalsRuntime(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	alice, bob := asPrincipal("alice"), asPrincipal("bob")
	hash := parseAs(t, alice, srv)
	query := func(property string) *pb.QueryRequest {
		where := primitive(property, pb.PrimitiveOperator_PRIMITIVE_OPERATOR_EQUAL, false, "x")
		return &pb.QueryRequest{ModelHash: hash, Query: &pb.Query{Select: []string{"name"}, Where: where}}
	}
	// The table is built by alice's first query, over whatever model that query reads.
	if _, err := srv.Query(alice, query("name")); err != nil {
		t.Fatalf("alice's Query: %v", err)
	}
	cached, _ := srv.cache.Peek(hash)
	names := cached.propertyTable.MetamodelNames()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 20 {
			instantiateAs(t, alice, srv, hash)
		}
	}()
	if _, err := srv.Query(bob, &pb.QueryRequest{ModelHash: hash, OslcQuery: "oslc.where=sysml:isComposite=true"}); err != nil {
		t.Errorf("bob's OSLC Query: %v", err)
	}
	for _, name := range names {
		// A property that is no text refuses the comparison once its kind is settled.
		if _, err := srv.Query(bob, query(name)); err != nil && connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("bob's Query on %s: %v", name, err)
			break
		}
	}
	wg.Wait()
}
