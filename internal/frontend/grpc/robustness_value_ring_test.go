package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// TestGRPCRobustnessValueRing: part features of a definition valued by each other in a
// ring answer every read with the cyclic feature value error, and the service keeps serving.
func TestGRPCRobustnessValueRing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, valueRingModel, "value-ring-robustness")
	ctx := context.Background()
	rings := map[string][]string{"P::two": {"a", "b"}, "P::three": {"a", "b", "c"}}
	cyclic := func(t *testing.T, what, got, feature string) {
		t.Helper()
		if want := "cyclic feature value dependency: " + feature; !strings.HasSuffix(got, want) {
			t.Errorf("%s: error = %q, want it to end in %q", what, got, want)
		}
	}

	t.Run("evaluate through the usage", func(t *testing.T) {
		for usage, features := range rings {
			for _, feature := range features {
				expr := usage + "." + feature
				resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{ModelHash: hash, Expression: expr})
				if err != nil {
					t.Fatalf("Evaluate(%s): %v", expr, err)
				}
				cyclic(t, "Evaluate("+expr+")", resp.Error, strings.TrimPrefix(expr, "P::"))
			}
		}
	})
	t.Run("evaluate against a subject", func(t *testing.T) {
		for usage, features := range rings {
			for _, feature := range features {
				resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{ModelHash: hash, Expression: feature, SubjectSymbolId: usage})
				if err != nil {
					t.Fatalf("Evaluate(%s on %s): %v", feature, usage, err)
				}
				cyclic(t, "Evaluate("+feature+" on "+usage+")", resp.Error, strings.TrimPrefix(usage, "P::")+"."+feature)
			}
		}
	})
	t.Run("instantiate reports each feature", func(t *testing.T) {
		for _, symbol := range []string{"P::two", "P::three", "P::Two", "P::Three"} {
			resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: symbol})
			if err != nil || resp.Error != "" {
				t.Fatalf("Instantiate(%s): %v %q", symbol, err, resp.GetError())
			}
			features := rings["P::"+strings.ToLower(strings.TrimPrefix(symbol, "P::"))]
			for _, feature := range features {
				held := resp.Instance.FeatureValues[feature]
				cyclic(t, "Instantiate("+symbol+") "+feature, held.GetError(), strings.TrimPrefix(symbol, "P::")+"."+feature)
			}
		}
	})
	t.Run("element properties still read", func(t *testing.T) {
		for _, element := range []string{"P::two", "P::Two::a", "P::Three::c"} {
			resp, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: hash, ElementId: element})
			if err != nil || resp.Error != "" || len(resp.Properties) == 0 {
				t.Errorf("GetElementProperties(%s): %v %q, %d properties", element, err, resp.GetError(), len(resp.GetProperties()))
			}
		}
	})
	t.Run("an unrelated read after the rings", func(t *testing.T) {
		resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{ModelHash: hash, Expression: "1 + 2"})
		if err != nil || resp.Error != "" || resp.Result.GetIntValue() != 3 {
			t.Errorf("Evaluate(1 + 2) = %v, %v %q; want 3", resp.GetResult(), err, resp.GetError())
		}
	})
}

const valueRingModel = `package P {
	part def Node;
	part def Two {
		part a : Node [*] = b;
		part b : Node [*] = a;
	}
	part def Three {
		part a : Node [*] = b;
		part b : Node [*] = c;
		part c : Node [*] = a;
	}
	part two : Two;
	part three : Three;
}`
