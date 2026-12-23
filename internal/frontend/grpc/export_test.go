package grpc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// The REPL imports this package for its feature-value serialization, so a test
// comparing the two runs as an external package and borrows these.
var (
	MustNewServiceForTest = mustNewService
	QueryModelForTest     = queryModel
)

const convertModelSource = `package Demo {
    // a comment, which notation keeps and RDF does not
part def Engine { attribute power : Real = 300.0; }
}
`

// mustConvert converts and fails the test on a transport error or a reported
// conversion error.
func mustConvert(t *testing.T, srv *Service, req *pb.ConvertRequest) *pb.ConvertResponse {
	t.Helper()
	resp, err := srv.Convert(context.Background(), req)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("Convert reported %q, diagnostics %v", resp.Error, resp.Diagnostics)
	}
	return resp
}

// TestConvertCapabilityReported verifies a client can require conversion before
// asking for it.
func TestConvertCapabilityReported(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	info, err := srv.GetServerInfo(context.Background(), &pb.ServerInfoRequest{})
	if err != nil {
		t.Fatalf("GetServerInfo: %v", err)
	}
	if !slices.Contains(info.Capabilities, CapabilityConvert) {
		t.Errorf("capabilities = %v, want it to contain %q", info.Capabilities, CapabilityConvert)
	}
}

// TestConvertNotationRoundTrip verifies notation written back out parses to the
// same model and keeps its comments.
func TestConvertNotationRoundTrip(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	resp := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: convertModelSource},
		FromFormat: "sysml",
		ToFormat:   "sysml",
	})
	if !strings.Contains(resp.Content, "part def Engine") {
		t.Errorf("output lost the model:\n%s", resp.Content)
	}
	if !strings.Contains(resp.Content, "// a comment") {
		t.Errorf("notation output dropped a lexical comment:\n%s", resp.Content)
	}
	if len(resp.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none for a clean model", resp.Diagnostics)
	}

	// Converting the output again is stable: the formatter has a fixpoint.
	again := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: resp.Content},
		FromFormat: "sysml",
		ToFormat:   "sysml",
	})
	if again.Content != resp.Content {
		t.Errorf("second conversion differs:\n%s\nvs\n%s", again.Content, resp.Content)
	}
}

// TestConvertToTurtleAndBack verifies a model survives a trip through RDF.
func TestConvertToTurtleAndBack(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	turtle := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: convertModelSource},
		FromFormat: "sysml",
		ToFormat:   "turtle",
	})
	if turtle.ToFormat != "ttl" {
		t.Errorf("to_format = %q, want the canonical %q", turtle.ToFormat, "ttl")
	}
	if !strings.Contains(turtle.Content, "Demo::Engine") {
		t.Errorf("graph does not name the model's element:\n%s", turtle.Content)
	}

	back := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: turtle.Content},
		FromFormat: "ttl",
		ToFormat:   "sysml",
	})
	if !strings.Contains(back.Content, "part def Engine") {
		t.Errorf("notation from the graph lost the model:\n%s", back.Content)
	}
}

// TestConvertMarksRDFExperimental verifies the response carries the RDF
// mapping's status in both directions, carries it on a refusal too, and leaves
// it off a notation conversion.
func TestConvertMarksRDFExperimental(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	turtle := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: convertModelSource},
		FromFormat: "sysml",
		ToFormat:   "ttl",
	})
	if !turtle.Experimental {
		t.Error("experimental = false, want true for a conversion to RDF")
	}
	if !strings.Contains(turtle.ExperimentalNotice, "experimental") {
		t.Errorf("experimental_notice = %q, want it to state the status", turtle.ExperimentalNotice)
	}
	if turtle.Stability != pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL {
		t.Errorf("stability = %s, want EXPERIMENTAL for a conversion to RDF", turtle.Stability)
	}

	back := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: turtle.Content},
		FromFormat: "ttl",
		ToFormat:   "sysml",
	})
	if !back.Experimental || back.Stability != pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL {
		t.Errorf("reading RDF is experimental too, but was marked %t %s", back.Experimental, back.Stability)
	}

	notation := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: convertModelSource},
		FromFormat: "sysml",
		ToFormat:   "sysml",
	})
	if notation.Experimental || notation.ExperimentalNotice != "" {
		t.Errorf("a notation conversion is stable, but was marked: %t %q",
			notation.Experimental, notation.ExperimentalNotice)
	}
	if notation.Stability != pb.StabilityStatus_STABILITY_STATUS_STABLE {
		t.Errorf("stability = %s, want STABLE stated outright for a notation conversion", notation.Stability)
	}

	refused, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_Content{Content: `package Demo {
			@IdentityMetadata::ProjectRef { projectId = "proj-1"; }
			attribute origin = "el-";
			part def A {
				@IdentityMetadata::ElementId { id = origin; }
			}
		}`},
		FromFormat: "sysml",
		ToFormat:   "ttl",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if refused.Error == "" {
		t.Fatalf("expected the mapping to refuse a non-constant ElementId:\n%s", refused.Content)
	}
	if !refused.Experimental || refused.Stability != pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL {
		t.Errorf("a refusal is the experimental behavior, but was marked %t %s", refused.Experimental, refused.Stability)
	}

	const positionalName = "package P { part def A; part def '@2'; part def A; }"
	converted := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: positionalName},
		FromFormat: "sysml",
		ToFormat:   "ttl",
	})
	if !strings.Contains(converted.Content, `sysml:qualifiedName "P::'@2'"`) {
		t.Errorf("Turtle lacks the quoted name identity:\n%s", converted.Content)
	}
	positionalBack := mustConvert(t, srv, &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: converted.Content},
		FromFormat: "ttl",
		ToFormat:   "sysml",
	})
	if strings.Count(positionalBack.Content, "part def A") != 2 || !strings.Contains(positionalBack.Content, "part def '@2'") {
		t.Errorf("the positional-name model did not come back:\n%s", positionalBack.Content)
	}
}

