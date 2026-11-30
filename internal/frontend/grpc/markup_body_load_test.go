package grpc

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
)

const markupBodyModel = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.%s). */
	}
}`

// TestParseFile_PlansMarkupBodies pins that loading a model plans its
// documents' prose bodies from the documents' text, as the CLI does: a sound
// body loads clean, and a body naming an element the model lacks is reported
// as that, not as a planner without its inputs.
func TestParseFile_PlansMarkupBodies(t *testing.T) {
	srv := mustNewService(t, 10)
	load := func(member string) []*pb.Diagnostic {
		t.Helper()
		parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: strings.Replace(markupBodyModel, "%s", member, 1)},
		})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		return parsed.Diagnostics
	}
	if diagnostics := load("mount"); len(diagnostics) != 0 {
		t.Errorf("a sound body loaded with %v, want no diagnostics", diagnostics)
	}
	diagnostics := load("mirror")
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "mirror") {
		t.Errorf("a body naming a missing element loaded with %v, want the one diagnostic naming it", diagnostics)
	}
}

// TestAnAnalysisMissingItsConverterIsNotRecorded pins that a load whose
// AsciiDoc body went unchecked for want of the converter writes no record, so
// the body is checked once the converter is there rather than answered stale.
func TestAnAnalysisMissingItsConverterIsNotRecorded(t *testing.T) {
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "no-such-converter"))
	model := strings.Replace(strings.Replace(markupBodyModel, "markdown", "asciidoc", 1), "%s", "mount", 1)
	request := &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)}
	cache, dir := recordCacheIn(t)
	for range 2 {
		parsed, err := recordingService(t, cache).ParseSources(context.Background(), request)
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		if len(parsed.Diagnostics) != 1 || parsed.Diagnostics[0].Code != "document-plan-markup-tool-missing" {
			t.Fatalf("loaded with %v, want the one warning of the missing converter", parsed.Diagnostics)
		}
		if files := recordFiles(t, dir); len(files) != 0 {
			t.Fatalf("%d records written, want none", len(files))
		}
	}
}
