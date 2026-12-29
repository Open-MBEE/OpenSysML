//go:build review_repro

package repro

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

func newSvc(t *testing.T) (*grpc.Service, string) {
	t.Helper()
	srv, err := grpc.NewService(8, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	resp, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: "package P { part def A; part a : A; attribute x : ScalarValues::Real = 1; }"}})
	if err != nil {
		t.Fatal(err)
	}
	return srv, resp.ModelHash
}

// A pre-cancelled Evaluate still evaluates the expression and returns its value.
func TestCanceledEvaluateStillRuns(t *testing.T) {
	srv, hash := newSvc(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := srv.Evaluate(ctx, &pb.EvaluateRequest{ModelHash: hash, Expression: "P::x + 1"})
	if err == nil {
		t.Errorf("pre-canceled Evaluate returned response %v, want cancellation error", resp)
	}
}

// A pre-cancelled GetSymbol still answers the symbol.
func TestCanceledGetSymbolStillAnswers(t *testing.T) {
	srv, hash := newSvc(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: hash, SymbolId: "P::A"})
	if err == nil && resp.GetSymbol() != nil {
		t.Errorf("pre-canceled GetSymbol returned symbol %v, want cancellation error", resp.GetSymbol().GetId())
	}
}

// Pre-cancelled GetDiagnostics and ApplyEdits also return success.
func TestCanceledGetDiagnosticsAndApplyEditsStillRun(t *testing.T) {
	srv, hash := newSvc(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	diags, err := srv.GetDiagnostics(ctx, &pb.DiagnosticsRequest{ModelHash: hash})
	if err == nil {
		t.Errorf("pre-canceled GetDiagnostics returned %d diagnostics, want cancellation error", len(diags.GetDiagnostics()))
	}
	_, err = srv.ApplyEdits(ctx, &pb.ApplyEditsRequest{
		ModelHash: hash,
		Operations: []*pb.EditOperation{{
			Operation: &pb.EditOperation_Rename{Rename: &pb.RenameEdit{Target: "P::A", NewName: "B"}},
		}},
	})
	if err == nil {
		t.Errorf("pre-canceled ApplyEdits returned success, want cancellation error")
	}
}

// ImportData maps an expired deadline to CodeCanceled instead of CodeDeadlineExceeded.
func TestImportDataDeadlineMapsToCanceled(t *testing.T) {
	srv, hash := newSvc(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := srv.ImportData(ctx, &pb.ImportDataRequest{
		ModelHash: hash,
		Imports: []*pb.DataImport{{
			Name:    "data.csv",
			Content: "element,feature,value\nP::a,x,2\n",
		}},
	})
	if err == nil {
		t.Fatalf("ImportData with expired deadline returned nil error")
	}
	t.Logf("deadline error: code=%v err=%v", connect.CodeOf(err), err)
	if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Errorf("deadline error code = %v, want DeadlineExceeded (err=%v, errors.Is(DeadlineExceeded)=%v)", connect.CodeOf(err), err, errors.Is(err, context.DeadlineExceeded))
	}
}

// A pre-cancelled ListEngines still lists engines and returns success.
func TestCanceledListEnginesStillAnswers(t *testing.T) {
	srv := mustNewServiceForProbe(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := srv.ListEngines(ctx, &pb.ListEnginesRequest{})
	if err == nil {
		t.Errorf("pre-canceled ListEngines returned %d engines, want cancellation error", len(resp.GetEngines()))
	}
}

func mustNewServiceForProbe(t *testing.T) *grpc.Service {
	t.Helper()
	srv, err := grpc.NewService(8, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

// SelfCheck also maps an expired deadline to CodeCanceled instead of
// CodeDeadlineExceeded (and runs the check before looking at ctx).
func TestSelfCheckDeadlineMapsToCanceled(t *testing.T) {
	srv, hash := newSvc(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	resp, err := srv.SelfCheck(ctx, &pb.SelfCheckRequest{ModelHash: hash})
	if err == nil {
		t.Fatalf("SelfCheck with expired deadline returned response %v, want error", resp)
	}
	t.Logf("SelfCheck deadline error: code=%v err=%v", connect.CodeOf(err), err)
	if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Errorf("SelfCheck deadline error code = %v, want DeadlineExceeded (err=%v)", connect.CodeOf(err), err)
	}
}
