package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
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

const sweepPosedFrameModel = `
package Frames {
  private import ScalarValues::*;
  private import ISQ::*;
  private import SI::*;
  private import MeasurementReferences::*;
  private import SpatialItems::*;
  attribute datum : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
  attribute posed : CartesianSpatial3dCoordinateFrame {
    :>> mRefs = (mm, mm, mm);
    :>> transformation : TranslationRotationSequence {
      :>> source = datum;
      :>> elements = (new Translation((10.0, 0.0, 0.0) [datum]), new Rotation((0.0, 0.0, 1.0) [datum], 180 ['°']));
    }
  }
  part def Wheel;
  part def Vehicle { attribute body : CoordinateFrame; part wheel : Wheel; }
  part vehicle : Vehicle { :>> body = posed; }
  analysis def Weigh { subject v : Vehicle; in x : Real; return : Real = x; }
}
`

// A row that returns no frame still reports the frames its objects' features name,
// and every object's reached_by names the holder in its own row.
func TestRunSweepGraphReferencesResolve(t *testing.T) {
	srv := mustNewService(t, 8)
	hash := mustParse(t, srv, sweepPosedFrameModel)
	resp, err := srv.RunSweep(context.Background(), &pb.RunSweepRequest{
		ModelHash:       hash,
		SymbolId:        "Frames::Weigh",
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
	reported := map[int64]*pb.Instance{}
	for _, inst := range resp.Instances {
		reported[inst.Id] = inst
	}
	frames, reached := 0, 0
	for _, inst := range resp.Instances {
		for name, fv := range inst.FeatureValues {
			for _, val := range append([]*pb.Value{fv.Value}, fv.Values...) {
				for _, id := range frameObjectIDs(val) {
					if *id == 0 {
						continue
					}
					frames++
					if reported[*id] == nil {
						t.Errorf("instance %d: %s names frame object %d, which is not among the response's instances", inst.Id, name, *id)
					}
				}
			}
		}
		reach := inst.ReachedBy
		if reach == nil {
			continue
		}
		reached++
		holder := reported[reach.InstanceId]
		if holder == nil {
			t.Errorf("instance %d: holder %d is not among the response's instances", inst.Id, reach.InstanceId)
			continue
		}
		fv := holder.FeatureValues[reach.FeatureName]
		holds := false
		for _, val := range append([]*pb.Value{fv.GetValue()}, fv.GetValues()...) {
			holds = holds || val.GetInstanceId() == inst.Id
		}
		if !holds {
			t.Errorf("instance %d: holder %d does not hold it under %s", inst.Id, reach.InstanceId, reach.FeatureName)
		}
	}
	if frames == 0 || reached == 0 {
		t.Errorf("the graph names %d frame objects and %d held objects, want some of each", frames, reached)
	}
}