// TestConvertFilePathInfersFormat verifies a path source is read by the service
// and its extension names the input format.
func TestConvertFilePathInfersFormat(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	path := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(path, []byte(convertModelSource), 0o600); err != nil {
		t.Fatal(err)
	}

	resp := mustConvert(t, srv, &pb.ConvertRequest{
		Source:   &pb.ConvertRequest_FilePath{FilePath: path},
		ToFormat: "ttl",
	})
	if resp.FromFormat != "sysml" {
		t.Errorf("from_format = %q, want it inferred as %q", resp.FromFormat, "sysml")
	}
}

// TestConvertModelHashConvertsWhatWasParsed verifies a hash converts the source
// the service parsed, so a file edited since the parse does not change it.
func TestConvertModelHashConvertsWhatWasParsed(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	path := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(path, []byte(convertModelSource), 0o600); err != nil {
		t.Fatal(err)
	}

	parsed, err := srv.ParseFile(context.Background(),
		&pb.ParseFileRequest{Source: &pb.ParseFileRequest_FilePath{FilePath: path}})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if err := os.WriteFile(path, []byte("package Replaced { part def Other; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	resp := mustConvert(t, srv, &pb.ConvertRequest{
		Source:   &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash},
		ToFormat: "sysml",
	})
	if resp.FromFormat != "sysml" {
		t.Errorf("from_format = %q, want notation without being told", resp.FromFormat)
	}
	if !strings.Contains(resp.Content, "part def Engine") || strings.Contains(resp.Content, "Replaced") {
		t.Errorf("converted the file as it stands, not the model parsed:\n%s", resp.Content)
	}

	// The path source, by contrast, is read afresh.
	current := mustConvert(t, srv, &pb.ConvertRequest{
		Source:   &pb.ConvertRequest_FilePath{FilePath: path},
		ToFormat: "sysml",
	})
	if !strings.Contains(current.Content, "Replaced") {
		t.Errorf("file_path did not read the file as it stands:\n%s", current.Content)
	}
}

// TestConvertUncachedModelHashIsNotFound verifies an evicted or unknown model is
// named as such rather than converted as empty notation.
func TestConvertUncachedModelHashIsNotFound(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	_, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source:   &pb.ConvertRequest_ModelHash{ModelHash: "nosuchmodel"},
		ToFormat: "sysml",
	})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("err = %v, want NotFound", err)
	}
}

// TestConvertInlineContentNeedsFromFormat verifies inline content, which has no
// extension to infer from, is rejected rather than guessed at.
func TestConvertInlineContentNeedsFromFormat(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	_, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source:   &pb.ConvertRequest_Content{Content: convertModelSource},
		ToFormat: "ttl",
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("err = %v, want InvalidArgument", err)
	}
}

