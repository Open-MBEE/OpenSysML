package grpc

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
)

type orderMatrixStep struct {
	target  int    // index into created roots, or -1 to resolve by path from root 0
	subpath string // optional feature name on root 0 to target (e.g. "inner1")
	signal  string
	advance float64
}

type orderMatrixCheck struct {
	root      int    // index into created roots
	path      string // dot-separated path, supports [i] and "@nonroot.feat"
	wantCount int32
}

type orderMatrixCase struct {
	name    string
	content string
	roots   []string // qualified type names to instantiate before steps
	steps   []orderMatrixStep
	checks  []orderMatrixCheck
}

type rustOrderMatrixManifest struct {
	URL   string                  `json:"url"`
	Cases []rustOrderMatrixTarget `json:"cases"`
}

type rustOrderMatrixTarget struct {
	Name      string                 `json:"name"`
	ModelHash string                 `json:"model_hash"`
	RootIDs   []int64                `json:"root_ids"`
	Checks    []rustOrderMatrixCheck `json:"checks"`
}

type rustOrderMatrixCheck struct {
	Root      int    `json:"root"`
	Path      string `json:"path"`
	WantCount int32  `json:"want_count"`
}

func resolveOrderMatrixFeature(t *testing.T, resp *pb.GetInstanceResponse, path string) *pb.FeatureValue {
	t.Helper()
	byID := make(map[int64]*pb.Instance, len(resp.Instances)+1)
	if resp.Instance != nil {
		byID[resp.Instance.Id] = resp.Instance
	}
	for _, inst := range resp.Instances {
		byID[inst.Id] = inst
	}
	if strings.HasPrefix(path, "@nonroot.") {
		feat := strings.TrimPrefix(path, "@nonroot.")
		for _, inst := range resp.Instances {
			if resp.Instance != nil && inst.Id == resp.Instance.Id {
				continue
			}
			if fv, ok := inst.FeatureValues[feat]; ok {
				return fv
			}
		}
		t.Fatalf("path %q: no non-root instance with feature %q", path, feat)
	}
	cur := resp.Instance
	if cur == nil {
		t.Fatalf("path %q: nil root instance", path)
	}
	parts := strings.Split(path, ".")
	for i, part := range parts {
		name := part
		idx := -1
		if open := strings.IndexByte(part, '['); open >= 0 && strings.HasSuffix(part, "]") {
			name = part[:open]
			parsedIdx, err := strconv.Atoi(part[open+1 : len(part)-1])
			if err != nil {
				t.Fatalf("path %q: invalid index in %q: %v", path, part, err)
			}
			idx = parsedIdx
		}
		fv, ok := cur.FeatureValues[name]
		if !ok {
			t.Fatalf("path %q: feature %q not found on instance %d (%s)", path, name, cur.Id, cur.TypeSymbolId)
		}
		if i == len(parts)-1 {
			return fv
		}
		var nextID int64
		if idx >= 0 {
			if idx >= len(fv.Values) {
				t.Fatalf("path %q: index %d out of range for %q (len=%d)", path, idx, name, len(fv.Values))
			}
			nextID = fv.Values[idx].GetInstanceId()
		} else {
			nextID = fv.GetValue().GetInstanceId()
		}
		next, ok := byID[nextID]
		if !ok {
			t.Fatalf("path %q: target instance %d for %q not in graph", path, nextID, part)
		}
		cur = next
	}
	t.Fatalf("path %q: empty path", path)
	return nil
}

