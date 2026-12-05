package grpc

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const unitSystemModel = `package U {
	private import SI::*;
	private import USCustomaryUnits::*;
	attribute sum = 1 ['in'] + 25.4 [mm];
	attribute area = 2 ['in'] * 3 ['in'];
}`

func parseUnitSystemModel(t *testing.T, srv *Service) string {
	t.Helper()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: unitSystemModel},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return parsed.ModelHash
}

// EvaluateRequest.unit_system reports a computed quantity in the system named and the answer
// names it; unset, the result is in the unit its operation gives and the answer names none.
func TestEvaluateUnitSystem(t *testing.T) {
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, tc := range []struct{ expression, system, unit string }{
		{"U::sum", "", "'in'"},
		{"U::sum", "si", "SI::m"},
		{"U::sum", "us-customary", "USCustomaryUnits::ft"},
		{"U::area", "", "SI::'m²'"},
		{"U::area", "si", "SI::'m²'"},
		{"U::area", "us-customary", "USCustomaryUnits::'ft²'"},
	} {
		resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: tc.expression, UnitSystem: tc.system})
		if err != nil || resp.Error != "" {
			t.Fatalf("Evaluate(%s, %q): %v %s", tc.expression, tc.system, err, resp.GetError())
		}
		if got := resp.Result.GetQuantity().GetUnit(); got != tc.unit {
			t.Errorf("Evaluate(%s, %q) is in %s, want %s", tc.expression, tc.system, got, tc.unit)
		}
		if resp.UnitSystem != tc.system {
			t.Errorf("Evaluate(%s, %q) names the unit system %q", tc.expression, tc.system, resp.UnitSystem)
		}
	}
}

// TestGRPCRobustnessEvaluateUnitSystem: a unit system the service does not know is an invalid
// argument, and a service without the capability refuses the field rather than ignoring it.
func TestGRPCRobustnessEvaluateUnitSystem(t *testing.T) {
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, name := range []string{"imperial", " ", "SI "} {
		_, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "U::sum", UnitSystem: name})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("unit_system %q: %v, want INVALID_ARGUMENT", name, err)
		}
	}
	old := mustNewServiceWithout(t, CapabilityEvaluateUnitSystem)
	oldHash := parseUnitSystemModel(t, old)
	if _, err := old.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: oldHash, Expression: "U::sum", UnitSystem: "si"}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("without the capability: %v, want UNIMPLEMENTED", err)
	}
	if resp, err := old.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: oldHash, Expression: "U::sum"}); err != nil || resp.Error != "" {
		t.Errorf("without the capability, no unit system asked: %v %s", err, resp.GetError())
	}
}