// TestConvertRejectsBadArguments verifies argument faults fail the call instead
// of being reported as a conversion that did not work.
func TestConvertRejectsBadArguments(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	content := &pb.ConvertRequest_Content{Content: convertModelSource}

	cases := map[string]*pb.ConvertRequest{
		"no source":        {ToFormat: "sysml", FromFormat: "sysml"},
		"no to_format":     {Source: content, FromFormat: "sysml"},
		"unknown to":       {Source: content, FromFormat: "sysml", ToFormat: "docx"},
		"unknown from":     {Source: content, FromFormat: "docx", ToFormat: "sysml"},
		"xmi as target":    {Source: content, FromFormat: "sysml", ToFormat: "xmi"},
		"missing file":     {Source: &pb.ConvertRequest_FilePath{FilePath: "/nonexistent/model.sysml"}, ToFormat: "ttl"},
		"unknown ext":      {Source: &pb.ConvertRequest_FilePath{FilePath: "model.json"}, ToFormat: "ttl"},
		"no format at all": {Source: content},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := srv.Convert(context.Background(), req); err == nil {
				t.Fatal("Convert accepted a request it cannot serve")
			} else if code := connect.CodeOf(err); code != connect.CodeInvalidArgument && code != connect.CodeNotFound {
				t.Errorf("code = %v, want InvalidArgument or NotFound", code)
			}
		})
	}
}

// TestConvertReportsSyntaxErrors verifies a model the parser cannot read fails
// the conversion with its diagnostics, spans and all.
func TestConvertReportsSyntaxErrors(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)

	resp, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: "package P { part def "},
		FromFormat: "sysml",
		ToFormat:   "ttl",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if resp.Error == "" {
		t.Fatal("unreadable notation converted to a graph without complaint")
	}
	if len(resp.Diagnostics) == 0 {
		t.Fatal("no diagnostics for a syntax error")
	}
	for _, diag := range resp.Diagnostics {
		if diag.Message == "" || diag.Span == nil {
			t.Errorf("diagnostic %v carries no message or span", diag)
		}
	}
}

// TestConvertTolerantWritesNotationAnyway verifies tolerated syntax errors are
// reported as diagnostics alongside the output, and only for notation output.
func TestConvertTolerantWritesNotationAnyway(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	broken := &pb.ConvertRequest_Content{Content: "package P { part def }"}

	resp := mustConvert(t, srv, &pb.ConvertRequest{
		Source:               broken,
		FromFormat:           "sysml",
		ToFormat:             "sysml",
		TolerateSyntaxErrors: true,
	})
	if resp.Content == "" {
		t.Error("tolerant notation conversion wrote nothing")
	}
	if len(resp.Diagnostics) == 0 {
		t.Error("tolerant conversion hid the syntax errors it tolerated")
	}

	// Tolerance does not extend to a graph, where a declaration the parser
	// could not read would simply be absent.
	graph, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source:               broken,
		FromFormat:           "sysml",
		ToFormat:             "ttl",
		TolerateSyntaxErrors: true,
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if graph.Error == "" {
		t.Error("tolerated syntax errors into RDF, which would drop declarations")
	}
}

// TestConvertRefusesSysMLv1 verifies a v1 model is refused by Convert with the
// help every surface gives: it is migrated, by Migrate, not converted — whether
// from_format names a v1 form or the file's extension does.
func TestConvertRefusesSysMLv1(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	path := filepath.Join("..", "..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, req := range map[string]*pb.ConvertRequest{
		"content xmi":   {Source: &pb.ConvertRequest_Content{Content: string(data)}, FromFormat: "xmi", ToFormat: "sysml"},
		"content uml":   {Source: &pb.ConvertRequest_Content{Content: string(data)}, FromFormat: "uml", ToFormat: "sysml"},
		"content mdzip": {Source: &pb.ConvertRequest_Content{Content: string(data)}, FromFormat: "mdzip", ToFormat: "ttl"},
		"file":          {Source: &pb.ConvertRequest_FilePath{FilePath: path}, ToFormat: "sysml"},
		"missing file":  {Source: &pb.ConvertRequest_FilePath{FilePath: "/nonexistent/Model.mdzip"}, ToFormat: "sysml"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := srv.Convert(context.Background(), req)
			if err == nil {
				t.Fatal("Convert migrated a SysML v1 model")
			}
			if code := connect.CodeOf(err); code != connect.CodeInvalidArgument {
				t.Errorf("code = %v, want InvalidArgument", code)
			}
			msg := connectMessage(err)
			if !strings.Contains(msg, convert.MigratedNotConverted) || !strings.Contains(msg, "call Migrate") {
				t.Errorf("message = %q, want the migrated-not-converted help naming Migrate", msg)
			}
		})
	}
}

// connectMessage is a status error's own wording, without its code.
func connectMessage(err error) string {
	var cerr *connect.Error
	if errors.As(err, &cerr) {
		return cerr.Message()
	}
	return err.Error()
}
