package grpc

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
)

// graphReferencesModel holds frames and a function in features alone: a posed frame
// with a transformation, a second frame, and a calc read off another object.
const graphReferencesModel = `
package Refs {
  private import ScalarValues::*;
  private import ISQ::*;
  private import SI::*;
  private import MeasurementReferences::*;
  private import SpatialItems::*;
  private import RandomFunctions::*;
  attribute datum : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
  attribute auxFrame : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
  attribute posed : CartesianSpatial3dCoordinateFrame {
    :>> mRefs = (mm, mm, mm);
    :>> transformation : TranslationRotationSequence {
      :>> source = datum;
      :>> elements = (new Translation((10.0, 0.0, 0.0) [datum]), new Rotation((0.0, 0.0, 1.0) [datum], 180 ['°']));
    }
  }
  part def Holder {
    attribute k : Real = 2.0;
    calc scale { in v : Real[1]; return : Real = v * k; }
  }
  part globalHolder : Holder;
  part def Wheel;
  part def Vehicle {
    attribute body : CoordinateFrame;
    attribute aux : CoordinateFrame;
    attribute fn = globalHolder.scale;
    attribute t : Real;
    part wheel : Wheel;
    action settle { first start; then assign t := uniform(1.0, 5.0); then done; }
  }
  part vehicle : Vehicle { :>> body = posed; :>> aux = auxFrame; }
  analysis def Weigh { subject v : Vehicle; in x : Real; return : Real = x; }
  analysis def Pose { subject v : Vehicle; in x : Real; return : CoordinateFrame = v.body; }
  analysis def Mc :> Simulation::MonteCarlo {
    subject analysed : Vehicle;
    perform action run ::> analysed.settle;
    attribute :>> observed : Real = analysed.t;
    return Mean : Real = mean;
  }
  action def Drive { part target : Vehicle { :>> body = posed; :>> aux = auxFrame; } perform action run ::> target.settle; }
}
`

// Every object a listed instance names is listed too: the frames, transformations
// and steps of a frame-valued feature, a function's own object, and its holder.
func TestGraphReferencesResolve(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 8)
	hash := mustParse(t, srv, graphReferencesModel)
	sweep := func(symbol string) *pb.RunSweepRequest {
		return &pb.RunSweepRequest{
			ModelHash:       hash,
			SymbolId:        symbol,
			SubjectSymbolId: "Refs::vehicle",
			Ranges: []*pb.SweepRange{{
				Parameter: "x",
				Start:     realValue(1),
				End:       realValue(2),
				Step:      realValue(1),
			}},
		}
	}
	cases := []struct {
		name string
		call func() ([]*pb.Instance, string, error)
	}{
		{"RunSweep returning no frame", func() ([]*pb.Instance, string, error) {
			resp, err := srv.RunSweep(ctx, sweep("Refs::Weigh"))
			return resp.GetInstances(), resp.GetError(), err
		}},
		{"RunSweep returning one of two frames", func() ([]*pb.Instance, string, error) {
			resp, err := srv.RunSweep(ctx, sweep("Refs::Pose"))
			return resp.GetInstances(), resp.GetError(), err
		}},
		{"RunAnalysis", func() ([]*pb.Instance, string, error) {
			resp, err := srv.RunAnalysis(ctx, &pb.RunAnalysisRequest{
				ModelHash: hash, SymbolId: "Refs::Weigh", SubjectSymbolId: "Refs::vehicle", Arguments: []*pb.Value{realValue(1)},
			})
			return resp.GetInstances(), resp.GetError(), err
		}},
		{"RunRuns", func() ([]*pb.Instance, string, error) {
			resp, err := srv.RunRuns(ctx, &pb.RunRunsRequest{
				ModelHash: hash, AnalysisSymbolId: "Refs::Mc", SubjectSymbolId: "Refs::vehicle", Runs: 2, Seed: seedOf(3),
			})
			return resp.GetInstances(), resp.GetError() + resp.GetUnconcluded(), err
		}},
		{"CompareResults", func() ([]*pb.Instance, string, error) {
			seed := uint64(7)
			resp, err := srv.CompareResults(ctx, &pb.CompareResultsRequest{ModelHash: hash, Seed: &seed, Results: `{"source":"refs.xmi","configurations":[
 {"id":"_c","name":"Refs::Drive","runs":2,"target":"target","behavior":"run","observables":["t"],"snapshots":[{"id":"_s","values":{"t":2.0}}]}]}`})
			var instances []*pb.Instance
			for _, c := range resp.GetConfigurations() {
				instances = append(instances, c.Instances...)
			}
			return instances, resp.GetError(), err
		}},
		{"Instantiate", func() ([]*pb.Instance, string, error) {
			resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Refs::vehicle"})
			return resp.GetInstances(), resp.GetError(), err
		}},
		{"GetInstance", func() ([]*pb.Instance, string, error) {
			made, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Refs::vehicle"})
			if err != nil || made.GetError() != "" {
				return nil, made.GetError(), err
			}
			resp, err := srv.GetInstance(ctx, &pb.GetInstanceRequest{
				ModelHash: hash, Object: &pb.DocumentObject{InstanceId: made.Instance.Id},
			})
			return resp.GetInstances(), resp.GetError(), err
		}},
		{"ValidateInstance", func() ([]*pb.Instance, string, error) {
			resp, err := srv.ValidateInstance(ctx, &pb.ValidateInstanceRequest{ModelHash: hash, SymbolId: "Refs::vehicle"})
			return resp.GetInstances(), resp.GetError(), err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			instances, msg, err := tc.call()
			if err != nil || msg != "" {
				t.Fatalf("the call failed: %q, %v", msg, err)
			}
			named, reached := graphReferencesResolve(t, instances)
			if named == 0 || reached == 0 {
				t.Errorf("the graph names %d objects and holds %d, want some of each", named, reached)
			}
		})
	}
}

