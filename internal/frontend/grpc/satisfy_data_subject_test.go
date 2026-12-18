package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// dataSubjectSatisfyModel satisfies a requirement by an attribute's values, one holding and one not.
const dataSubjectSatisfyModel = `package Tpm {
	private import ScalarValues::*;
	requirement def MassLimit { subject mass : Real; require constraint { mass <= 12.0 } }
	requirement light : MassLimit;
	part lidar { attribute massKg : Real = 11.4; }
	part heavy { attribute massKg : Real = 20.0; }
	satisfy light by lidar.massKg;
	satisfy light by heavy.massKg;
}`

// TestVerifySatisfactionByDataValues checks that VerifySatisfaction decides a
// satisfaction by an attribute's values and reports it about no object.
func TestVerifySatisfactionByDataValues(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustVerifyModel(t, srv, dataSubjectSatisfyModel, "data-subject-satisfy")
	for _, question := range []string{"", questionHolds} {
		resp, err := srv.VerifySatisfaction(context.Background(), &pb.VerifySatisfactionRequest{ModelHash: hash, Question: question})
		if err != nil || resp.Error != "" {
			t.Fatalf("VerifySatisfaction(%q): %v %q", question, err, resp.GetError())
		}
		want := map[string]string{
			"satisfy light by lidar.massKg": statusHolds,
			"satisfy light by heavy.massKg": statusViolated,
		}
		if len(resp.Verdicts) != len(want) {
			t.Fatalf("question %q: verdicts = %v, want %d", question, resp.Verdicts, len(want))
		}
		for _, v := range resp.Verdicts {
			if v.Status != want[v.Element] || v.RequirementId != "Tpm::light" {
				t.Errorf("question %q: verdict = %v, want %s of Tpm::light", question, v, want[v.Element])
			}
			if question == "" && (v.InstanceId != 0 || v.Error != "") {
				t.Errorf("verdict = %v, want one about no object", v)
			}
		}
	}
}