// TestOrderDependenceMatrix exercises every want-0 and want-1 order-dependence
// reproducer from the QA rounds (794f4b4f, 41257c03, 132ded6c) through Go
// Connect GetInstance (and through the Rust client when OPENSYSML_RUN_RUST_MATRIX=1).
func TestOrderDependenceMatrix(t *testing.T) {
	cases := []orderMatrixCase{
		{
			name: "same_named_child_and_pre_trigger_second_host",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Child { attribute x : Integer = 5; }
  part def Host {
    attribute x : Integer = 0;
    part child : Child;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "child.x", wantCount: 0},
				{root: 1, path: "x", wantCount: 0},
			},
		},
		{
			name: "qualified_host_write_with_machine_shadow",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    exhibit state machine {
      attribute x : Integer = 9;
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign Host::x := 1 then left;
      transition first split do assign Host::x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "@nonroot.x", wantCount: 0},
			},
		},
		{
			name: "machine_local_bare_write",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    exhibit state machine {
      attribute x : Integer = 9;
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign x := 1 then left;
      transition first split do assign x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 0},
				{root: 0, path: "@nonroot.x", wantCount: 1},
			},
		},
		{
			name: "derived_parent_from_child",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Worker {
    attribute x : Integer = 0;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
    }
  }
  part def Host {
    part worker : Worker;
    attribute x : Integer = worker.x + 1;
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: -1, subpath: "worker", signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "worker.x", wantCount: 1},
				{root: 0, path: "x", wantCount: 1},
			},
		},
		{
			name: "reassigned_reference_keeps_mark_on_written_target",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Target { attribute x : Integer = 0; }
  part def Host {
    part firstTarget : Target;
    part secondTarget : Target;
    ref part target : Target = firstTarget;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do action { assign target.x := 1; assign target := secondTarget; } then left;
      transition first split do action { assign target.x := 2; assign target := secondTarget; } then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "firstTarget.x", wantCount: 1},
				{root: 0, path: "secondTarget.x", wantCount: 0},
			},
		},
		{
			name: "competing_distinct_targets_mark_untaken_branch",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Worker { attribute x : Integer = 0; }
  part def Host {
    part a : Worker;
    part b : Worker;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign a.x := 1 then left;
      transition first split do assign b.x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "a.x", wantCount: 1},
				{root: 0, path: "b.x", wantCount: 1},
				{root: 1, path: "a.x", wantCount: 0},
				{root: 1, path: "b.x", wantCount: 0},
			},
		},
		{
			name: "earlier_assign_then_untaken_choice",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Step1;
  attribute def Step2;
  part def Host {
    attribute x : Integer = 0;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then s0;
      state s0; state s1; junction split; state left; state right;
      transition first s0 accept Step1 do assign this.x := 10 then s1;
      transition first s1 accept Step2 then split;
      transition first split do assign this.y := 1 then left;
      transition first split do assign this.x := 20 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Step1"},
				{target: 0, signal: "Test::Step2"},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "y", wantCount: 1},
			},
		},
		{
			name: "nested_owner_scoping",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Cell { attribute x : Integer = 0; }
  part def Inner {
    part cellA : Cell;
    part cellB : Cell;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign cellA.x := 1 then left;
      transition first split do assign cellB.x := 2 then right;
    }
  }
  part def Outer {
    part inner1 : Inner;
    part inner2 : Inner;
  }
}`,
			roots: []string{"Test::Outer"},
			steps: []orderMatrixStep{{target: -1, subpath: "inner1", signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "inner1.cellA.x", wantCount: 1},
				{root: 0, path: "inner1.cellB.x", wantCount: 1},
				{root: 0, path: "inner2.cellA.x", wantCount: 0},
				{root: 0, path: "inner2.cellB.x", wantCount: 0},
			},
		},
		{
			name: "indexed_collection_members",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Cell { attribute x : Integer = 0; }
  part def Host {
    part cells : Cell[2];
    ref part firstCell : Cell = cells#(1);
    attribute firstX : Integer = cells#(1).x;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign firstCell.x := 1 then left;
      transition first split do assign firstCell.x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "cells[0].x", wantCount: 1},
				{root: 0, path: "cells[1].x", wantCount: 0},
				{root: 0, path: "firstX", wantCount: 1},
				{root: 1, path: "cells[0].x", wantCount: 0},
				{root: 1, path: "cells[1].x", wantCount: 0},
				{root: 1, path: "firstX", wantCount: 0},
			},
		},
		{
			name: "qualified_sibling_derived_read_with_and_without_overwrite",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def SetB;
  part def Cell { attribute x : Integer = 0; }
  part def Host {
    part a : Cell;
    part b : Cell;
    attribute z : Integer = b.x + 1;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right; state done;
      transition first idle accept Go then split;
      transition first split do assign a.x := 1 then left;
      transition first split do assign a.x := 2 then right;
      transition first left accept SetB do assign b.x := 5 then done;
      transition first right accept SetB do assign b.x := 5 then done;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go"},
				{target: 0, signal: "Test::SetB"},
				{target: 1, signal: "Test::Go"},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "a.x", wantCount: 1},
				{root: 0, path: "b.x", wantCount: 0},
				{root: 0, path: "z", wantCount: 0},
				{root: 1, path: "a.x", wantCount: 1},
				{root: 1, path: "b.x", wantCount: 0},
				{root: 1, path: "z", wantCount: 0},
			},
		},
		{
			name: "deterministic_overwrite_via_alias_and_same_path",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def ResetAlias;
  attribute def ResetSame;
  part def Cell { attribute x : Integer = 0; }
  part def Host {
    part partA : Cell;
    ref part aliasA : Cell = partA;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right; state done;
      transition first idle accept Go then split;
      transition first split do assign partA.x := 1 then left;
      transition first split do assign partA.x := 2 then right;
      transition first left accept ResetAlias do action { assign aliasA.x := 5; assign y := partA.x; } then done;
      transition first right accept ResetAlias do action { assign aliasA.x := 5; assign y := partA.x; } then done;
      transition first left accept ResetSame do action { assign partA.x := 5; assign y := partA.x; } then done;
      transition first right accept ResetSame do action { assign partA.x := 5; assign y := partA.x; } then done;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go"},
				{target: 0, signal: "Test::ResetAlias"},
				{target: 1, signal: "Test::Go", advance: 1},
				{target: 1, signal: "Test::ResetSame"},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "partA.x", wantCount: 0},
				{root: 0, path: "y", wantCount: 0},
				{root: 1, path: "partA.x", wantCount: 0},
				{root: 1, path: "y", wantCount: 0},
			},
		},
		{
			name: "absent_optional_part_on_untaken_branch",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Worker { attribute x : Integer = 0; }
  part def Host {
    part a : Worker[0..1];
    part b : Worker;
    part c : Worker;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign b.x := 2 then left;
      transition first split do assign a.x := 1 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "b.x", wantCount: 1},
				{root: 0, path: "c.x", wantCount: 0},
			},
		},
		{
			name: "pure_constant_single_repeated_and_nested_calcs",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  calc def Double {
    in v : Integer;
    return : Integer = v * 2;
  }
  part def Host {
    attribute x : Integer = 0;
    attribute fixed : Integer = Double(5);
    attribute sumFixed : Integer = Double(5) + Double(6);
    attribute nestedFixed : Integer = Double(Double(5));
    attribute doubled : Integer = Double(x);
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host", "Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "fixed", wantCount: 0},
				{root: 0, path: "sumFixed", wantCount: 0},
				{root: 0, path: "nestedFixed", wantCount: 0},
				{root: 0, path: "doubled", wantCount: 1},
				{root: 1, path: "fixed", wantCount: 0},
				{root: 1, path: "sumFixed", wantCount: 0},
				{root: 1, path: "nestedFixed", wantCount: 0},
				{root: 1, path: "doubled", wantCount: 0},
			},
		},
		{
			name: "shared_junction_exit_not_branch_dependent",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute route : Integer = 0;
    attribute log : Integer = 0;
    exhibit state machine {
      entry; then idle;
      state idle { exit assign log := 1; }
      junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign route := 1 then left;
      transition first split do assign route := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "log", wantCount: 0},
				{root: 0, path: "route", wantCount: 1},
			},
		},
		{
			name: "inherited_calc_preserves_choice_dependency",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Host {
    attribute x : Integer = 0;
    calc def Read {
      return : Integer = x + 1;
    }
    calc def Inherit :> Read {}
    attribute y : Integer = Inherit();
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 0, path: "y", wantCount: 1},
			},
		},
		{
			name: "initial_state_entry_preserves_choice_dependency",
			content: `
