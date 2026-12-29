//go:build review_repro

package frontendcli_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/engines"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/core"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/sessiontools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	_ "github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext/notation"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/report/sarif"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/stdiorpc"
)

func newManager(t *testing.T, root string) *sessiontools.Manager {
	t.Helper()
	m, err := sessiontools.NewManager(root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Finding 1: replay schedules read any host file, bypassing the workspace root guard,
// and leak its first line through the parse error.
func TestReplayScheduleReadsFileOutsideWorkspaceRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOPSECRET first line\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newManager(t, root)
	_ = m.Use(context.Background(), "owner", "default", func(s *repl.Session) error {
		for _, line := range []string{"%replay " + secret, "%schedule replay:" + secret} {
			lines, _, err := s.RunCommand(line)
			if err != nil {
				t.Fatal(err)
			}
			if joined := strings.Join(lines, "\n"); strings.Contains(joined, "TOPSECRET") {
				t.Errorf("%s leaked a line of %s outside the workspace root: %s", line, secret, joined)
			}
		}
		return nil
	})
}

// Finding 2: relative paths in repl_command are resolved against the process cwd,
// not the workspace root, so %load/%save fail whenever cwd is not the root.
func TestReplCommandRelativePathResolvesAgainstWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package M { part def P; }"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newManager(t, root)
	_ = m.Use(context.Background(), "owner", "default", func(s *repl.Session) error {
		if _, _, err := s.RunCommand("%load model.sysml"); err != nil {
			t.Errorf("%%load model.sysml under workspace root %s failed: %v", root, err)
		}
		s.Submit("package N { part def Q; }")
		if lines, written, err := s.Save("out.sysml"); !written {
			t.Errorf("%%save out.sysml under workspace root %s did not write: %v %v", root, lines, err)
		}
		lines, _, err := s.RunCommand("%check-witness witness")
		if err != nil {
			t.Errorf("%%check-witness witness errored: %v", err)
		}
		if strings.Contains(strings.Join(lines, "\n"), "error:") {
			t.Errorf("%%check-witness witness under workspace root %s failed: %v", root, lines)
		}
		return nil
	})
}

