//go:build review_repro

package repro

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

const sweepFrameModel = `
package Frames {
  private import ScalarValues::*;
  private import ISQ::*;
  private import SI::*;
  private import MeasurementReferences::*;
  private import SpatialItems::*;
  attribute datum : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
  part def Wheel;
  part def Vehicle { attribute body : CoordinateFrame; part wheel : Wheel; }
  part vehicle : Vehicle { :>> body = datum; }
  analysis def Move { subject v : Vehicle; in x : Real; return : CoordinateFrame = v.body; }
}
`

// Each sweep row has its own runtime whose object ids restart at 1, so row 1's
// coordinate-frame instance_id must be renumbered and every instance_id a row's
// value carries should resolve in RunSweepResponse.instances. Row IDs and frame
// IDs are not renumbered, and frame objects are omitted from instances.
func TestRunSweepRenumbersCoordinateFrameInstanceID(t *testing.T) {
	srv, err := grpc.NewService(8, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: sweepFrameModel}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range parsed.Diagnostics {
		if d.Severity == "error" {
			t.Fatalf("parse diag: %s", d.Message)
		}
	}
	resp, err := srv.RunSweep(context.Background(), &pb.RunSweepRequest{
		ModelHash:       parsed.ModelHash,
		SymbolId:        "Frames::Move",
		SubjectSymbolId: "Frames::vehicle",
		Ranges: []*pb.SweepRange{{
			Parameter: "x",
			Start:     &pb.Value{Kind: &pb.Value_RealValue{RealValue: 1}},
			End:       &pb.Value{Kind: &pb.Value_RealValue{RealValue: 2}},
			Step:      &pb.Value{Kind: &pb.Value_RealValue{RealValue: 1}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Error != "" {
		t.Fatalf("RunSweep: %s", resp.Error)
	}
	if len(resp.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(resp.Rows))
	}
	seen := map[int64]bool{}
	for i, row := range resp.Rows {
		if row.GetError() != "" {
			t.Fatalf("row %d error: %s", i, row.GetError())
		}
		for _, out := range row.Outputs {
			walkFrames(out.GetValue(), func(f *pb.CoordinateFrame) {
				t.Logf("row %d frame %s instance_id=%d reported instances=%v", i, f.GetName(), f.InstanceId, instanceIDs(resp.Instances))
				if f.InstanceId > 0 && !hasInstance(resp.Instances, f.InstanceId) {
					t.Errorf("row %d frame instance_id=%d does not resolve in response.instances %v", i, f.InstanceId, instanceIDs(resp.Instances))
				}
				if prev, ok := seen[f.InstanceId]; ok && prev && i != 0 {
					t.Errorf("row %d reuses frame instance_id=%d from an earlier row's context", i, f.InstanceId)
				}
				seen[f.InstanceId] = true
			})
		}
	}
}

func walkFrames(v *pb.Value, fn func(*pb.CoordinateFrame)) {
	if v == nil {
		return
	}
	switch k := v.GetKind().(type) {
	case *pb.Value_CoordinateFrame:
		if k.CoordinateFrame != nil {
			fn(k.CoordinateFrame)
			if t := k.CoordinateFrame.Transformation; t != nil {
				if t.Source != nil {
					fn(t.Source)
				}
				if t.Target != nil {
					fn(t.Target)
				}
			}
		}
	case *pb.Value_CoordinateTransformation:
		if t := k.CoordinateTransformation; t != nil {
			if t.Source != nil {
				fn(t.Source)
			}
			if t.Target != nil {
				fn(t.Target)
			}
		}
	case *pb.Value_Sequence:
		for _, e := range k.Sequence.GetElements() {
			walkFrames(e, fn)
		}
	case *pb.Value_Array:
		for _, e := range k.Array.GetElements() {
			walkFrames(e, fn)
		}
	case *pb.Value_Vector:
		for _, e := range k.Vector.GetComponents() {
			walkFrames(e, fn)
		}
	}
}

func instanceIDs(insts []*pb.Instance) []int64 {
	var ids []int64
	for _, in := range insts {
		ids = append(ids, in.Id)
	}
	return ids
}
func hasInstance(insts []*pb.Instance, id int64) bool {
	for _, in := range insts {
		if in.Id == id {
			return true
		}
	}
	return false
}
