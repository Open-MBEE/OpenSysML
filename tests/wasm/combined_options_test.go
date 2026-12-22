package wasm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const combinedOptionsModel = `
package Options {
  private import ScalarValues::*;
  private import RandomFunctions::*;
  action draw { out value : Real = uniform(0.0, 1.0); }
  action delayed {
    first start;
    then action wait accept after 5 [SI::s];
    then done;
  }
  state Sample {
    attribute value : Real = 0.0;
    entry; then armed;
    state armed;
    transition armed then done accept after 3 [SI::s] do assign value := uniform(0.0, 1.0);
  }
  state Timer {
    attribute fired : Boolean = false;
    entry; then armed;
    state armed;
    transition armed then done accept after 3 [SI::s] do assign fired := true;
  }
  state def Misspelled {
    entry; then a;
    state a; state b;
    transition first a when Pnig then b;
  }
  state def Controller parallel {
    state sensing {
      entry; then monitoring;
      state monitoring parallel {
        state read { entry; then idle; state idle; }
        state write { entry; then waiting; state waiting; }
      }
    }
    state steering { entry; then straight; state straight; }
  }
  attribute rounded : Real = 0.1;
  enum def Color;
}
`

func TestCombinedWasmOptions(t *testing.T) {
	requireNode(t)
	ctx := context.Background()
	svc, err := grpc.NewService(16, versionStamp)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := svc.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: combinedOptionsModel}})
	if err != nil {
		t.Fatal(err)
	}

	type request struct {
		Name   string
		Method string
		Fields string
	}
	var requests []request
	add := func(name, method, fields string) {
		requests = append(requests, request{name, method, fields})
	}
	for _, tc := range []struct{ name, fields string }{
		{"seed_zero", `"seed":"0"`},
		{"seed_uint64", `"seed":"18446744073709551615"`},
		{"seed_number", `"seed":7`},
		{"seed_decimal", `"seed":7.0`},
		{"seed_exponent", `"seed":1e3`},
		{"seed_uint64_exponent", `"seed":184467440737095516150e-1`},
		{"draws_min", `"draws":"min"`},
		{"draws_max", `"draws":"max"`},
		{"invalid_draws", `"draws":"unknown"`},
		{"invalid_clock_step", `"clockStep":-1`},
	} {
		add("action_"+tc.name, "ExecuteAction", `"actionSymbolId":"Options::draw",`+tc.fields)
		add("state_"+tc.name, "ExecuteState", `"stateMachineSymbolId":"Options::Sample","advance":3,`+tc.fields)
	}
	add("action_default_clock", "ExecuteAction", `"actionSymbolId":"Options::delayed"`)
	add("action_clock_step", "ExecuteAction", `"actionSymbolId":"Options::delayed","clockStep":4`)
	add("state_default_clock", "ExecuteState", `"stateMachineSymbolId":"Options::Timer","advance":3`)
	add("state_clock_step", "ExecuteState", `"stateMachineSymbolId":"Options::Timer","advance":3,"clockStep":4`)
	add("action_quoted_clock_step", "ExecuteAction", `"actionSymbolId":"Options::delayed","clockStep":"4"`)
	add("state_quoted_clock_step", "ExecuteState", `"stateMachineSymbolId":"Options::Timer","advance":3,"clockStep":"4"`)
	add("render_parallel_states", "RenderView", `"view":"#state:Options::Controller"`)
	add("diagnostics_default", "GetDiagnostics", "")
	add("diagnostics_enable_lint", "GetDiagnostics", `"enableLint":["rounded-real-literal","empty-enum"]`)
	add("diagnostics_disable_lint", "GetDiagnostics", `"disableLint":["undeclared-signal"]`)
	add("diagnostics_disable_wins", "GetDiagnostics", `"enableLint":["rounded-real-literal"],"disableLint":["rounded-real-literal"]`)
	add("diagnostics_unknown_lint", "GetDiagnostics", `"enableLint":["unknown"]`)
	add("diagnostics_default_after_selection", "GetDiagnostics", "")

	batch, err := json.Marshal(requests)
	if err != nil {
		t.Fatal(err)
	}
	binary := linkCommand(t, wasmTarget{name: "js", goos: "js"}, "sysml-wasm")
	out := nodeRun(t, fixture(t, "combined.mjs"), wasmExecJS(t), binary, combinedOptionsModel, string(batch))
	answers := make(map[string]string)
	for _, line := range strings.Split(out.output, "\n") {
		name, body, _ := strings.Cut(line, " ")
		answers[name] = body
	}
	for _, req := range requests {
		t.Run(req.Name, func(t *testing.T) {
			params := fmt.Sprintf(`{"modelHash":%q`, parsed.ModelHash)
			if req.Fields != "" {
				params += "," + req.Fields
			}
			params += "}"
			var want proto.Message
			var err error
			switch req.Method {
			case "ExecuteAction":
				resp, callErr := svc.ExecuteAction(ctx, mustUnmarshal[pb.ExecuteActionRequest](t, params))
				want, err = resp, callErr
				if resp.GetError() != "" {
					t.Fatalf("service action did not run: %s", resp.GetError())
				}
			case "ExecuteState":
				resp, callErr := svc.ExecuteState(ctx, mustUnmarshal[pb.ExecuteStateRequest](t, params))
				want, err = resp, callErr
				if resp.GetError() != "" {
					t.Fatalf("service state did not run: %s", resp.GetError())
				}
			case "GetDiagnostics":
				want, err = svc.GetDiagnostics(ctx, mustUnmarshal[pb.DiagnosticsRequest](t, params))
			case "RenderView":
				resp, callErr := svc.RenderView(ctx, mustUnmarshal[pb.RenderViewRequest](t, params))
				if callErr != nil {
					t.Fatalf("service RenderView: %v", callErr)
				}
				want = resp
			}
			var got struct {
				Result json.RawMessage
				Error  *struct {
					Code    uint32
					Message string
				}
			}
			if decodeErr := json.Unmarshal([]byte(answers[req.Name]), &got); decodeErr != nil {
				t.Fatalf("decoding wasm answer: %v\n%s", decodeErr, answers[req.Name])
			}
			if err != nil {
				if got.Error == nil || got.Error.Code != uint32(connect.CodeOf(err)) {
					t.Fatalf("wasm answer %s, want service status %v", answers[req.Name], err)
				}
				return
			}
			if got.Error != nil {
				t.Fatalf("wasm refused: %+v", got.Error)
			}
			if rendered, ok := want.(*pb.RenderViewResponse); ok {
				var wasmView pb.RenderViewResponse
				if err := protojson.Unmarshal(got.Result, &wasmView); err != nil {
					t.Fatal(err)
				}
				wantParallel := parallelStateNames(rendered)
				if !slices.Equal(wantParallel, []string{"Options::Controller", "monitoring"}) {
					t.Fatalf("service parallel states = %v, want Controller and monitoring", wantParallel)
				}
				if gotParallel := parallelStateNames(&wasmView); !slices.Equal(gotParallel, wantParallel) {
					t.Fatalf("wasm parallel states = %v, service = %v", gotParallel, wantParallel)
				}
				return
			}
			sameJSON(t, req.Name, mustMarshal(t, want), got.Result)
		})
	}
}

func parallelStateNames(view *pb.RenderViewResponse) []string {
	var names []string
	for _, node := range view.GetNodes() {
		if node.GetParallel() {
			names = append(names, node.GetName())
		}
	}
	return names
}