// Finding 3: a Use queued behind a running call can acquire the session after Close
// starts and run, because Close sets closed only after taking the session lock.
func TestCloseRefusesQueuedUse(t *testing.T) {
	m := newManager(t, t.TempDir())
	started, release := make(chan struct{}), make(chan struct{})
	first := make(chan struct{})
	go func() {
		defer close(first)
		_ = m.Use(context.Background(), "owner", "default", func(s *repl.Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	secondEntered := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- m.Use(context.Background(), "owner", "default", func(s *repl.Session) error {
			close(secondEntered)
			return nil
		})
	}()
	time.Sleep(50 * time.Millisecond)

	closeDone := make(chan error, 1)
	go func() { closeDone <- m.Close("owner", "default") }()
	time.Sleep(50 * time.Millisecond)
	close(release)

	select {
	case <-secondEntered:
		t.Error("a queued Use ran after Close was called")
	case err := <-secondDone:
		if !errors.Is(err, sessiontools.ErrNoSession) {
			t.Errorf("queued Use returned %v, want ErrNoSession", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("queued Use did not finish")
	}
	<-first
	<-closeDone
}

// Finding 4: a Use waiting for a busy session ignores context cancellation.
func TestUseStopsWaitingWhenContextIsCanceled(t *testing.T) {
	m := newManager(t, t.TempDir())
	started, release := make(chan struct{}), make(chan struct{})
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_ = m.Use(context.Background(), "owner", "default", func(s *repl.Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- m.Use(ctx, "owner", "default", func(s *repl.Session) error { return nil })
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Use returned %v, want context.Canceled", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("Use kept waiting after its context was canceled")
	}
	close(release)
	<-firstDone
}

// Finding 5: engine calls ignore context cancellation.
func TestEngineEvaluateHonorsCanceledContext(t *testing.T) {
	e, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}
	body, err := e.Call(context.Background(), "ParseSources", []byte(
		`{"documents":[{"content":"package T { part def P { attribute a = 7; } }","name":"m.sysml"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		ModelHash string `json:"modelHash"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := e.Call(ctx, "Evaluate", []byte(`{"modelHash":"`+parsed.ModelHash+`","expression":"T::P::a"}`))
	if err == nil {
		t.Errorf("Evaluate with canceled context returned a result: %s", res)
	}
}

// Finding 5 (core half): core.Call ignores context cancellation too.
func TestCoreCallHonorsCanceledContext(t *testing.T) {
	c, err := core.New()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := c.Call(ctx, "ParseSources", []byte(
		`{"documents":[{"content":"package T { part def P; }","name":"m.sysml"}]}`))
	if err == nil {
		t.Errorf("core ParseSources with canceled context returned a result: %s", res)
	}
}

// Finding 6: stdiorpc.Serve does not return when its context is canceled while input stays open.
type blockingService struct {
	pb.UnimplementedSysMLServiceServer
}

func (blockingService) GetServerInfo(ctx context.Context, _ *pb.ServerInfoRequest) (*pb.ServerInfoResponse, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestStdioRPCServeReturnsOnContextCancel(t *testing.T) {
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- stdiorpc.NewServer(blockingService{}).Serve(ctx, inR, io.Discard) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		t.Logf("Serve returned: %v", err)
	case <-time.After(300 * time.Millisecond):
		t.Error("Serve stayed blocked after its context was canceled with input still open")
	}
	inW.Close()
	<-done
}

// Finding 6 (jsonrpc half): jsonrpc.Serve has the same read-loop cancellation gap.
func TestJSONRPCServeReturnsOnContextCancel(t *testing.T) {
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- jsonrpc.Serve(ctx, inR, io.Discard, func(context.Context, string, []byte) ([]byte, error) {
			return []byte("{}"), nil
		})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		t.Logf("Serve returned: %v", err)
	case <-time.After(300 * time.Millisecond):
		t.Error("jsonrpc.Serve stayed blocked after its context was canceled with input still open")
	}
	inW.Close()
	<-done
}

// Finding 7: a REPL session factory using engineset.Default() ignores OPENSYSML_TOOLS,
// unlike the CLI and gRPC service which call engineset.DefaultFromEnv().
func TestSessionEngineRegistryReadsManifestEnvironment(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mytool.json"),
		[]byte(`{"toolName":"MyTool","executable":"/bin/true","variables":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENSYSML_TOOLS", dir)
	fromEnv, err := engines.DefaultFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fromEnv.Select("tool:MyTool"); err != nil {
		t.Fatalf("DefaultFromEnv did not load the manifest: %v", err)
	}
	if _, err := engines.Default().Select("tool:MyTool"); err == nil {
		t.Error("engines.Default() unexpectedly loaded OPENSYSML_TOOLS")
	} else {
		t.Errorf("engines.Default() (used by cmd/sysml-mcp/session.go and cmd/sysml-jupyter-kernel/main.go) ignores OPENSYSML_TOOLS: %v", err)
	}
}

// Finding 9: SortResults leaves results tied on location and rule in discovery order,
// though its contract says the same findings sort to the same document.
func TestSarifSortResultsIsDeterministicAcrossInputOrder(t *testing.T) {
	a := sarif.Result{RuleID: "R", Level: "error", Message: sarif.Message{Text: "alpha"}, Locations: sarif.LocationAt("a.sysml", 1, 1)}
	b := sarif.Result{RuleID: "R", Level: "error", Message: sarif.Message{Text: "beta"}, Locations: sarif.LocationAt("a.sysml", 1, 1)}
	one, two := []sarif.Result{a, b}, []sarif.Result{b, a}
	sarif.SortResults(one)
	sarif.SortResults(two)
	if one[0].Message.Text != two[0].Message.Text {
		t.Errorf("input order changed output: first %q vs %q", one[0].Message.Text, two[0].Message.Text)
	}
}
