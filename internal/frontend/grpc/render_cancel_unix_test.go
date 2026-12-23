//go:build unix

package grpc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestCancelViewExportStopsGraphviz(t *testing.T) {
	lanes, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", "action-swimlanes.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, form, lines, view, model string }{
		{"spline", "dot", "splines", "SwimLanes::performedView", string(lanes)},
		{"ortho", "dot", "ortho", "SwimLanes::performedView", string(lanes)},
		{"drawio", "drawio", "", "FormDemo::structure", renderViewFormSource},
	} {
		parsed, err := srv.ParseSources(t.Context(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{{
			Name: "model.sysml", Source: &pb.SourceDocument_Content{Content: tc.model},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		var engineModel engine.JParseSourcesResponse
		callEngine := func(ctx context.Context, method string, params any) ([]byte, error) {
			data, err := json.Marshal(params)
			if err != nil {
				return nil, err
			}
			return eng.Call(ctx, method, data)
		}
		body, err := callEngine(t.Context(), "ParseSources", map[string]any{
			"documents": []map[string]string{{"name": "model.sysml", "content": tc.model}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(body, &engineModel); err != nil {
			t.Fatal(err)
		}
		t.Run(tc.name+"/grpc", func(t *testing.T) {
			checkGraphvizCancelled(t, func(ctx context.Context) error {
				_, err := srv.RenderView(ctx, &pb.RenderViewRequest{
					ModelHash: parsed.ModelHash, View: tc.view, Form: tc.form, Lines: tc.lines,
				})
				return err
			})
		})
		t.Run(tc.name+"/engine", func(t *testing.T) {
			checkGraphvizCancelled(t, func(ctx context.Context) error {
				_, err := callEngine(ctx, "RenderView", map[string]string{
					"modelHash": engineModel.ModelHash, "view": tc.view, "form": tc.form, "lines": tc.lines,
				})
				var status *engine.Error
				if errors.As(err, &status) && status.Code == jsonrpc.CodeCanceled {
					return context.Canceled
				}
				return err
			})
		})
		if tc.form == "drawio" {
			t.Run("drawio/import", func(t *testing.T) {
				t.Setenv(layout.EnvVar, filepath.Join(t.TempDir(), "missing-dot"))
				exported, err := srv.RenderView(t.Context(), &pb.RenderViewRequest{
					ModelHash: parsed.ModelHash, View: tc.view, Form: tc.form,
				})
				if err != nil {
					t.Fatal(err)
				}
				checkGraphvizCancelled(t, func(ctx context.Context) error {
					_, err := srv.ImportDiagram(ctx, &pb.ImportDiagramRequest{
						ModelHash: parsed.ModelHash, Content: exported.GetText(), DryRun: true,
					})
					return err
				})
			})
		}
	}
}

func checkGraphvizCancelled(t *testing.T, render func(context.Context) error) {
	t.Helper()
	dir := t.TempDir()
	dot, pidFile, finished := filepath.Join(dir, "dot"), filepath.Join(dir, "pid"), filepath.Join(dir, "finished")
	t.Setenv(layout.EnvVar, dot)
	t.Setenv("TEST_DOT_PID", pidFile)
	t.Setenv("TEST_DOT_FINISHED", finished)
	if err := os.WriteFile(dot, []byte(`#!/bin/sh
case "$1" in
-V) printf 'dot - graphviz version 16.1.0\n' >&2; exit 0;;
-Tjson0) ;;
*) exit 1;;
esac
printf '%s\n' "$$" > "$TEST_DOT_PID"
sleep 3
touch "$TEST_DOT_FINISHED"
printf '{}'
`), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- render(ctx) }()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	pid := 0
	for pid == 0 {
		select {
		case <-timeout.C:
			t.Fatal("render did not start Graphviz")
		case err := <-done:
			t.Fatalf("render returned before starting Graphviz: %v", err)
		case <-poll.C:
			data, err := os.ReadFile(pidFile)
			if err == nil {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Release()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("render returned %v, want context canceled", err)
		}
	case <-timeout.C:
		t.Fatal("render did not return after cancellation")
	}
	if _, err := os.Stat(finished); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Graphviz ran to completion (completion marker stat: %v)", err)
	}
	if err := process.Signal(syscall.Signal(0)); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("Graphviz was still running when render returned (signal zero: %v)", err)
	}
}

func TestCancelDocumentExportStopsGraphviz(t *testing.T) {
	lanes, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", "action-swimlanes-placed.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	model := string(lanes) + `
package LaneReports {
	private import DocumentQueries::*;
	part def Report :> Document {
		attribute redefines title = "Lane report";
		part lane : Diagram {
			attribute redefines caption = "Performed actions";
			ref redefines source = PlacedLanes::performedView;
		}
	}
}
`
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	parsed, err := srv.ParseSources(t.Context(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{{
		Name: "report.sysml", Source: &pb.SourceDocument_Content{Content: model},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"markdown", "html", "asciidoc"} {
		t.Run(form, func(t *testing.T) {
			checkGraphvizCancelled(t, func(ctx context.Context) error {
				_, err := srv.RenderDocument(ctx, &pb.RenderDocumentRequest{
					ModelHash: parsed.ModelHash, DocumentId: "LaneReports::Report", Form: form,
				})
				return err
			})
		})
	}
}
