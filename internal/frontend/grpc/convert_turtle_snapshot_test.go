package grpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func TestConvertTurtleKeepsStartupLibrarySnapshot(t *testing.T) {
	const model = "package P { part def Vehicle :> Parts::Part; }"
	const doc = "Systems Library/Parts.sysml"
	ctx := context.Background()
	convert := func(srv *Service, req *pb.ConvertRequest) string {
		t.Helper()
		resp, err := srv.Convert(ctx, req)
		if err != nil || resp.GetError() != "" {
			t.Fatalf("Convert: %v / %s", err, resp.GetError())
		}
		return resp.Content
	}
	t.Setenv(libs.LibraryPathEnvVar, "")
	control := mustNewService(t, 4)
	t.Cleanup(control.Close)
	ttl := convert(control, &pb.ConvertRequest{
		Source: &pb.ConvertRequest_Content{Content: model}, FromFormat: "sysml", ToFormat: "ttl",
	})
	apiJSON := convert(control, &pb.ConvertRequest{
		Source: &pb.ConvertRequest_Content{Content: model}, FromFormat: "sysml", ToFormat: "api-json", InheritedMembers: true,
	})
	root := t.TempDir()
	src := libs.BundledSource()
	for _, name := range src.List() {
		data, err := src.Read(name)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(libs.LibraryPathEnvVar, root)
	srv := mustNewService(t, 4)
	t.Cleanup(srv.Close)
	hash := mustParsedSources(t, srv, "p.sysml", model)
	path := filepath.Join(root, doc)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "port ownedPorts:", "port renamedPorts:", 1)
	if edited == string(data) {
		t.Fatal("standard library fixture no longer declares ownedPorts")
	}
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	directReq := &pb.ConvertRequest{
		Source: &pb.ConvertRequest_ModelHash{ModelHash: hash}, ToFormat: "api-json", InheritedMembers: true,
	}
	turtleReq := &pb.ConvertRequest{
		Source: &pb.ConvertRequest_Content{Content: ttl}, FromFormat: "ttl", ToFormat: "api-json", InheritedMembers: true,
	}
	inherited := func(content string) []string {
		t.Helper()
		var elements []struct {
			QualifiedName string `json:"qualifiedName"`
			Inherited     []struct {
				ID string `json:"@id"`
			} `json:"inheritedFeature"`
		}
		if err := json.Unmarshal([]byte(content), &elements); err != nil {
			t.Fatal(err)
		}
		for _, el := range elements {
			if el.QualifiedName == "P::Vehicle" && len(el.Inherited) != 0 {
				ids := make([]string, 0, len(el.Inherited))
				for _, ref := range el.Inherited {
					ids = append(ids, ref.ID)
				}
				return ids
			}
		}
		t.Fatal("Vehicle has no inherited features")
		return nil
	}
	t.Setenv(libs.LibraryPathEnvVar, "")
	want := inherited(convert(control, turtleReq))
	t.Setenv(libs.LibraryPathEnvVar, root)
	got := inherited(convert(srv, turtleReq))
	direct := inherited(convert(srv, directReq))
	if !slices.Equal(direct, want) {
		t.Error("direct model export no longer reports the startup inherited features")
	}
	if !slices.Equal(got, want) {
		t.Error("Turtle conversion no longer reports the startup inherited features")
	}
	t.Run("API-JSON input", func(t *testing.T) {
		req := &pb.ConvertRequest{
			Source: &pb.ConvertRequest_Content{Content: apiJSON}, FromFormat: "api-json", ToFormat: "ttl",
		}
		const member = `sysml:qualifiedName "Parts::Part::ownedPorts"`
		direct := convert(srv, &pb.ConvertRequest{
			Source: &pb.ConvertRequest_ModelHash{ModelHash: hash}, ToFormat: "ttl",
		})
		if !strings.Contains(direct, member) {
			t.Fatal("direct export did not name the startup library member")
		}
		if got := convert(srv, req); !strings.Contains(got, member) {
			t.Error("API-JSON decoding did not restore the startup library member")
		}
	})
}
