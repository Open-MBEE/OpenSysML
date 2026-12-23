package grpc

import (
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestDiagnosticToProtoFixes(t *testing.T) {
	t.Parallel()
	const name = "test.sysml"
	sf := source.New(name, []byte("part P {\r\n  part a;\r\n}\r\n"))
	d := diag.Diagnostic{Fixes: []diag.Fix{
		{
			Title:     "Rename and type the part",
			Preferred: true,
			Edits: []diag.Edit{
				diag.Replace(source.Span{Offset: 17, Len: 1}, "b"),
				diag.Insert(18, " : B"),
			},
		},
		{
			Title: "Declare the definition",
			Edits: []diag.Edit{diag.InsertLine(12, "part def B;")},
		},
	}}
	want := &pb.Diagnostic{Fixes: []*pb.DiagnosticFix{
		{
			Title:     "Rename and type the part",
			Preferred: true,
			Edits: []*pb.DiagnosticEdit{
				{Span: &pb.Span{File: name, StartLine: 2, StartCol: 8, EndLine: 2, EndCol: 9}, NewText: "b"},
				{Span: &pb.Span{File: name, StartLine: 2, StartCol: 9, EndLine: 2, EndCol: 9}, NewText: " : B"},
			},
		},
		{
			Title: "Declare the definition",
			Edits: []*pb.DiagnosticEdit{
				{Span: &pb.Span{File: name, StartLine: 2, StartCol: 3, EndLine: 2, EndCol: 3}, NewText: "part def B;\r\n  "},
			},
		},
	}}
	if got := (&pb.Diagnostic{Fixes: DiagnosticToProto(d, sf).Fixes}); !proto.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := DiagnosticToProto(d, nil); got.Fixes != nil || got.Span != nil {
		t.Errorf("diagnostic without source: got %v, want no fixes or span", got)
	}
	if got := DiagnosticToProto(diag.Diagnostic{}, sf); got.Fixes != nil {
		t.Errorf("diagnostic without fixes: got %v, want nil fixes", got.Fixes)
	}
}

func TestDiagnosticFixesGRPCRoundTrip(t *testing.T) {
	t.Parallel()
	svc := mustNewService(t, 10)
	closeAtEnd(t, svc)
	_, handler := protoconnect.NewSysMLServiceHandler(NewConnectAdapter(svc))
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	client := protoconnect.NewSysMLServiceClient(server.Client(), server.URL, connect.WithGRPC())

	const model = `package P {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  part def Vehicle { attribute mass : Real; }
  part vs : Vehicle[*];
  attribute m = vs.{ in v; v.mass };
}`
	parsed, err := client.ParseFile(t.Context(), connect.NewRequest(&pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: model},
	}))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	checked, err := client.GetDiagnostics(t.Context(), connect.NewRequest(&pb.DiagnosticsRequest{
		ModelHash: parsed.Msg.ModelHash,
	}))
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}

	want := &pb.DiagnosticFix{
		Title: "Declare `v : Vehicle`",
		Edits: []*pb.DiagnosticEdit{{
			Span:    &pb.Span{File: "<content>", StartLine: 6, StartCol: 26, EndLine: 6, EndCol: 26},
			NewText: " : Vehicle",
		}},
	}
	for _, response := range []struct {
		rpc         string
		diagnostics []*pb.Diagnostic
	}{
		{"ParseFile", parsed.Msg.Diagnostics},
		{"GetDiagnostics", checked.Msg.Diagnostics},
	} {
		var fixes []*pb.DiagnosticFix
		for _, d := range response.diagnostics {
			fixes = append(fixes, d.Fixes...)
		}
		if len(fixes) != 1 || !proto.Equal(fixes[0], want) {
			t.Errorf("%s returned fixes %v, want [%v]; diagnostics: %v", response.rpc, fixes, want, response.diagnostics)
		}
	}
}

func TestParserDiagnosticFixesInConvert(t *testing.T) {
	t.Parallel()
	svc := mustNewService(t, 10)
	closeAtEnd(t, svc)

	resp, err := svc.Convert(t.Context(), &pb.ConvertRequest{
		Source:     &pb.ConvertRequest_Content{Content: "package P {\n    action def A {\n        first start\n    }\n}\n"},
		FromFormat: "sysml",
		ToFormat:   "api-json",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if resp.Error == "" || len(resp.Diagnostics) != 1 {
		t.Fatalf("Convert returned %q and diagnostics %v, want a syntax error and one diagnostic", resp.Error, resp.Diagnostics)
	}

	d := resp.Diagnostics[0]
	want := &pb.DiagnosticFix{
		Title:     "Insert ';'",
		Preferred: true,
		Edits: []*pb.DiagnosticEdit{{
			Span:    &pb.Span{File: "<content>", StartLine: 3, StartCol: 20, EndLine: 3, EndCol: 20},
			NewText: ";",
		}},
	}
	if len(d.Fixes) != 1 || !proto.Equal(d.Fixes[0], want) {
		t.Errorf("Convert returned fixes %v, want [%v]", d.Fixes, want)
	}
}
