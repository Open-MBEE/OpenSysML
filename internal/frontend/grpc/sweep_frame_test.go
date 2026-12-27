package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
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

// Each row's context numbers its objects from 1, so the object a row's frame was
// read from is renumbered with the row and reported among the response's instances.
func TestRunSweepFrameObjectsResolveInInstances(t *testing.T) {
	srv := mustNewService(t, 8)
	hash := mustParse(t, srv, sweepFrameModel)
	resp, err := srv.RunSweep(context.Background(), &pb.RunSweepRequest{
		ModelHash:       hash,
		SymbolId:        "Frames::Move",
		SubjectSymbolId: "Frames::vehicle",
		Ranges: []*pb.SweepRange{{
			Parameter: "x",
			Start:     &pb.Value{Kind: &pb.Value_RealValue{RealValue: 1}},
			End:       &pb.Value{Kind: &pb.Value_RealValue{RealValue: 2}},
			Step:      &pb.Value{Kind: &pb.Value_RealValue{RealValue: 1}},
		}},
	})
	if err != nil || resp.Error != "" {
		t.Fatalf("RunSweep = %v, %v", resp.GetError(), err)
	}
	if len(resp.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(resp.Rows))
	}
	reported := map[int64]int{}
	for _, inst := range resp.Instances {
		reported[inst.Id]++
	}
	for id, n := range reported {
		if n != 1 {
			t.Errorf("instance %d is reported %d times", id, n)
		}
	}
	rowOf := map[int64]int{}
	for i, row := range resp.Rows {
		if row.GetError() != "" {
			t.Fatalf("row %d: %s", i, row.GetError())
		}
		frames := 0
		for _, out := range row.Outputs {
			for _, id := range frameObjectIDs(out.GetValue()) {
				if *id == 0 {
					continue
				}
				frames++
				if reported[*id] == 0 {
					t.Errorf("row %d: frame object %d is not among the response's instances", i, *id)
				}
				if earlier, ok := rowOf[*id]; ok && earlier != i {
					t.Errorf("row %d: frame object %d is row %d's", i, *id, earlier)
				}
				rowOf[*id] = i
			}
		}
		if frames == 0 {
			t.Errorf("row %d names no frame object", i)
		}
	}
}

// frameObjectIDs are the frame objects v names, itself or within what it holds.
func frameObjectIDs(v *pb.Value) []*int64 {
	ids := protoconv.CoordinateObjectIDs(v)
	for _, nested := range protoconv.NestedValues(v) {
		ids = append(ids, frameObjectIDs(nested)...)
	}
	return ids
}
