//go:build !sysml_re && !sysml_nofmi

package grpc

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// An FMU named relative to the root converts from the root: the importer opens the
// file again, and must open the one the service read, not one beside the working directory.
func TestConfinedServiceConvertsAnFMUNamedRelativeToItsRoot(t *testing.T) {
	library := copySnapshotTestLibrary(t)
	t.Setenv(libs.LibraryPathEnvVar, library)
	const description = `<fmiModelDescription fmiVersion="2.0" modelName="BouncingBall" guid="{1}">
	<CoSimulation modelIdentifier="BouncingBall"/>
	<ModelVariables>
		<ScalarVariable name="h" valueReference="2" causality="output"><Real start="1.0"/></ScalarVariable>
	</ModelVariables>
</fmiModelDescription>`
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	entry, err := w.Create("modelDescription.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(description)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ball.fmu"), archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := NewService(10, "test", ConfineFilesTo(root))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	closeAtEnd(t, srv)
	resp, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_FilePath{FilePath: "ball.fmu"}, ToFormat: "sysml",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if resp.Error != "" || !strings.Contains(resp.Content, "calc def BouncingBall") {
		t.Errorf("Convert of a root-relative FMU: error %q, output:\n%s", resp.Error, resp.Content)
	}
	if resp.Experimental || resp.ExperimentalNotice != "" {
		t.Errorf("FMU import marked experimental = %t, notice %q; want it stable", resp.Experimental, resp.ExperimentalNotice)
	}
	hash := mustParsedSources(t, srv, "ball.sysml", resp.Content)
	path := filepath.Join(library, "Kernel Libraries", "Kernel Data Type Library", "ScalarValues.kerml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "datatype Real specializes Complex", "datatype Renamed specializes Complex", 1)
	if edited == string(data) {
		t.Fatal("standard library fixture no longer declares Real")
	}
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	for _, req := range []*pb.ConvertRequest{
		{Source: &pb.ConvertRequest_ModelHash{ModelHash: hash}, ToFormat: "ttl"},
		{Source: &pb.ConvertRequest_FilePath{FilePath: "ball.fmu"}, ToFormat: "ttl"},
	} {
		graph, err := srv.Convert(context.Background(), req)
		if err != nil || graph.GetError() != "" {
			t.Fatalf("Convert: %v / %s", err, graph.GetError())
		}
		if !strings.Contains(graph.Content, `sysml:qualifiedName "ScalarValues::Real"`) {
			t.Errorf("Convert of %T did not resolve the startup Real type", req.Source)
		}
		if !graph.Experimental || graph.ExperimentalNotice != convert.ExperimentalNotice {
			t.Errorf("Convert of %T to Turtle: experimental = %t, notice %q; want the RDF notice alone",
				req.Source, graph.Experimental, graph.ExperimentalNotice)
		}
	}
}
