package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// TestVerifySatisfactionReusesAReferencedSubject checks that an assertion whose subject an
// earlier one already reached by reference is about that object.
func TestVerifySatisfactionReusesAReferencedSubject(t *testing.T) {
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, `package Probe {
    part def Leaf {}
    part def Link { ref part leaf : Leaf; }
    part def View { ref part link : Link; }
    requirement def LeafSpec { subject l : Leaf; require constraint { true } }
    requirement def LinkSpec { subject k : Link; require constraint { k.leaf == k.leaf } }
    requirement def ViewSpec { subject v : View; require constraint { v.link.leaf != endpoint } }
    part endpoint : Leaf;
    part edge : Link { ref part :>> leaf = endpoint; }
    part reader : View { ref part :>> link = edge; }
    requirement leafSpec : LeafSpec;
    requirement linkSpec : LinkSpec;
    requirement viewSpec : ViewSpec;
    satisfy linkSpec by edge;
    satisfy leafSpec by endpoint;
    satisfy viewSpec by reader;
}`)
	resp, err := srv.VerifySatisfaction(context.Background(), &pb.VerifySatisfactionRequest{ModelHash: hash})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Error != "" || len(resp.Verdicts) != 3 {
		t.Fatalf("response = %+v, want three verdicts", resp)
	}
	for i, holds := range []bool{true, true, false} {
		if v := resp.Verdicts[i]; v.Error != "" || v.Holds != holds {
			t.Errorf("%s: holds = %v (%s), want %v", v.Element, v.Holds, v.Error, holds)
		}
	}
}