// The path an instance is reached by fetches that instance, through a frame- or
// function-valued feature as through any other.
func TestGraphPathsFetchTheirObjects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 8)
	hash := mustParse(t, srv, graphReferencesModel)
	made, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Refs::vehicle"})
	if err != nil || made.GetError() != "" {
		t.Fatalf("Instantiate = %q, %v", made.GetError(), err)
	}
	fetched := 0
	for _, inst := range made.Instances {
		if inst.ReachedBy == nil {
			continue
		}
		fetched++
		path := fmt.Sprintf("#%d.%s", made.Instance.Id, inst.ReachedBy.Path)
		got, err := srv.GetInstance(ctx, &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{Path: path}})
		if err != nil || got.GetError() != "" {
			t.Errorf("GetInstance(%s) = %q, %v, want instance %d", path, got.GetError(), err, inst.Id)
			continue
		}
		if got.Instance.GetId() != inst.Id {
			t.Errorf("GetInstance(%s) answered instance %d, want %d", path, got.Instance.GetId(), inst.Id)
		}
	}
	if fetched < 8 {
		t.Errorf("fetched %d held objects, want the frames, steps, function holder and parts", fetched)
	}
}

// graphReferencesResolve reports every object the instances name or are held by
// that is not among them, and counts the objects named and the objects held.
func graphReferencesResolve(t *testing.T, instances []*pb.Instance) (named, reached int) {
	t.Helper()
	listed := map[int64]*pb.Instance{}
	for _, inst := range instances {
		if listed[inst.Id] != nil {
			t.Errorf("instance %d is listed twice", inst.Id)
		}
		listed[inst.Id] = inst
	}
	for _, inst := range instances {
		for name, fv := range inst.FeatureValues {
			for _, val := range append([]*pb.Value{fv.Value}, fv.Values...) {
				for _, id := range namedObjectIDs(val) {
					named++
					if listed[id] == nil {
						t.Errorf("instance %d: %s names object %d, which is not among the instances", inst.Id, name, id)
					}
				}
			}
		}
		reach := inst.ReachedBy
		if reach == nil {
			continue
		}
		reached++
		holder := listed[reach.InstanceId]
		if holder == nil {
			t.Errorf("instance %d: holder %d is not among the instances", inst.Id, reach.InstanceId)
			continue
		}
		fv := holder.FeatureValues[reach.FeatureName]
		holds := false
		for _, val := range append([]*pb.Value{fv.GetValue()}, fv.GetValues()...) {
			for _, id := range namedObjectIDs(val) {
				holds = holds || id == inst.Id
			}
		}
		if !holds {
			t.Errorf("instance %d: holder %d does not hold it under %s", inst.Id, reach.InstanceId, reach.FeatureName)
		}
	}
	return named, reached
}

// namedObjectIDs are the objects v names: the one it is, a function's own, a
// frame's, and those within what it holds.
func namedObjectIDs(v *pb.Value) []int64 {
	var ids []int64
	add := func(id int64) {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	add(v.GetInstanceId())
	add(v.GetFunction().GetSelfId())
	for _, id := range protoconv.CoordinateObjectIDs(v) {
		add(*id)
	}
	for _, nested := range protoconv.NestedValues(v) {
		ids = append(ids, namedObjectIDs(nested)...)
	}
	return ids
}