package Test {
  private import ScalarValues::*;
  part def Host {
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then split;
      junction split;
      state left { entry assign y := 1; }
      state right { entry assign y := 2; }
      transition first split then left;
      transition first split then right;
    }
  }
}`,
			roots: []string{"Test::Host"},
			checks: []orderMatrixCheck{
				{root: 0, path: "y", wantCount: 1},
			},
		},
		{
			name: "redefined_part_preserves_branch_mark",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  part def Cell { attribute x : Integer = 0; }
  part def SubCell :> Cell {}
  part def Base {
    part child : Cell;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right;
      transition first idle accept Go then split;
      transition first split do assign child.x := 1 then left;
      transition first split do assign child.x := 2 then right;
    }
  }
  part def Host :> Base {
    part :>> child : SubCell;
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{{target: 0, signal: "Test::Go"}},
			checks: []orderMatrixCheck{
				{root: 0, path: "child.x", wantCount: 1},
			},
		},
		{
			name: "unrelated_instance_reset_preserves_later_read",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Step2;
  attribute def Step3;
  part def Worker {
    attribute x : Integer = 0;
    attribute spare : Integer = 0;
  }
  part def Host {
    part a : Worker;
    part b : Worker;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then s0;
      state s0; junction split; state s1a; state s1b; state s2; state done;
      transition first s0 accept Go then split;
      transition first split do assign a.x := 1 then s1a;
      transition first split do assign a.x := 2 then s1b;
      transition first s1a accept Step2 do assign b.x := 9 then s2;
      transition first s1b accept Step2 do assign b.x := 9 then s2;
      transition first s2 accept Step3 do assign y := a.x then done;
    }
  }
}`,
			roots: []string{"Test::Host"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go"},
				{target: 0, signal: "Test::Step2"},
				{target: 0, signal: "Test::Step3"},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "a.x", wantCount: 1},
				{root: 0, path: "b.x", wantCount: 0},
				{root: 0, path: "y", wantCount: 1},
			},
		},
		{
			name: "separate_worker_instance_reset_preserves_later_read",
			content: `
package Test {
  private import ScalarValues::*;
  attribute def Go;
  attribute def Reset;
  attribute def Read;
  part def Worker {
    attribute x : Integer = 0;
    attribute y : Integer = 0;
    exhibit state machine {
      entry; then idle;
      state idle; junction split; state left; state right; state done;
      transition first idle accept Go then split;
      transition first split do assign this.x := 1 then left;
      transition first split do assign this.x := 2 then right;
      transition first idle accept Reset do assign this.x := 9 then done;
      transition first left accept Read do assign this.y := this.x then done;
      transition first right accept Read do assign this.y := this.x then done;
    }
  }
}`,
			roots: []string{"Test::Worker", "Test::Worker"},
			steps: []orderMatrixStep{
				{target: 0, signal: "Test::Go"},
				{target: 1, signal: "Test::Reset"},
				{target: 0, signal: "Test::Read"},
			},
			checks: []orderMatrixCheck{
				{root: 0, path: "x", wantCount: 1},
				{root: 1, path: "x", wantCount: 0},
				{root: 0, path: "y", wantCount: 1},
			},
		},
	}

	srv := mustNewService(t, len(cases)+4)
	path, handler := protoconnect.NewSysMLServiceHandler(NewConnectAdapter(srv))
	mux := httptest.NewServer(handler)
	defer mux.Close()
	_ = path
	connectClient := protoconnect.NewSysMLServiceClient(mux.Client(), mux.URL)

	var manifest rustOrderMatrixManifest
	manifest.URL = mux.URL

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
				Source: &pb.ParseFileRequest_Content{Content: tc.content},
			})
			if err != nil {
				t.Fatalf("ParseFile failed: %v", err)
			}
			ss, err := srv.OpenSession(parsed.ModelHash)
			if err != nil {
				t.Fatalf("OpenSession failed: %v", err)
			}
			rootIDs := make([]int64, len(tc.roots))
			for i, sym := range tc.roots {
				id, err := ss.Instantiate(sym)
				if err != nil {
					t.Fatalf("Instantiate(%s) #%d failed: %v", sym, i, err)
				}
				rootIDs[i] = id
			}
			for _, step := range tc.steps {
				targetID := int64(0)
				if step.target >= 0 {
					targetID = rootIDs[step.target]
				} else {
					rootInst, err := ss.object(rootIDs[0])
					if err != nil {
						t.Fatalf("object(root 0) failed: %v", err)
					}
					g := srv.instanceGraphToProto(ss.rt, rootInst, ss.cached)
					targetID = g.Root.FeatureValues[step.subpath].GetValue().GetInstanceId()
					if targetID == 0 {
						t.Fatalf("subpath %q not found on root 0", step.subpath)
					}
				}
				acc, err := ss.Send(targetID, step.signal, nil)
				if err != nil || !acc.Accepted {
					t.Fatalf("Send(%d, %s) failed: acc=%+v err=%v", targetID, step.signal, acc, err)
				}
				if _, err := ss.Advance(step.advance); err != nil {
					t.Fatalf("Advance(%v) failed: %v", step.advance, err)
				}
			}

			// Expose the session's runtime population through Service.GetInstance
			// so Go Connect and Rust both fetch the exact post-run graph over the wire.
			held := srv.objects(ss.cached)
			held.rt = ss.rt
			for _, id := range rootIDs {
				inst, err := ss.object(id)
				if err != nil {
					t.Fatalf("object(%d) failed: %v", id, err)
				}
				held.displaced = append(held.displaced, inst)
			}

			// Fetch each root over Go Connect GetInstance and assert all checks.
			fetched := make(map[int]*pb.GetInstanceResponse, len(rootIDs))
			for i, id := range rootIDs {
				resp, err := connectClient.GetInstance(context.Background(), connect.NewRequest(&pb.GetInstanceRequest{
					ModelHash: parsed.ModelHash,
					Object:    &pb.DocumentObject{InstanceId: id},
				}))
				if err != nil {
					t.Fatalf("Go Connect GetInstance(root %d, id %d) failed: %v", i, id, err)
				}
				fetched[i] = resp.Msg
			}
			var rustChecks []rustOrderMatrixCheck
			for _, chk := range tc.checks {
				fv := resolveOrderMatrixFeature(t, fetched[chk.root], chk.path)
				if got := fv.GetOrderDependent(); got != chk.wantCount {
					t.Errorf("Go Connect root[%d].%s order_dependent = %d, want %d", chk.root, chk.path, got, chk.wantCount)
				}
				rustChecks = append(rustChecks, rustOrderMatrixCheck{
					Root:      chk.root,
					Path:      chk.path,
					WantCount: chk.wantCount,
				})
			}
			manifest.Cases = append(manifest.Cases, rustOrderMatrixTarget{
				Name:      tc.name,
				ModelHash: parsed.ModelHash,
				RootIDs:   rootIDs,
				Checks:    rustChecks,
			})
		})
	}

	if os.Getenv("OPENSYSML_RUN_RUST_MATRIX") == "1" {
		t.Run("rust_client_parity", func(t *testing.T) {
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatalf("marshal manifest: %v", err)
			}
			manifestPath := filepath.Join(t.TempDir(), "order_matrix_manifest.json")
			if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
				t.Fatalf("write manifest: %v", err)
			}
			repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
			if err != nil {
				t.Fatalf("repo root: %v", err)
			}
			cmd := exec.Command("cargo", "test",
				"--manifest-path", filepath.Join(repoRoot, "client", "rust", "Cargo.toml"),
				"-p", "opensysml",
				"--test", "parity",
				"order_dependence_matrix",
				"--", "--nocapture",
			)
			cmd.Env = append(os.Environ(), "OPENSYSML_ORDER_MATRIX_MANIFEST="+manifestPath)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Rust order_dependence_matrix failed: %v\n%s", err, out)
			}
		})
	}
}
