package grpc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup/markuptest"
)

// stallingConverter is an AsciiDoc converter that answers from the recordings
// until the file it returns exists, and from then on does not answer at all.
func stallingConverter(t *testing.T) (stall string) {
	t.Helper()
	dir := t.TempDir()
	recorded, err := markuptest.RecordedConverter(dir, "../../ir/docplan/markup/testdata")
	if err != nil {
		t.Skip(err)
	}
	stall = filepath.Join(dir, "stall")
	script := "#!/bin/sh\nif [ -e '" + stall + "' ]; then exec sleep 60; fi\nexec '" + recorded + "'\n"
	converter := filepath.Join(dir, "stalling-converter")
	if err := os.WriteFile(converter, []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	t.Setenv(markup.AsciiDocEnv, converter)
	return stall
}

// answersWhenStopped fails the test unless call returns its context's error soon after the context ends.
func answersWhenStopped(t *testing.T, name string, call func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := call(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%s answered %v, want %v", name, err, context.DeadlineExceeded)
	}
	if waited := time.Since(started); waited > 20*time.Second {
		t.Errorf("%s waited %s for the converter after its request ended", name, waited)
	}
}

// A request that ends while an AsciiDoc body is converted stops the converter
// and answers its context's error: a parse, and an edit validating the body.
func TestAsciiDocConversionStopsWithTheRequest(t *testing.T) {
	stall := stallingConverter(t)
	content, err := os.ReadFile("../../doc/docrender/testdata/asciidoc_report.sysml")
	if err != nil {
		t.Fatal(err)
	}
	srv := mustNewService(t, 10)
	defer srv.Close()
	documents := inlineDocuments("prose.sysml", string(content))
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
	if err != nil || len(parsed.Diagnostics) != 0 {
		t.Fatalf("ParseSources: %v, diagnostics %v", err, parsed.GetDiagnostics())
	}
	if err := os.WriteFile(stall, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	answersWhenStopped(t, "ApplyEdits", func(ctx context.Context) error {
		resp, err := srv.ApplyEdits(ctx, &pb.ApplyEditsRequest{
			ModelHash:  parsed.ModelHash,
			Operations: []*pb.EditOperation{addMemberOp("Prose::Optics", "part", "tube")},
		})
		if resp != nil {
			t.Errorf("a stopped ApplyEdits answered %v", resp)
		}
		return err
	})
	fresh := mustNewService(t, 10)
	defer fresh.Close()
	answersWhenStopped(t, "ParseSources", func(ctx context.Context) error {
		resp, err := fresh.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: documents})
		if resp != nil {
			t.Errorf("a stopped ParseSources answered %v", resp)
		}
		return err
	})
}
