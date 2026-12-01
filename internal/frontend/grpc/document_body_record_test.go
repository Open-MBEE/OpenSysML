package grpc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup/markuptest"
)

// A model whose prose body an external converter checks is analyzed by every
// process: the warning of a host without the converter is not read back by one with it.
func TestParseSourcesChecksAnAsciiDocBodyOnceTheConverterIsInstalled(t *testing.T) {
	converter, err := markuptest.RecordedConverter(t.TempDir(), "../../ir/docplan/markup/testdata")
	if err != nil {
		t.Skip(err)
	}
	content, err := os.ReadFile("../../doc/docrender/testdata/asciidoc_report.sysml")
	if err != nil {
		t.Fatal(err)
	}
	cache, _ := recordCacheIn(t)
	parse := func() []*pb.Diagnostic {
		t.Helper()
		resp, err := recordingService(t, cache).ParseSources(context.Background(), &pb.ParseSourcesRequest{
			Documents: inlineDocuments("prose.sysml", string(content)),
		})
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		return resp.Diagnostics
	}
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "missing-converter"))
	if diagnostics := parse(); len(diagnostics) == 0 {
		t.Fatal("the model reports no missing converter: the fixture is vacuous")
	}
	t.Setenv(markup.AsciiDocEnv, converter)
	if diagnostics := parse(); len(diagnostics) != 0 {
		t.Errorf("with the converter installed the model still reports %v", diagnostics)
	}
}
